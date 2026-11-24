package student

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Pay by MTN MoMo or Orange Money (Student flows S-07, Paper "S04-02 · Pay", "S04-03 · Approve on
// your phone", "S04-04 · Paid", "S04-05 · Payment failed"). The form carries one Idempotency-Key
// per attempt, so a double tap or a resend makes one payment (payment.Initiate); a new key comes
// with each fresh form. The payment's page polls with htmx while the provider hasn't answered,
// and has a plain "Check again" link without JavaScript.

type payForm struct {
	Frame   homePage
	Options []payOption
	Seq     string // the chosen instalment
	Channel string
	Msisdn  string
	Key     string
	Errors  map[string]string
	Alert   string
	Nothing bool // nothing left to pay
}

type payOption struct {
	Seq, Title, Sub, Amount string
	Overdue                 bool
}

func (h *handlers) payForm(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.pay.title")
	f := payForm{Frame: frame, Seq: r.URL.Query().Get("seq")}
	if err := h.payOptions(r, v, &f); err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	web.Render(w, r, http.StatusOK, v, payFormView(v, f))
}

// payOptions fills the instalments still to pay, and a fresh key.
func (h *handlers) payOptions(r *http.Request, v web.View, f *payForm) error {
	fv, err := h.d.Fees.GetMyFees(r.Context())
	if errors.Is(err, fee.ErrNoInvoice) {
		f.Nothing = true
		return nil
	}
	if err != nil {
		return err
	}
	f.Options = payOptions(v, fv)
	f.Nothing = len(f.Options) == 0
	if f.Seq == "" && fv.NextInstalment != nil {
		f.Seq = strconv.Itoa(fv.NextInstalment.Seq)
	}
	f.Key = uuid.NewString()
	return nil
}

func payOptions(v web.View, fv fee.FeesView) []payOption {
	clears := map[int]string{} // instalment → the hold paying it lifts
	for _, hd := range fv.Holds {
		if cl := hd.Gate.Clear; cl != nil && cl.Type == "pay_instalment" {
			if seq, ok := cl.Params["seq"].(int); ok {
				clears[seq] = strings.ReplaceAll(v.T("web.student.pay.lifts"), "{hold}", strings.ToLower(v.T("hold."+hd.Kind)))
			}
		}
	}
	var out []payOption
	for _, in := range fv.Instalments {
		left := in.Amount - in.Paid
		if in.Status == fee.InstalmentPaidStatus || left <= 0 {
			continue
		}
		o := payOption{Seq: strconv.Itoa(in.Seq), Title: count(v.T("web.student.fees.instalment"), in.Seq), Amount: dash.Number(v, int64(left)),
			Overdue: in.Status == fee.InstalmentOverdue}
		o.Sub = strings.ReplaceAll(v.T("web.student.fees.row.due"), "{date}", dash.ShortDate(v, in.DueOn))
		if o.Overdue {
			o.Sub = strings.ReplaceAll(v.T("web.student.fees.row.overdue"), "{date}", dash.ShortDate(v, in.DueOn))
		}
		if l, ok := clears[in.Seq]; ok {
			o.Sub = l
		}
		out = append(out, o)
	}
	return out
}

func (h *handlers) pay(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.pay.title")
	f := payForm{Frame: frame, Seq: r.FormValue("seq"), Channel: r.FormValue("channel"), Msisdn: strings.TrimSpace(r.FormValue("payerMsisdn"))}
	in := payment.InitiateInput{Channel: payment.Channel(f.Channel), PayerMSISDN: f.Msisdn}
	if n, err := strconv.Atoi(f.Seq); err == nil {
		in.InstalmentSeq = &n
	}
	pv, _, err := h.d.Payments.Initiate(r.Context(), in, r.FormValue("key"))
	if err == nil {
		redirect(w, r, "/fees/payments/"+pv.ID.String())
		return
	}
	// Show the form again, with a new key: the next tap is a new attempt.
	if oerr := h.payOptions(r, v, &f); oerr != nil {
		h.problem(w, r, v, frame, oerr)
		return
	}
	f.Seq = r.FormValue("seq")
	switch fld := errField(err); fld {
	case "payerMsisdn", "channel":
		f.Errors = map[string]string{fld: errMessage(v.Locale, "web.student.pay.invalid.", err)}
	default:
		f.Alert = errMessage(v.Locale, "web.student.pay.invalid.", err)
	}
	web.Render(w, r, http.StatusUnprocessableEntity, v, payFormView(v, f))
}

// paymentState is one payment as its page shows it: waiting, paid (with the receipt) or failed.
type paymentState struct {
	ID      string
	State   string // waiting, issuing, paid, failed
	Amount  string // "60,000 XAF"
	Title   string
	Body    string
	Rows    []c.SummaryRow
	Receipt string // the receipt's page
	PDF     string
	Retry   string // where Try again goes
	Poll    bool
}

func (h *handlers) payment(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.pay.status_title")
	s, err := h.paymentState(r, v)
	if err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	web.Render(w, r, http.StatusOK, v, paymentView(v, frame, s))
}

// paymentStatus is the polling target: only the status block, swapped in place.
func (h *handlers) paymentStatus(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, "/fees/payments/"+r.PathValue("id"), http.StatusSeeOther)
		return
	}
	v := web.NewView(r, "web.student.pay.status_title")
	s, err := h.paymentState(r, v)
	if err != nil {
		w.WriteHeader(http.StatusNoContent) // keep what is on screen; the next poll tries again
		return
	}
	web.Render(w, r, http.StatusOK, v, paymentStatusBlock(v, s))
}

