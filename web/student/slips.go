package student

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/payment"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Bank slips (Student flows S-08, Paper "S04-06 · Bank slip · pending confirmation"): the
// student's slips with the one state they see (pending, confirmed, rejected with the reason), the
// form for a new one and the same form to fix and resubmit a rejected one.
//
// The photo goes to the object store through the service's presigned PUT (payment.SlipUploadURL,
// ADR-011). The page posts it here as an ordinary file field, so it works without JavaScript,
// and the server makes the PUT; the service then checks the stored file when the slip is
// submitted.

type slipsPage struct {
	Frame homePage
	Sent  bool
	List  listCardProps
	Rows  []c.TaskRowProps
}

type slipForm struct {
	Frame    homePage
	ID       string // empty for a new slip
	Version  string
	Reason   string // why it was rejected
	Bank     string
	Branch   string
	Ref      string
	Amount   string
	PaidOn   string
	Today    string
	HasPhoto bool // resubmitting: the old photo is kept unless a new one is chosen
	Errors   map[string]string
	Alert    string
}

func (h *handlers) slips(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.slips.title")
	bs, err := h.d.Payments.ListMySlips(r.Context())
	if err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	p := slipsOf(v, listOf(r, "/fees/slips", "", "state"), bs)
	p.Frame, p.Sent = frame, r.URL.Query().Get("sent") == "1"
	web.Render(w, r, http.StatusOK, v, slipsView(v, p))
}

// slipStates are the slips' filter tabs after All (payment.BankSlip.StudentState).
var slipStates = []string{"pending", "confirmed", "rejected"}

// slipsOf is the slips list: filter tabs by state with counts, the page of rows, the pager.
// Pure, for the render tests.
func slipsOf(v web.View, l list, bs []payment.BankSlip) slipsPage {
	state := filterOf(l, "state", slipStates)
	counts := map[string]int{}
	var shown []payment.BankSlip
	for _, b := range bs {
		s := b.StudentState()
		counts[s]++
		if state == "" || s == state {
			shown = append(shown, b)
		}
	}
	page := web.Slice(&l.Table, shown)
	var p slipsPage
	if len(bs) > 0 {
		p.List = listCardProps{Label: v.T("web.student.slips.filter"), Tabs: stateTabs(v, l, "state", "web.student.slips.state.", slipStates, counts, len(bs))}
	}
	if len(shown) > 0 {
		pg := l.pager(v, len(shown), len(page))
		p.List.Pager = &pg
	}
	for _, b := range page {
		p.Rows = append(p.Rows, slipRow(v, b))
	}
	return p
}

// slipRow is one slip in the list. Pure, for the render tests.
func slipRow(v web.View, b payment.BankSlip) c.TaskRowProps {
	row := c.TaskRowProps{Icon: c.IconInstitution, Tint: "sun", Title: xaf(v, b.Amount) + " · " + b.BankCode,
		Sub: join(b.Reference, strings.ReplaceAll(v.T("web.student.slips.paid_on"), "{date}", dash.ShortDate(v, b.PaidOn)))}
	switch b.StudentState() {
	case "confirmed":
		row.Icon, row.Tint, row.Due, row.DueTone = c.IconCheck, "sage", v.T("web.student.slips.state.confirmed"), c.Success
		if b.ConfirmedAmount != nil && *b.ConfirmedAmount != b.Amount {
			row.Title = xaf(v, *b.ConfirmedAmount) + " · " + b.BankCode
		}
	case "rejected":
		row.Icon, row.Tint, row.Flag, row.Due, row.DueTone = c.IconExclaim, "rose", c.Danger, v.T("web.student.slips.state.rejected"), c.Danger
		reason := ""
		if b.RejectReason != nil {
			reason = *b.RejectReason
		}
		row.Sub = join(reason, v.T("web.student.slips.fix"))
		row.Href = "/fees/slips/" + b.ID.String()
	default:
		row.Due, row.DueTone = v.T("web.student.slips.state.pending"), c.Warning
	}
	return row
}

func (h *handlers) newSlip(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.slips.new_title")
	web.Render(w, r, http.StatusOK, v, slipFormView(v, slipForm{Frame: frame, Today: h.today(r)}))
}

func (h *handlers) editSlip(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.slips.fix_title")
	b, err := h.mySlip(r)
	if err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	if b.Status != payment.SlipRejected { // only a rejected slip can be changed
		redirect(w, r, "/fees/slips")
		return
	}
	f := slipForm{Frame: frame, ID: b.ID.String(), Version: strconv.Itoa(b.Version), Bank: b.BankCode, Branch: b.Branch, Ref: b.Reference,
		Amount: strconv.FormatInt(int64(b.Amount), 10), PaidOn: b.PaidOn.Format(time.DateOnly), Today: h.today(r), HasPhoto: b.FileKey != nil}
	if b.RejectReason != nil {
		f.Reason = *b.RejectReason
	}
	web.Render(w, r, http.StatusOK, v, slipFormView(v, f))
}

