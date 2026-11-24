package admin

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/payment"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Money → Reconciliation (A-10, Paper P2-10 "Daily reconciliation", "Match payment drawer"):
// today's total and the queues with their age; bank slips a cashier confirms against the
// statement or rejects with a reason; confirmed slips the Bursar approves, one by one or in a
// batch, never the ones they confirmed themselves (BR-ACCESS-003); bank statement import; and
// the unmatched lines a cashier assigns to a student or closes. Ticked rows take the bulk bar
// (Paper "09 Tables"): reject slips with one reason, approve slips, close lines with one outcome
// and reason. Confirming a slip (its statement reference and amount) and assigning a line (its
// student) need each row's own answer, so they stay one at a time. The cashier and the Bursar both
// read everything; what each may do follows payment.Service's rights.
//
// Overlays open from the URL (?confirm=<slip>, ?reject=<slip>, ?assign=<line>, ?close=<line>,
// ?import=1), so they work without JavaScript and a failed form comes back with it open.

type payRights struct {
	Confirm bool // cashier: confirm, reject, import, assign, close
	Approve bool // Bursar
	Me      uuid.UUID
}

// CanApprove: the Bursar may approve this slip, unless they confirmed it.
func (r payRights) CanApprove(b payment.BankSlip) bool {
	return r.Approve && b.Status == payment.SlipConfirmed && (b.ConfirmedBy == nil || *b.ConfirmedBy != r.Me)
}

type reconPage struct {
	R       payRights
	Rec     payment.Reconciliation
	Now     time.Time
	Tab     string // check, approve, lines, done
	Slips   []payment.BankSlip
	Lines   []payment.StatementLine
	Holders map[uuid.UUID]payment.Holder
	Flash   []string
	Failed  string // what a single approval couldn't do

	Bulk   *c.BulkProps       // the bar, for whoever may act on the tab's rows
	Report *c.BulkReportProps // what a bulk action just did

	// the queue as a records table (Paper "09 Tables"): ?tab=, ?bank=, ?status= (done), ?q=, ?page=, ?rows=
	T         web.Table
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps

	Confirm *slipForm
	Reject  *slipForm
	Assign  *lineForm
	Close   *lineForm
	Import  *importForm
}

type slipForm struct {
	Slip                     payment.BankSlip
	StatementRef, Amount, Re string
	Errs                     map[string]string
	Alert                    string
}

type lineForm struct {
	Line                       payment.StatementLine
	Matricule, Reason, Outcome string
	Errs                       map[string]string
	Alert                      string
}

type importForm struct {
	Bank, Lines string
	Errs        map[string]string
	Alert       string
}

// overlays posted back with errors.
type reconOverlay struct {
	confirm, reject *slipForm
	assign, close   *lineForm
	imp             *importForm
}

func (h *handlers) reconciliation(w http.ResponseWriter, r *http.Request) {
	h.renderReconciliation(w, r, http.StatusOK, r.URL.Query().Get("tab"), nil)
}

func (h *handlers) payRightsFor(r *http.Request) payRights {
	ctx := r.Context()
	a, _ := actor.From(ctx)
	return payRights{Confirm: h.d.Payments.CanConfirm(ctx), Approve: h.d.Payments.CanApprove(ctx), Me: a.UserID}
}

