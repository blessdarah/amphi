package student

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/i18n"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Fees (Student flows S-06, Paper "S04-01 / S04-W01 · Fee statement"): any hold first, with what
// lifts it; then what is due now with Pay and Upload a slip; the instalments; what the invoice is
// made of and the waivers; recent receipts and bank slips. Every number comes from fee.GetMyFees
// and payment.ListMine / ListMySlips, as on /v1.

type feesPage struct {
	Frame    homePage
	Year     string
	Summary  string // the line under the title
	NoFees   bool   // no invoice this year
	Holds    []holdAlert
	Review   bool // a bank slip is waiting: the hold lifts once it's confirmed
	Due      *dueCard
	Rows     []c.TaskRowProps // instalments
	Left     string           // "Left to pay 130,000"
	Lines    []moneyRow
	Waivers  []moneyRow
	Total    string
	Receipts []receiptRow
	Slips    string // "1 pending · 1 to fix"; empty with none
}

type holdAlert struct {
	Title, Body, Action, Href string
}

type dueCard struct {
	Label   string // "Due now" or "Next instalment"
	Amount  string // "60,000"
	When    string // "Instalment 1 · was due Wed 30 Sep"
	Overdue bool
	Pay     string // "Pay 60,000 XAF"
	Href    string
	Paid    string // "Paid 25,000 · waived 20,000"
	Year    string // "Year 175,000"
	Percent int
}

type moneyRow struct{ Label, Amount string }

type receiptRow struct {
	Number, Sub, Href, PDF string
}

func (h *handlers) fees(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.fees.title")
	today := dash.Today(dash.Now(ctx, h.d.Clock))
	p := feesPage{Frame: frame}
	fv, err := h.d.Fees.GetMyFees(ctx)
	switch {
	case errors.Is(err, fee.ErrNoInvoice):
		p.NoFees = true
	case err != nil:
		h.problem(w, r, v, frame, err)
		return
	default:
		p = buildFees(v, fv, today, p)
	}
	if ps, err := h.d.Payments.ListMine(ctx); err == nil {
		for _, pv := range ps {
			if pv.Receipt != nil && len(p.Receipts) < 3 {
				p.Receipts = append(p.Receipts, receiptRowFor(v, *pv.Receipt, dash.Now(ctx, h.d.Clock).Location()))
			}
		}
	}
	if bs, err := h.d.Payments.ListMySlips(ctx); err == nil {
		pending, rejected := 0, 0
		for _, b := range bs {
			switch b.StudentState() {
			case "pending":
				pending++
			case "rejected":
				rejected++
			}
		}
		p.Review = pending > 0 && len(p.Holds) > 0
		var parts []string
		if pending > 0 {
			parts = append(parts, count(v.T("web.student.slips.count_pending"), pending))
		}
		if rejected > 0 {
			parts = append(parts, count(v.T("web.student.slips.count_rejected"), rejected))
		}
		p.Slips = strings.Join(parts, " · ")
	}
	web.Render(w, r, http.StatusOK, v, feesView(v, p))
}

// buildFees turns the S-06 read model into the page. Pure, for the render tests.
func buildFees(v web.View, fv fee.FeesView, today time.Time, p feesPage) feesPage {
	p.Year = fv.AcademicYear
	for _, hd := range fv.Holds {
		a := holdAlert{Title: i18n.T(v.Locale, "hold."+hd.Kind), Body: i18n.T(v.Locale, hd.Gate.Reason)}
		if cl := hd.Gate.Clear; cl != nil && cl.Type == "pay_instalment" {
			if seq, ok := cl.Params["seq"].(int); ok {
				a.Action = count(v.T("web.student.fees.hold.pay"), seq)
				a.Href = "/fees/pay?seq=" + strconv.Itoa(seq)
			}
		}
		p.Holds = append(p.Holds, a)
	}
	s := fv.Summary
	if n := fv.NextInstalment; n != nil {
		d := &dueCard{Amount: dash.Number(v, int64(n.Amount)), Overdue: n.Overdue, Href: "/fees/pay?seq=" + strconv.Itoa(n.Seq),
			Pay: strings.ReplaceAll(v.T("web.student.fees.pay"), "{amount}", dash.Number(v, int64(n.Amount)))}
		d.Label = v.T("web.student.fees.due.next")
		when := strings.ReplaceAll(v.T("web.student.fees.due.on"), "{date}", dash.ShortDate(v, n.DueOn))
		if n.Overdue {
			d.Label = v.T("web.student.fees.due.now")
			when = strings.ReplaceAll(v.T("web.student.fees.due.was"), "{date}", dash.ShortDate(v, n.DueOn))
		}
		d.When = count(v.T("web.student.fees.instalment"), n.Seq) + " · " + when
		d.Paid = strings.ReplaceAll(v.T("web.student.fees.paid"), "{amount}", dash.Number(v, int64(s.Paid)))
		if s.Waived > 0 {
			d.Paid += " · " + strings.ReplaceAll(v.T("web.student.fees.waived"), "{amount}", dash.Number(v, int64(s.Waived)))
		}
		d.Year = strings.ReplaceAll(v.T("web.student.fees.year_total"), "{amount}", dash.Number(v, int64(s.Total)))
		if s.Total > 0 {
			d.Percent = int(int64(s.Paid+s.Waived) * 100 / int64(s.Total))
		}
		p.Due = d
	}
	switch {
	case len(p.Holds) > 0 && p.Due != nil:
		p.Summary = v.T("web.student.fees.summary.hold")
	case p.Due != nil && p.Due.Overdue:
		p.Summary = v.T("web.student.fees.summary.overdue")
	case p.Due != nil:
		p.Summary = strings.ReplaceAll(v.T("web.student.fees.summary.next"), "{date}", dash.ShortDate(v, fv.NextInstalment.DueOn))
	default:
		p.Summary = v.T("web.student.fees.summary.paid")
	}
	for _, in := range fv.Instalments {
		row := c.TaskRowProps{Icon: c.IconMoney, Tint: "sage", Title: count(v.T("web.student.fees.instalment"), in.Seq),
			Due: dash.Number(v, int64(in.Amount)), DueTone: c.Neutral}
		left := in.Amount - in.Paid
		switch in.Status {
		case fee.InstalmentPaidStatus:
			row.Icon, row.Sub, row.DueTone = c.IconCheck, v.T("web.student.fees.row.paid"), c.Success
		case fee.InstalmentOverdue:
			row.Icon, row.Tint, row.Flag, row.DueTone = c.IconExclaim, "rose", c.Danger, c.Danger
			row.Sub = strings.ReplaceAll(v.T("web.student.fees.row.overdue"), "{date}", dash.ShortDate(v, in.DueOn))
			row.Href = "/fees/pay?seq=" + strconv.Itoa(in.Seq)
		default:
			row.Icon, row.Tint = c.IconCalendar, "blue"
			row.Sub = strings.ReplaceAll(v.T("web.student.fees.row.due"), "{date}", dash.ShortDate(v, in.DueOn))
			row.Href = "/fees/pay?seq=" + strconv.Itoa(in.Seq)
		}
		if in.Paid > 0 && left > 0 {
			row.Sub += " · " + strings.ReplaceAll(v.T("web.student.fees.row.part"), "{amount}", dash.Number(v, int64(left)))
		}
		p.Rows = append(p.Rows, row)
	}
	p.Left = strings.ReplaceAll(v.T("web.student.fees.left"), "{amount}", dash.Number(v, int64(s.Balance)))
	for _, l := range fv.Lines {
		p.Lines = append(p.Lines, moneyRow{Label: l.Label, Amount: dash.Number(v, int64(l.Amount))})
	}
	for _, wv := range fv.Waivers {
		p.Waivers = append(p.Waivers, moneyRow{Label: wv.Sponsor, Amount: "−" + dash.Number(v, int64(wv.Amount))})
	}
	p.Total = dash.Number(v, int64(s.Total))
	return p
}