// submitSlip is both a new slip (POST /fees/slips) and a resubmitted one (POST /fees/slips/{id}).
func (h *handlers) submitSlip(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	ctx := r.Context()
	if err := r.ParseMultipartForm(payment.MaxSlipBytes + 1<<20); err != nil && err != http.ErrNotMultipart {
		_ = r.ParseForm()
	}
	f := slipForm{Frame: frame, ID: r.PathValue("id"), Version: r.FormValue("version"), Bank: r.FormValue("bankCode"), Branch: r.FormValue("branch"),
		Ref: r.FormValue("reference"), Amount: strings.TrimSpace(r.FormValue("amount")), PaidOn: r.FormValue("paidOn"), Today: h.today(r)}
	title := "web.student.slips.new_title"
	var old *payment.BankSlip
	if f.ID != "" {
		title = "web.student.slips.fix_title"
		b, err := h.mySlip(r)
		if err != nil {
			h.problem(w, r, web.NewView(r, title), frame, err)
			return
		}
		old, f.HasPhoto = &b, b.FileKey != nil
		if b.RejectReason != nil {
			f.Reason = *b.RejectReason
		}
	}
	v := web.NewView(r, title)
	fail := func(field string, err error) {
		if field == "" {
			field = errField(err)
		}
		switch field {
		case "bankCode", "branch", "reference", "amount", "paidOn", "file":
			f.Errors = map[string]string{field: errMessage(v.Locale, "web.student.slips.invalid.", err)}
		default:
			f.Alert = errMessage(v.Locale, "web.student.slips.invalid.", err)
		}
		web.Render(w, r, http.StatusUnprocessableEntity, v, slipFormView(v, f))
	}

	in := payment.SlipInput{BankCode: f.Bank, Branch: f.Branch, Reference: f.Ref}
	amount, err := strconv.ParseInt(strings.ReplaceAll(strings.ReplaceAll(f.Amount, ",", ""), " ", ""), 10, 64)
	if err != nil || amount <= 0 {
		fail("amount", invalidField("amount"))
		return
	}
	in.Amount = money.XAF(amount)
	if in.PaidOn, err = time.Parse(time.DateOnly, f.PaidOn); err != nil {
		fail("paidOn", invalidField("paidOn"))
		return
	}
	key, err := h.uploadSlipPhoto(r)
	switch {
	case err != nil:
		fail("file", err)
		return
	case key == "" && old != nil && old.FileKey != nil:
		key = *old.FileKey
	case key == "":
		fail("file", payment.ErrSlipFile)
		return
	}
	in.FileKey = key
	if old != nil {
		version, _ := strconv.Atoi(f.Version)
		_, err = h.d.Payments.ResubmitSlip(ctx, old.ID, version, in)
	} else {
		_, err = h.d.Payments.SubmitSlip(ctx, in)
	}
	if err != nil {
		fail("", err)
		return
	}
	redirect(w, r, "/fees/slips?sent=1")
}

// uploadSlipPhoto puts the chosen photo in the store and returns its key; "" when none was chosen.
func (h *handlers) uploadSlipPhoto(r *http.Request) (string, error) {
	file, _, err := r.FormFile("file")
	if err != nil {
		return "", nil
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, payment.MaxSlipBytes+1))
	if err != nil {
		return "", err
	}
	if len(b) == 0 {
		return "", nil
	}
	if len(b) > payment.MaxSlipBytes {
		return "", payment.ErrSlipFile
	}
	ct, _, _ := mime.ParseMediaType(http.DetectContentType(b))
	slot, err := h.d.Payments.SlipUploadURL(r.Context(), ct)
	if err != nil {
		return "", err
	}
	if err := putFile(r.Context(), h.uploads(), slot.URL, ct, b); err != nil {
		return "", err
	}
	return slot.Key, nil
}

func putFile(ctx context.Context, client *http.Client, url, contentType string, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("slip upload: %s", res.Status)
	}
	return nil
}

func (h *handlers) uploads() *http.Client {
	if h.d.Uploads != nil {
		return h.d.Uploads
	}
	return http.DefaultClient
}

// mySlip is the signed-in student's slip {id}, from their own list.
func (h *handlers) mySlip(r *http.Request) (payment.BankSlip, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return payment.BankSlip{}, payment.ErrSlipNotFound
	}
	bs, err := h.d.Payments.ListMySlips(r.Context())
	if err != nil {
		return payment.BankSlip{}, err
	}
	for _, b := range bs {
		if b.ID == id {
			return b, nil
		}
	}
	return payment.BankSlip{}, payment.ErrSlipNotFound
}

func (h *handlers) today(r *http.Request) string {
	return dash.Today(dash.Now(r.Context(), h.d.Clock)).Format(time.DateOnly)
}