func (h *handlers) renderReconciliation(w http.ResponseWriter, r *http.Request, status int, tab string, o *reconOverlay) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.reconciliation.title")
	rec, err := h.d.Payments.Reconciliation(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := reconPage{R: h.payRightsFor(r), Rec: rec, Now: dash.Now(ctx, h.d.Clock), Tab: tab}
	if !slices.Contains([]string{"check", "approve", "lines", "done"}, p.Tab) {
		p.Tab = "check"
		if p.R.Approve && !p.R.Confirm {
			p.Tab = "approve"
		}
	}
	p.T = reconTable(r, p.Tab)
	if err := h.loadReconQueue(ctx, v, &p); err != nil {
		h.problem(w, r, err)
		return
	}
	students := make([]uuid.UUID, 0, len(p.Slips))
	for _, b := range p.Slips {
		students = append(students, b.StudentID)
	}
	if p.Holders, err = h.d.Payments.Holders(ctx, students); err != nil {
		h.problem(w, r, err)
		return
	}
	p.Flash, p.Failed = reconFlash(v, r.URL.Query()), reconFailed(v, r.URL.Query())
	p.Bulk, p.Report = reconBulk(v, p), web.BulkReportOf(r)
	if o == nil {
		o = h.reconOverlayFromURL(r.URL.Query(), p)
	}
	p.Confirm, p.Reject, p.Assign, p.Close, p.Import = o.confirm, o.reject, o.assign, o.close, o.imp
	web.Render(w, r, status, v, reconciliationView(v, h.moneyShell(r, v, "reconciliation"), p))
}

// reconTransient are the query keys of one-off things (overlays, notices) that the table's
// links leave behind.
var reconTransient = []string{"done", "approved", "failed", "why", "imported", "matched", "unmatched", "duplicates",
	"confirm", "reject", "assign", "close", "import"}

// reconTable is the queue's place in its table, on the page's own path (a form posted back
// renders it too).
func reconTable(r *http.Request, tab string) web.Table {
	t := web.TableOf(r.URL)
	t.Path = "/admin/reconciliation"
	for _, k := range reconTransient {
		t.Query.Del(k)
	}
	t.Query.Set("tab", tab)
	return t
}

// here is the queue as it stands (tab, filters, page) with no overlay open.
func (p reconPage) here() string { return p.T.Href("page", strconv.Itoa(p.T.Page)) }

// open is the queue as it stands with an overlay open on a row (?confirm=<slip> …).
func (p reconPage) open(key, id string) string {
	return p.T.Href(key, id, "page", strconv.Itoa(p.T.Page))
}

// reconSlipStatuses are the slips a tab lists; on Done, ?status= narrows to approved or rejected.
func reconSlipStatuses(tab, status string) []payment.SlipStatus {
	switch tab {
	case "approve":
		return []payment.SlipStatus{payment.SlipConfirmed}
	case "done":
		switch payment.SlipStatus(status) {
		case payment.SlipApproved, payment.SlipRejected:
			return []payment.SlipStatus{payment.SlipStatus(status)}
		}
		return []payment.SlipStatus{payment.SlipApproved, payment.SlipRejected}
	}
	return []payment.SlipStatus{payment.SlipPending}
}

// loadReconQueue reads the tab's page of slips or lines (paged in SQL) and builds the table:
// tabs, search, the bank (and on Done, status) filter, the pager.
func (h *handlers) loadReconQueue(ctx context.Context, v web.View, p *reconPage) error {
	t := &p.T
	search, bank := t.Get("q"), t.Get("bank")
	var (
		total    int
		banks    map[string]int
		statuses map[payment.SlipStatus]int
	)
	fetch := func() error {
		if p.Tab == "lines" {
			lp, err := h.d.Payments.PageLines(ctx, payment.LineQuery{Status: payment.LineUnmatched, Bank: bank, Search: search, Offset: t.Offset(), Limit: t.Size})
			p.Lines, total, banks = lp.Lines, lp.Total, lp.Banks
			return err
		}
		sp, err := h.d.Payments.PageSlips(ctx, payment.SlipQuery{Statuses: reconSlipStatuses(p.Tab, t.Get("status")), Bank: bank, Search: search,
			Newest: p.Tab == "done", Offset: t.Offset(), Limit: t.Size})
		p.Slips, total, banks, statuses = sp.Slips, sp.Total, sp.Banks, sp.Statuses
		return err
	}
	if err := fetch(); err != nil {
		return err
	}
	if len(p.Slips)+len(p.Lines) == 0 && total > 0 && t.Page > 1 { // past the end: the last page
		t.Page = (total + t.Size - 1) / t.Size
		if err := fetch(); err != nil {
			return err
		}
	}
	reconTableProps(v, p, total, banks, statuses)
	return nil
}