func receiptRowFor(v web.View, rc payment.Receipt, loc *time.Location) receiptRow {
	return receiptRow{Number: rc.Number, Href: "/fees/receipts/" + rc.ID.String(), PDF: "/fees/receipts/" + rc.ID.String() + "/pdf",
		Sub: join(dash.ShortDate(v, rc.IssuedAt.In(loc)), channelName(v, rc.Channel), xaf(v, rc.Amount))}
}

// frame loads what the student frame shows (name, matricule, year). Staff and anyone without a
// student record get the 404: these pages are a student's own.
func (h *handlers) frame(w http.ResponseWriter, r *http.Request, section string) (homePage, bool) {
	ctx := r.Context()
	m, err := h.d.Me.Get(ctx)
	if err != nil || m.Student == nil {
		web.NotFound(w, r)
		return homePage{}, false
	}
	p := homePage{Name: strings.TrimSpace(m.GivenNames + " " + m.FamilyName), Matricule: m.Student.Matricule,
		Initials: dash.Initials(m.GivenNames + " " + m.FamilyName), Section: section}
	if h.d.Calendar != nil {
		if term := dash.CurrentTerm(ctx, h.d.Calendar, dash.Today(dash.Now(ctx, h.d.Clock))); term.Year != nil {
			p.Year = term.Year.Code
		}
	}
	return p, true
}

// problem shows an error that stops a money page, in the student frame.
func (h *handlers) problem(w http.ResponseWriter, r *http.Request, v web.View, frame homePage, err error) {
	status := http.StatusInternalServerError
	var e *apperr.Error
	if errors.As(err, &e) {
		status = e.Status
	}
	if status == http.StatusNotFound {
		web.NotFound(w, r)
		return
	}
	web.Render(w, r, status, v, moneyProblem(v, frame, errMessage(v.Locale, "", err)))
}

// errMessage is an error in the page's language: a field's own message under prefix
// ("web.student.slips.invalid.amount"), else the error code's, else a generic one.
func errMessage(locale, prefix string, err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		if f, ok := e.Params["field"].(string); ok && prefix != "" {
			if s := i18n.T(locale, prefix+f); s != prefix+f {
				return s
			}
		}
		if s := i18n.T(locale, string(e.Code)); s != string(e.Code) && e.Code != apperr.CodeBadRequest && e.Code != apperr.CodeInternal {
			return s
		}
	}
	return i18n.T(locale, "web.student.fees.money.failed")
}

// invalidField is a form value the page itself can't read (not a number, not a date).
func invalidField(field string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field})
}

// errField is the form field an error is about, or "".
func errField(err error) string {
	var e *apperr.Error
	if !errors.As(err, &e) {
		return ""
	}
	f, _ := e.Params["field"].(string)
	return f
}

func xaf(v web.View, a money.XAF) string {
	return strings.ReplaceAll(v.T("web.student.fees.money.xaf"), "{amount}", dash.Number(v, int64(a)))
}

func channelName(v web.View, ch payment.Channel) string {
	return v.T("web.student.fees.money.channel." + string(ch))
}

func count(tmpl string, n int) string { return strings.ReplaceAll(tmpl, "{n}", strconv.Itoa(n)) }

func dateTime(v web.View, t time.Time) string {
	return dash.ShortDate(v, t) + ", " + t.Format("15:04")
}