func (h *handlers) paymentState(r *http.Request, v web.View) (paymentState, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return paymentState{}, payment.ErrNotFound
	}
	pv, err := h.d.Payments.Get(r.Context(), id)
	if err != nil {
		return paymentState{}, err
	}
	return stateOf(v, pv, dash.Now(r.Context(), h.d.Clock).Location()), nil
}

// stateOf words a payment for its page. Pure, for the render tests.
func stateOf(v web.View, pv payment.View, loc *time.Location) paymentState {
	s := paymentState{ID: pv.ID.String(), Amount: xaf(v, pv.Amount)}
	what := v.T("web.student.pay.for_next")
	retry := "/fees/pay"
	if pv.InstalmentSeq != nil {
		what = count(v.T("web.student.fees.instalment"), *pv.InstalmentSeq)
		retry += "?seq=" + strconv.Itoa(*pv.InstalmentSeq)
	}
	phone := strings.TrimPrefix(pv.PayerMSISDN, "237")
	s.Rows = []c.SummaryRow{{Label: v.T("web.student.pay.row.for"), Value: what},
		{Label: v.T("web.student.pay.row.with"), Value: join(channelName(v, pv.Channel), phone)}}
	switch {
	case pv.Open():
		s.State, s.Poll = "waiting", true
		s.Title = v.T("web.student.pay.waiting.title")
		s.Body = strings.NewReplacer("{phone}", phone, "{amount}", s.Amount).Replace(v.T("web.student.pay.waiting.body"))
		s.Rows = append(s.Rows, c.SummaryRow{Label: v.T("web.student.pay.row.reference"), Value: strings.ToUpper(s.ID[:8]), Mono: true})
	case pv.Status == payment.StatusConfirmed && pv.Receipt == nil:
		s.State, s.Poll = "issuing", true
		s.Title = strings.ReplaceAll(v.T("web.student.pay.paid.title"), "{amount}", s.Amount)
		s.Body = v.T("web.student.pay.issuing")
	case pv.Status == payment.StatusConfirmed:
		rc := pv.Receipt
		s.State = "paid"
		s.Title = strings.ReplaceAll(v.T("web.student.pay.paid.title"), "{amount}", s.Amount)
		s.Body = v.T("web.student.pay.paid.body")
		if rc.BalanceAfter == 0 {
			s.Body = v.T("web.student.pay.paid.all")
		}
		s.Receipt, s.PDF = "/fees/receipts/"+rc.ID.String(), "/fees/receipts/"+rc.ID.String()+"/pdf"
		s.Rows = append(s.Rows,
			c.SummaryRow{Label: v.T("web.student.pay.row.receipt"), Value: rc.Number, Mono: true},
			c.SummaryRow{Label: v.T("web.student.pay.row.when"), Value: dateTime(v, rc.IssuedAt.In(loc))},
			c.SummaryRow{Label: v.T("web.student.pay.row.left"), Value: xaf(v, rc.BalanceAfter)})
	default:
		s.State, s.Retry = "failed", retry
		s.Title = v.T("web.student.pay.failed.title")
		code := "other"
		if pv.FailureCode != nil {
			switch *pv.FailureCode {
			case payment.FailureDeclined, payment.FailureTimeout, payment.FailureUnavailable:
				code = *pv.FailureCode
			}
		}
		s.Body = v.T("web.student.pay.failure." + code)
	}
	return s
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		w.Header().Set("HX-Redirect", to)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}