// reconTableProps builds the queue's table from its page: tabs with the queues' counts, the
// search, the bank filter (and on Done the status), how many match and the pager.
func reconTableProps(v web.View, p *reconPage, total int, banks map[string]int, statuses map[payment.SlipStatus]int) {
	t := &p.T
	search := t.Get("q")
	p.Pager = t.Pager(v, total, len(p.Slips)+len(p.Lines))

	codes := slices.Sorted(maps.Keys(banks))
	bankOpts := make([]web.FilterValue, 0, len(codes))
	for _, code := range codes {
		bankOpts = append(bankOpts, web.FilterValue{Value: code, Label: code, Count: banks[code]})
	}
	filters := []web.Filter{{Key: "bank", Label: v.T("web.admin.reconciliation.col.bank"), Options: bankOpts}}
	if p.Tab == "done" {
		filters = append(filters, web.Filter{Key: "status", Label: v.T("web.admin.reconciliation.col.status"), Options: []web.FilterValue{
			{Value: string(payment.SlipApproved), Label: v.T("web.admin.reconciliation.status.approved"), Count: statuses[payment.SlipApproved]},
			{Value: string(payment.SlipRejected), Label: v.T("web.admin.reconciliation.status.rejected"), Count: statuses[payment.SlipRejected]},
		}})
	}
	match, placeholder := plural(total, "web.admin.reconciliation.match_slips_one", "web.admin.reconciliation.match_slips"), "web.admin.reconciliation.search_slips"
	if p.Tab == "lines" {
		match, placeholder = plural(total, "web.admin.reconciliation.match_lines_one", "web.admin.reconciliation.match_lines"), "web.admin.reconciliation.search_lines"
	}
	p.FilterBar = t.Filters(v, v.T(match), total, filters...)
	p.Search = c.SearchProps{Action: t.Path, Value: search, Placeholder: v.T(placeholder), Hidden: t.Keep("q")}

	tab := func(key, label string, n int, show bool) c.Tab {
		tb := c.Tab{Label: v.T(label), Href: t.Href("tab", key, "status", ""), Active: p.Tab == key}
		if show {
			tb.Count = strconv.Itoa(n)
		}
		return tb
	}
	p.Tabs = []c.Tab{
		tab("check", "web.admin.reconciliation.tab.check", p.Rec.SlipsToCheck, true),
		tab("approve", "web.admin.reconciliation.tab.approve", p.Rec.SlipsToApprove, true),
		tab("lines", "web.admin.reconciliation.tab.lines", p.Rec.UnmatchedLines, true),
		tab("done", "web.admin.reconciliation.tab.done", 0, false),
	}
}

// reconOverlayFromURL opens the overlay the URL asks for, if the caller may use it and the
// slip or line is on the page.
func (h *handlers) reconOverlayFromURL(q url.Values, p reconPage) *reconOverlay {
	o := &reconOverlay{}
	if !p.R.Confirm {
		return o
	}
	findSlip := func(id string) (payment.BankSlip, bool) {
		for _, b := range p.Slips {
			if b.ID.String() == id {
				return b, true
			}
		}
		return payment.BankSlip{}, false
	}
	findLine := func(id string) (payment.StatementLine, bool) {
		for _, l := range p.Lines {
			if l.ID.String() == id {
				return l, true
			}
		}
		return payment.StatementLine{}, false
	}
	if b, ok := findSlip(q.Get("confirm")); ok && b.Status == payment.SlipPending {
		o.confirm = &slipForm{Slip: b, StatementRef: b.Reference, Errs: map[string]string{}}
	}
	if b, ok := findSlip(q.Get("reject")); ok {
		o.reject = &slipForm{Slip: b, Errs: map[string]string{}}
	}
	if l, ok := findLine(q.Get("assign")); ok {
		o.assign = &lineForm{Line: l, Errs: map[string]string{}}
	}
	if l, ok := findLine(q.Get("close")); ok {
		o.close = &lineForm{Line: l, Outcome: string(payment.LineExternal), Errs: map[string]string{}}
	}
	if q.Get("import") == "1" {
		o.imp = &importForm{Errs: map[string]string{}}
	}
	return o
}

