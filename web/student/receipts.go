package student

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/payment"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Payment history and receipts (Student flows S-09): every payment newest first with its state,
// a receipt's page (number, what it paid off, the balance after) and its PDF, which carries the
// verification QR (payment.MyReceiptPDF).

type historyPage struct {
	Frame homePage
	List  listCardProps
	Rows  []c.TaskRowProps
}

type receiptPage struct {
	Frame   homePage
	Number  string
	Amount  string
	Revoked bool
	Rows    []c.SummaryRow
	PDF     string
}

func (h *handlers) history(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.receipts.history_title")
	ps, err := h.d.Payments.ListMine(r.Context())
	if err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	p := historyOf(v, listOf(r, "/fees/payments", "", "state"), ps, dash.Now(r.Context(), h.d.Clock).Location())
	p.Frame = frame
	web.Render(w, r, http.StatusOK, v, historyView(v, p))
}

// payStates are the history's filter tabs after All, in the student's words.
var payStates = []string{"confirmed", "pending", "failed"}

func payState(pv payment.View) string {
	switch {
	case pv.Status == payment.StatusConfirmed:
		return "confirmed"
	case pv.Open():
		return "pending"
	}
	return "failed"
}

// historyOf is the history page: filter tabs by state with counts, the page of rows, the pager.
// Pure, for the render tests.
func historyOf(v web.View, l list, ps []payment.View, loc *time.Location) historyPage {
	state := filterOf(l, "state", payStates)
	counts := map[string]int{}
	var shown []payment.View
	for _, pv := range ps {
		s := payState(pv)
		counts[s]++
		if state == "" || s == state {
			shown = append(shown, pv)
		}
	}
	page := web.Slice(&l.Table, shown)
	var p historyPage
	if len(ps) > 0 {
		p.List = listCardProps{Label: v.T("web.student.receipts.filter"), Tabs: stateTabs(v, l, "state", "web.student.receipts.state.", payStates, counts, len(ps))}
	}
	if len(shown) > 0 {
		pg := l.pager(v, len(shown), len(page))
		p.List.Pager = &pg
	}
	for _, pv := range page {
		p.Rows = append(p.Rows, historyRow(v, pv, loc))
	}
	return p
}

// historyRow is one payment in the history. Pure, for the render tests.
func historyRow(v web.View, pv payment.View, loc *time.Location) c.TaskRowProps {
	row := c.TaskRowProps{Icon: c.IconMoney, Tint: "blue", Title: xaf(v, pv.Amount) + " · " + channelName(v, pv.Channel),
		Href: "/fees/payments/" + pv.ID.String()}
	at := pv.CreatedAt
	if pv.ConfirmedAt != nil {
		at = *pv.ConfirmedAt
	}
	what := ""
	if pv.InstalmentSeq != nil {
		what = count(v.T("web.student.fees.instalment"), *pv.InstalmentSeq)
	}
	row.Sub = join(dateTime(v, at.In(loc)), what)
	switch {
	case pv.Status == payment.StatusConfirmed:
		row.Icon, row.Tint, row.Due, row.DueTone = c.IconCheck, "sage", v.T("web.student.receipts.state.confirmed"), c.Success
		if pv.Receipt != nil {
			row.Sub = join(pv.Receipt.Number, row.Sub)
			row.Href = "/fees/receipts/" + pv.Receipt.ID.String()
		}
	case pv.Open():
		row.Icon, row.Due, row.DueTone = c.IconClock, v.T("web.student.receipts.state.pending"), c.Warning
	default:
		row.Icon, row.Tint, row.Due, row.DueTone = c.IconCross, "stone", v.T("web.student.receipts.state.failed"), c.Danger
	}
	return row
}

func (h *handlers) receipt(w http.ResponseWriter, r *http.Request) {
	frame, ok := h.frame(w, r, "fees")
	if !ok {
		return
	}
	v := web.NewView(r, "web.student.receipts.title")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	rc, err := h.d.Payments.MyReceipt(r.Context(), id)
	if err != nil {
		h.problem(w, r, v, frame, err)
		return
	}
	p := receiptFor(v, rc, dash.Now(r.Context(), h.d.Clock).Location())
	p.Frame = frame
	web.Render(w, r, http.StatusOK, v, receiptView(v, p))
}

// receiptFor words a receipt for its page. Pure, for the render tests.
func receiptFor(v web.View, rc payment.Receipt, loc *time.Location) receiptPage {
	p := receiptPage{Number: rc.Number, Amount: xaf(v, rc.Amount), Revoked: rc.Status == "revoked", PDF: "/fees/receipts/" + rc.ID.String() + "/pdf"}
	p.Rows = []c.SummaryRow{
		{Label: v.T("web.student.receipts.row.number"), Value: rc.Number, Mono: true},
		{Label: v.T("web.student.receipts.row.student"), Value: rc.HolderName, Detail: rc.Matricule},
		{Label: v.T("web.student.receipts.row.date"), Value: dateTime(v, rc.IssuedAt.In(loc))},
		{Label: v.T("web.student.receipts.row.method"), Value: channelName(v, rc.Channel)},
	}
	for _, part := range rc.Parts {
		p.Rows = append(p.Rows, c.SummaryRow{Label: count(v.T("web.student.fees.instalment"), part.Seq),
			Value: strings.ReplaceAll(v.T("web.student.fees.money.xaf"), "{amount}", dash.Number(v, part.Amount))})
	}
	p.Rows = append(p.Rows,
		c.SummaryRow{Label: v.T("web.student.receipts.row.balance"), Value: xaf(v, rc.BalanceAfter)},
		c.SummaryRow{Label: v.T("web.student.receipts.row.verify"), Value: rc.VerificationCode, Mono: true})
	return p
}

// receiptPDF downloads the receipt; its QR points back to this school's host.
func (h *handlers) receiptPDF(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	b, number, err := h.d.Payments.MyReceiptPDF(r.Context(), id, baseURL(r))
	if err != nil {
		if frame, ok := h.frame(w, r, "fees"); ok {
			h.problem(w, r, web.NewView(r, "web.student.receipts.title"), frame, err)
		}
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+number+`.pdf"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(b)
}

// baseURL is the school's address as the request came in, as the API's receipt PDF does.
func baseURL(r *http.Request) string {
	scheme := "https"
	if host, _, _ := strings.Cut(r.Host, ":"); strings.HasSuffix(host, ".localhost") {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}