// reconFlash is what the last action did, from the redirect's query: numbers and known codes only.
func reconFlash(v web.View, q url.Values) []string {
	var out []string
	n := func(k string) int { x, _ := strconv.Atoi(q.Get(k)); return x }
	switch q.Get("done") {
	case "confirmed":
		out = append(out, v.T("web.admin.reconciliation.done.confirmed"))
	case "rejected":
		out = append(out, v.T("web.admin.reconciliation.done.rejected"))
	case "assigned":
		out = append(out, v.T("web.admin.reconciliation.done.assigned"))
	case "closed":
		out = append(out, v.T("web.admin.reconciliation.done.closed"))
	case "imported":
		out = append(out, strconvReplace(v.T("web.admin.reconciliation.done.imported"), "{imported}", strconv.Itoa(n("imported")),
			"{matched}", strconv.Itoa(n("matched")), "{unmatched}", strconv.Itoa(n("unmatched")), "{duplicates}", strconv.Itoa(n("duplicates"))))
	case "approved":
		if a := n("approved"); a > 0 {
			out = append(out, count(v.T(plural(a, "web.admin.reconciliation.done.approved_one", "web.admin.reconciliation.done.approved")), a))
		}
	}
	return out
}

// reconFailed is the batch's refusals, shown as an alert: how many and the first reason.
func reconFailed(v web.View, q url.Values) string {
	n, _ := strconv.Atoi(q.Get("failed"))
	if n == 0 {
		return ""
	}
	return count(v.T(plural(n, "web.admin.reconciliation.done.failed_one", "web.admin.reconciliation.done.failed")), n) + " " + codeText(v, q.Get("why"))
}

func (h *handlers) reconID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

// slipFile sends the caller to a short-lived link to the slip's photo (ADR-011).
func (h *handlers) slipFile(w http.ResponseWriter, r *http.Request) {
	id, ok := h.reconID(w, r)
	if !ok {
		return
	}
	u, err := h.d.Payments.SlipFileURL(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	http.Redirect(w, r, u, http.StatusSeeOther)
}

// findSlipOn finds a slip in the queue with that status (the service has no single-slip read).
func (h *handlers) findSlipOn(r *http.Request, id uuid.UUID, st payment.SlipStatus) (payment.BankSlip, error) {
	list, err := h.d.Payments.ListSlips(r.Context(), &st)
	if err != nil {
		return payment.BankSlip{}, err
	}
	for _, b := range list {
		if b.ID == id {
			return b, nil
		}
	}
	return payment.BankSlip{}, apperr.NotFound("bankslip.not_found")
}

func (h *handlers) failRecon(w http.ResponseWriter, r *http.Request, tab, back string, o *reconOverlay) {
	w.Header().Set("HX-Replace-Url", back)
	h.renderReconciliation(w, r, http.StatusUnprocessableEntity, tab, o)
}

// confirmSlip: a cashier found the payment on the statement.
func (h *handlers) confirmSlip(w http.ResponseWriter, r *http.Request) {
	id, ok := h.reconID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.admin.reconciliation.title")
	f := &slipForm{StatementRef: strings.TrimSpace(r.PostFormValue("statementRef")), Amount: strings.TrimSpace(r.PostFormValue("amount")), Errs: map[string]string{}}
	var amount int64
	if f.Amount != "" {
		n, ok := amountOf(f.Amount)
		if !ok || n == 0 {
			f.Errs["amount"] = v.T("web.admin.reconciliation.invalid.amount")
		}
		amount = int64(n)
	}
	if f.StatementRef == "" {
		f.Errs["statementRef"] = v.T("web.admin.reconciliation.invalid.statementRef")
	}
	if len(f.Errs) == 0 {
		_, err := h.d.Payments.ConfirmSlip(r.Context(), id, formVersion(r), f.StatementRef, money.XAF(amount))
		if err == nil {
			redirect(w, r, "/admin/reconciliation?tab=check&done=confirmed")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		payError(v, err, f.Errs, &f.Alert)
	}
	b, err := h.findSlipOn(r, id, payment.SlipPending)
	if err != nil {
		redirect(w, r, "/admin/reconciliation?tab=check")
		return
	}
	f.Slip = b
	h.failRecon(w, r, "check", "/admin/reconciliation?tab=check&confirm="+id.String(), &reconOverlay{confirm: f})
}

// rejectSlip sends a slip back to the student with a reason.
func (h *handlers) rejectSlip(w http.ResponseWriter, r *http.Request) {
	id, ok := h.reconID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.admin.reconciliation.title")
	tab := r.PostFormValue("tab")
	if tab != "approve" {
		tab = "check"
	}
	f := &slipForm{Re: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	if f.Re == "" {
		f.Errs["reason"] = v.T("web.admin.reconciliation.invalid.reason")
	} else {
		_, err := h.d.Payments.RejectSlip(r.Context(), id, formVersion(r), f.Re)
		if err == nil {
			redirect(w, r, "/admin/reconciliation?tab="+tab+"&done=rejected")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		payError(v, err, f.Errs, &f.Alert)
	}
	st := payment.SlipPending
	if tab == "approve" {
		st = payment.SlipConfirmed
	}
	b, err := h.findSlipOn(r, id, st)
	if err != nil {
		redirect(w, r, "/admin/reconciliation?tab="+tab)
		return
	}
	f.Slip = b
	h.failRecon(w, r, tab, "/admin/reconciliation?tab="+tab+"&reject="+id.String(), &reconOverlay{reject: f})
}

// approveSlips approves one slip (only=<id>:<version>), from its row; many go through the
// bulk bar (bulkReconciliation).
func (h *handlers) approveSlips(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	idText, verText, _ := strings.Cut(r.PostForm.Get("only"), ":")
	id, err := uuid.Parse(idText)
	if err != nil {
		http.Error(w, "bad slip", http.StatusBadRequest)
		return
	}
	version, _ := strconv.Atoi(verText)
	if _, err := h.d.Payments.ApproveSlip(r.Context(), id, version); err != nil {
		if denied(err) || errCode(err) == "" {
			h.problem(w, r, err)
			return
		}
		redirect(w, r, "/admin/reconciliation?tab=approve&done=approved&approved=0&failed=1&why="+url.QueryEscape(errCode(err)))
		return
	}
	redirect(w, r, "/admin/reconciliation?tab=approve&done=approved&approved=1")
}

// reconBulk is the tab's bulk bar, with the actions the caller may take on its rows: on Slips
// to check, reject (cashier); on Slips to approve, approve (the Bursar, when a row is theirs to
// approve) and reject (cashier); on Unmatched lines, close as not ours or as money to send
// back, with one reason (cashier). Nil when there is nothing to act on.
func reconBulk(v web.View, p reconPage) *c.BulkProps {
	reject := c.BulkAction{Label: v.T("web.admin.reconciliation.reject"), Value: "reject", Danger: true,
		Confirm: v.T("web.admin.reconciliation.bulk.reject_body"), Reason: v.T("web.table.reason"), Submit: v.T("web.admin.reconciliation.bulk.reject_submit")}
	var acts []c.BulkAction
	switch p.Tab {
	case "check":
		if p.R.Confirm && len(p.Slips) > 0 {
			acts = append(acts, reject)
		}
	case "approve":
		if anyApprovable(p) {
			acts = append(acts, c.BulkAction{Label: v.T("web.admin.reconciliation.approve"), Value: "approve",
				Confirm: v.T("web.admin.reconciliation.batch_hint"), Submit: v.T("web.admin.reconciliation.approve_ticked")})
		}
		if p.R.Confirm && len(p.Slips) > 0 {
			acts = append(acts, reject)
		}
	case "lines":
		if p.R.Confirm && len(p.Lines) > 0 {
			acts = append(acts,
				c.BulkAction{Label: v.T("web.admin.reconciliation.outcome.external"), Value: string(payment.LineExternal),
					Confirm: v.T("web.admin.reconciliation.bulk.external_body"), Reason: v.T("web.table.reason"), Submit: v.T("web.admin.reconciliation.bulk.external_submit")},
				c.BulkAction{Label: v.T("web.admin.reconciliation.outcome.refund"), Value: "refund",
					Confirm: v.T("web.admin.reconciliation.bulk.refund_body"), Reason: v.T("web.table.reason"), Submit: v.T("web.admin.reconciliation.bulk.refund_submit")})
		}
	}
	if len(acts) == 0 {
		return nil
	}
	return &c.BulkProps{Form: "recon-bulk", Action: "/admin/reconciliation/bulk", Hidden: p.T.Bulk(v),
		Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"), Actions: acts}
}

// tickSlip says whether a slip's row has a tick box: an action of the bar applies to it.
func (p reconPage) tickSlip(b payment.BankSlip) bool {
	return p.Bulk != nil && (p.R.Confirm || p.R.CanApprove(b))
}

// bulkReconciliation runs a bulk action on the ticked slips or lines, each with its own service
// call (the same rights, separation of duties, audit and version check as one at a time), and
// shows the tab again with what was done and what wasn't, by reference and matricule.
func (h *handlers) bulkReconciliation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.reconciliation.title")
	b := web.BulkOf(r, "/admin/reconciliation")
	var (
		run  web.BulkRun
		done string
	)
	switch b.Do {
	case "approve", "reject":
		slips := map[uuid.UUID]payment.BankSlip{}
		for _, st := range []payment.SlipStatus{payment.SlipPending, payment.SlipConfirmed} {
			list, err := h.d.Payments.ListSlips(ctx, &st)
			if err != nil {
				h.problem(w, r, err)
				return
			}
			for _, s := range list {
				slips[s.ID] = s
			}
		}
		var students []uuid.UUID
		for _, it := range b.Items {
			if s, ok := slips[it.ID]; ok {
				students = append(students, s.StudentID)
			}
		}
		holders, err := h.d.Payments.Holders(ctx, students)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		done = "web.admin.reconciliation.bulk.rejected"
		if b.Do == "approve" {
			done = "web.admin.reconciliation.bulk.approved"
		}
		for _, it := range b.Items {
			s, ok := slips[it.ID]
			if !ok {
				continue // not a slip waiting in a queue: ignored
			}
			switch {
			case b.Do == "approve":
				_, err = h.d.Payments.ApproveSlip(ctx, it.ID, it.Version)
			case b.Reason == "":
				err = errReasonRequired
			default:
				_, err = h.d.Payments.RejectSlip(ctx, it.ID, it.Version, b.Reason)
			}
			name := s.Reference
			if hd, ok := holders[s.StudentID]; ok && hd.Matricule != "" {
				name += " · " + hd.Matricule
			}
			run.Add(name, bulkWhy(v, err))
		}
	case string(payment.LineExternal), "refund":
		status := payment.LineExternal
		if b.Do == "refund" {
			status = payment.LineRefund
		}
		st := payment.LineUnmatched
		list, err := h.d.Payments.ListLines(ctx, &st)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		lines := map[uuid.UUID]payment.StatementLine{}
		for _, l := range list {
			lines[l.ID] = l
		}
		done = "web.admin.reconciliation.bulk.closed"
		for _, it := range b.Items {
			l, ok := lines[it.ID]
			if !ok {
				continue // not an unmatched line: ignored
			}
			if b.Reason == "" {
				err = errReasonRequired
			} else {
				_, err = h.d.Payments.CloseLine(ctx, it.ID, it.Version, status, b.Reason)
			}
			run.Add(l.Reference+" · "+l.BankCode, bulkWhy(v, err))
		}
	default:
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	report := run.Report(v, v.T(plural(run.OK, done+"_one", done)),
		v.T(plural(len(run.Failed), "web.admin.reconciliation.bulk.failed_one", "web.admin.reconciliation.bulk.failed")))
	h.reconciliation(w, web.Replay(w, r, b, report))
}

// importStatement reads pasted statement lines, "reference, amount, date" one per line.
func (h *handlers) importStatement(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.admin.reconciliation.title")
	f := &importForm{Bank: strings.TrimSpace(r.PostFormValue("bank")), Lines: r.PostFormValue("lines"), Errs: map[string]string{}}
	lines, bad := statementLines(f.Lines)
	switch {
	case f.Bank == "":
		f.Errs["bank"] = v.T("web.admin.reconciliation.invalid.bankCode")
	case bad > 0:
		f.Errs["lines"] = strings.ReplaceAll(v.T("web.admin.reconciliation.invalid.row"), "{row}", strconv.Itoa(bad))
	case len(lines) == 0:
		f.Errs["lines"] = v.T("web.admin.reconciliation.invalid.lines")
	}
	if len(f.Errs) == 0 {
		res, err := h.d.Payments.ImportStatement(r.Context(), f.Bank, lines)
		if err == nil {
			redirect(w, r, "/admin/reconciliation?tab=lines&done=imported&imported="+strconv.Itoa(res.Imported)+"&matched="+strconv.Itoa(res.Matched)+
				"&unmatched="+strconv.Itoa(res.Unmatched)+"&duplicates="+strconv.Itoa(res.Duplicates))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		var e *apperr.Error
		if errors.As(err, &e) && e.Params["row"] != nil {
			f.Errs["lines"] = strings.ReplaceAll(v.T("web.admin.reconciliation.invalid.row"), "{row}", toText(e.Params["row"]))
		} else {
			payError(v, err, f.Errs, &f.Alert)
		}
		if f.Errs["bankCode"] != "" {
			f.Errs["bank"] = f.Errs["bankCode"]
		}
	}
	h.failRecon(w, r, "lines", "/admin/reconciliation?tab=lines&import=1", &reconOverlay{imp: f})
}

func toText(x any) string {
	switch n := x.(type) {
	case int:
		return strconv.Itoa(n)
	case float64:
		return strconv.Itoa(int(n))
	}
	return ""
}

// statementLines reads "reference, amount, YYYY-MM-DD" rows (commas, semicolons or tabs; a
// header row is skipped). bad is the first row that can't be read, counting from 1.
func statementLines(text string) ([]payment.LineInput, int) {
	var out []payment.LineInput
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == '\t' || r == '|' })
		if len(parts) < 3 {
			parts = strings.Split(raw, ",")
		}
		if len(parts) != 3 {
			return nil, i + 1
		}
		ref, amt, day := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		n, ok := amountOf(amt)
		d, err := time.Parse(time.DateOnly, day)
		if !ok || err != nil {
			if len(out) == 0 && i == firstLine(text) { // a header row
				continue
			}
			return nil, i + 1
		}
		out = append(out, payment.LineInput{Reference: ref, Amount: n, PaidOn: d})
	}
	return out, 0
}

// firstLine is the index of the first non-empty line.
func firstLine(text string) int {
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			return i
		}
	}
	return 0
}

// assignLine gives an unmatched line to a student, found by matricule, for the Bursar to approve.
func (h *handlers) assignLine(w http.ResponseWriter, r *http.Request) {
	id, ok := h.reconID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.admin.reconciliation.title")
	f := &lineForm{Matricule: strings.TrimSpace(r.PostFormValue("matricule")), Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	if f.Matricule == "" {
		f.Errs["matricule"] = v.T("web.admin.reconciliation.invalid.matricule")
	}
	if f.Reason == "" {
		f.Errs["reason"] = v.T("web.admin.reconciliation.invalid.reason")
	}
	if len(f.Errs) == 0 {
		student, _, err := h.d.Payments.FindStudent(ctx, f.Matricule)
		if err == nil {
			_, err = h.d.Payments.AssignLine(ctx, id, formVersion(r), student, f.Reason)
		} else if isMissing(err) {
			f.Errs["matricule"] = v.T("web.admin.reconciliation.no_student")
		}
		if err == nil {
			redirect(w, r, "/admin/reconciliation?tab=lines&done=assigned")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if f.Errs["matricule"] == "" {
			payError(v, err, f.Errs, &f.Alert)
		}
	}
	h.failLine(w, r, id, "assign", &reconOverlay{assign: f}, f)
}

// closeLine marks a line as not ours, or as money to send back.
func (h *handlers) closeLine(w http.ResponseWriter, r *http.Request) {
	id, ok := h.reconID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.admin.reconciliation.title")
	f := &lineForm{Outcome: r.PostFormValue("outcome"), Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	if f.Outcome != string(payment.LineExternal) && f.Outcome != string(payment.LineRefund) {
		f.Errs["outcome"] = v.T("web.admin.reconciliation.invalid.outcome")
	}
	if f.Reason == "" {
		f.Errs["reason"] = v.T("web.admin.reconciliation.invalid.reason")
	}
	if len(f.Errs) == 0 {
		_, err := h.d.Payments.CloseLine(r.Context(), id, formVersion(r), payment.LineStatus(f.Outcome), f.Reason)
		if err == nil {
			redirect(w, r, "/admin/reconciliation?tab=lines&done=closed")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		payError(v, err, f.Errs, &f.Alert)
	}
	h.failLine(w, r, id, "close", &reconOverlay{close: f}, f)
}

// failLine re-renders the lines tab with the line's overlay open, or the tab alone if the
// line has left the queue.
func (h *handlers) failLine(w http.ResponseWriter, r *http.Request, id uuid.UUID, verb string, o *reconOverlay, f *lineForm) {
	st := payment.LineUnmatched
	list, err := h.d.Payments.ListLines(r.Context(), &st)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	i := slices.IndexFunc(list, func(l payment.StatementLine) bool { return l.ID == id })
	if i < 0 {
		redirect(w, r, "/admin/reconciliation?tab=lines")
		return
	}
	f.Line = list[i]
	h.failRecon(w, r, "lines", "/admin/reconciliation?tab=lines&"+verb+"="+id.String(), o)
}

// payError puts a payment error on its field when it names one, else in the alert.
func payError(v web.View, err error, errs map[string]string, alert *string) {
	var e *apperr.Error
	if errors.As(err, &e) {
		if field, _ := e.Params["field"].(string); field != "" {
			if s := v.T("web.admin.reconciliation.invalid." + field); s != "web.admin.reconciliation.invalid."+field {
				errs[field] = s
				return
			}
		}
	}
	*alert = message(v.Locale, err)
}

// slipHolder is the student's name and matricule, or the slip's student id if unknown.
func slipHolder(p reconPage, b payment.BankSlip) (string, string) {
	if hd, ok := p.Holders[b.StudentID]; ok {
		return hd.Name, hd.Matricule
	}
	return "—", ""
}
