package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Money → Invoices, a student's fees and waivers (M17 second slice, LLD § 10.1): the year's
// invoices by status with the totals, the students the enrolment found no structure for (issue
// them now), one student's invoice with its lines, instalments, payments, credit, waivers,
// awards and holds, and the waivers the bursary requested, for the Bursar to decide. The
// rules are fee.Service's; the pages only show what it would allow.

// moneyRights is what the bursary pages may show the caller.
type moneyRights struct{ Read, Issue, Request, Approve bool }

func (h *handlers) moneyRights(ctx context.Context) moneyRights {
	if h.d.Fees == nil {
		return moneyRights{}
	}
	return moneyRights{Read: h.d.Fees.CanReadInvoices(ctx), Issue: h.d.Fees.CanIssueInvoices(ctx),
		Request: h.d.Fees.CanRequestWaivers(ctx), Approve: h.d.Fees.CanApproveWaivers(ctx)}
}

// moneyDaily is the Money panel's Invoices (overdue, else all, this year), Waivers (pending
// for the Bursar) and Scholarships entries: "" for what the caller can't open.
func (h *handlers) moneyDaily(ctx context.Context) (invoices, invoiceCount, waivers, waiverCount, scholarships string) {
	if h.d.Fees == nil {
		return
	}
	if h.d.Fees.CanReadInvoices(ctx) {
		invoices, waivers = "/admin/fees/invoices", "/admin/fees/waivers"
		if l, err := h.d.Fees.ListInvoices(ctx, fee.InvoiceFilter{Limit: 1}); err == nil {
			n := l.Counts.Overdue
			if n == 0 {
				n = l.Counts.All
			}
			if n > 0 {
				invoiceCount = strconv.Itoa(n)
			}
		}
		if h.d.Fees.CanApproveWaivers(ctx) {
			if ws, err := h.d.Fees.PendingWaivers(ctx); err == nil && len(ws) > 0 {
				waiverCount = strconv.Itoa(len(ws))
			}
		}
	}
	if _, err := h.d.Fees.ListSchemes(ctx, nil); err == nil {
		scholarships = "/admin/fees/scholarships"
	}
	return
}

// moneyYearTabs are the year switcher: the newest years, the shown one always among them.
func moneyYearTabs(years []calendar.Year, shown uuid.UUID, href func(uuid.UUID) string) []c.Tab {
	sorted := slices.Clone(years)
	slices.SortFunc(sorted, func(a, b calendar.Year) int { return b.StartsOn.Compare(a.StartsOn) })
	var tabs []c.Tab
	for i, y := range sorted {
		if i >= 3 && y.ID != shown {
			continue
		}
		tabs = append(tabs, c.Tab{Label: y.Code, Href: href(y.ID), Active: y.ID == shown})
	}
	return tabs
}

func (h *handlers) moneyYear(r *http.Request) (uuid.UUID, []calendar.Year, bool) {
	ctx := r.Context()
	years, _ := h.d.Calendar.ListYears(ctx, nil)
	id, ok := pickYear(years, r.URL.Query().Get("year"), dash.Today(dash.Now(ctx, h.d.Clock)))
	return id, years, ok
}

func boolFilter(s string) *bool {
	switch s {
	case "yes":
		t := true
		return &t
	case "no":
		f := false
		return &f
	}
	return nil
}

func (h *handlers) studentName(p fee.StudentProfile) string {
	if p.Name != "" {
		return p.Name
	}
	return p.Matricule
}

// invoiceStatus is an invoice's state as a word and a tone.
func invoiceStatus(v web.View, s fee.InvoiceStatus) (string, c.Tone) {
	tone := map[fee.InvoiceStatus]c.Tone{fee.InvoiceIssued: c.Info, fee.InvoicePartiallyPaid: c.Warning,
		fee.InvoicePaid: c.Success, fee.InvoiceWaived: c.Neutral}[s]
	return v.T("web.fees.invoices.status." + string(s)), tone
}

func programmeLevel(v web.View, codes map[uuid.UUID]string, programme uuid.UUID, level int) string {
	code := codes[programme]
	if code == "" {
		code = "—"
	}
	return code + " · " + levelLabel(v, level)
}

// ---------- invoices ----------

type invoicesPage struct {
	R         moneyRights
	Year      feeYear
	Years     []c.Tab
	L         fee.InvoiceList
	Tab       string
	Tabs      []c.Tab
	T         web.Table
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Codes     map[uuid.UUID]string
}

var invoiceTabs = []string{"all", string(fee.InvoiceIssued), string(fee.InvoicePartiallyPaid), string(fee.InvoicePaid),
	string(fee.InvoiceWaived), "overdue", "credit"}

func (h *handlers) invoices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.fees.invoices.title")
	year, years, ok := h.moneyYear(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	p := invoicesPage{R: h.moneyRights(ctx), T: web.TableOf(r.URL), Codes: h.programmeCodes(ctx)}
	p.T.Path = "/admin/fees/invoices"
	p.T.Query.Set("year", year.String())
	p.Tab = p.T.Get("tab")
	if !slices.Contains(invoiceTabs, p.Tab) {
		p.Tab = "all"
	}
	f := fee.InvoiceFilter{YearID: &year, Q: p.T.Get("q"), Offset: p.T.Offset(), Limit: p.T.Size,
		Overdue: boolFilter(p.T.Get("overdue")), HasCredit: boolFilter(p.T.Get("credit"))}
	switch p.Tab {
	case "overdue":
		f.Overdue = boolFilter("yes")
	case "credit":
		f.HasCredit = boolFilter("yes")
	case "all":
	default:
		st := fee.InvoiceStatus(p.Tab)
		f.Status = &st
	}
	if id, err := uuid.Parse(p.T.Get("programme")); err == nil {
		f.ProgrammeID = &id
	}
	if n, err := strconv.Atoi(p.T.Get("level")); err == nil {
		f.Level = &n
	}
	l, err := h.d.Fees.ListInvoices(ctx, f)
	if err == nil && len(l.Items) == 0 && l.Total > 0 { // a page past the end: the last one
		p.T.Page = (l.Total + p.T.Size - 1) / p.T.Size
		f.Offset = p.T.Offset()
		l, err = h.d.Fees.ListInvoices(ctx, f)
	}
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.L, p.Year = l, feeYear{ID: l.Year.ID, Code: l.Year.Code}
	p.Years = moneyYearTabs(years, year, func(id uuid.UUID) string { return "/admin/fees/invoices?year=" + id.String() })
	n := func(k int) string { return web.Number(v, k) }
	for _, tab := range invoiceTabs {
		var k int
		switch tab {
		case "all":
			k = l.Counts.All
		case "overdue":
			k = l.Counts.Overdue
		case "credit":
			k = l.Counts.WithCredit
		default:
			k = l.Counts.ByStatus[fee.InvoiceStatus(tab)]
		}
		t := c.Tab{Label: v.T("web.fees.invoices.tab." + tab), Href: p.T.Href("tab", strings.TrimPrefix(tab, "all")), Count: n(k), Active: tab == p.Tab}
		if tab == "overdue" && k > 0 {
			t.Tone = c.Danger
		}
		p.Tabs = append(p.Tabs, t)
	}
	p.Search = c.SearchProps{Action: p.T.Path, Value: p.T.Get("q"), Placeholder: v.T("web.fees.invoices.search"), Hidden: p.T.Keep("q")}
	p.Pager = p.T.Pager(v, l.Total, len(l.Items))
	p.FilterBar = p.T.Filters(v, v.T(plural(l.Total, "web.fees.invoices.match_one", "web.fees.invoices.match")), l.Total, h.invoiceFilters(ctx, v, year, p.Codes)...)
	web.Render(w, r, http.StatusOK, v, invoicesView(v, h.moneyShell(r, v, "invoices"), p))
}

// invoiceFilters are the programmes and levels the year's invoices have (with counts), overdue
// and credit.
func (h *handlers) invoiceFilters(ctx context.Context, v web.View, year uuid.UUID, codes map[uuid.UUID]string) []web.Filter {
	progs, levels := web.Filter{Key: "programme", Label: v.T("web.fees.invoices.col.programme")}, web.Filter{Key: "level", Label: v.T("web.fees.invoices.level")}
	if all, err := h.d.Fees.ListInvoices(ctx, fee.InvoiceFilter{YearID: &year, Limit: 500}); err == nil {
		pc, lc := map[uuid.UUID]int{}, map[int]int{}
		for _, it := range all.Items {
			pc[it.ProgrammeID]++
			lc[it.Level]++
		}
		for id, k := range pc {
			label := codes[id]
			if label == "" {
				label = "—"
			}
			progs.Options = append(progs.Options, web.FilterValue{Value: id.String(), Label: label, Count: k})
		}
		slices.SortFunc(progs.Options, func(a, b web.FilterValue) int { return strings.Compare(a.Label, b.Label) })
		for lv, k := range lc {
			levels.Options = append(levels.Options, web.FilterValue{Value: strconv.Itoa(lv), Label: levelLabel(v, lv), Count: k})
		}
		slices.SortFunc(levels.Options, func(a, b web.FilterValue) int {
			x, _ := strconv.Atoi(a.Value)
			y, _ := strconv.Atoi(b.Value)
			return x - y
		})
	}
	yesNo := func(key, label string) web.Filter {
		return web.Filter{Key: key, Label: label, Options: []web.FilterValue{{Value: "yes", Label: v.T("web.fees.invoices.yes")}, {Value: "no", Label: v.T("web.fees.invoices.no")}}}
	}
	return []web.Filter{progs, levels, yesNo("overdue", v.T("web.fees.invoices.overdue")), yesNo("credit", v.T("web.fees.invoices.has_credit"))}
}

// ---------- students without an invoice ----------

type missingPage struct {
	R      moneyRights
	Year   feeYear
	Years  []c.Tab
	All    []fee.MissingInvoice
	Rows   []fee.MissingInvoice
	Ready  int
	Tab    string // all, ready, waiting
	Tabs   []c.Tab
	T      web.Table
	Search c.SearchProps
	Pager  c.PagerProps
	Bulk   *c.BulkProps
	Report *c.BulkReportProps
	Flash  string
	Alert  string
	Codes  map[uuid.UUID]string
}

func (h *handlers) missingInvoices(w http.ResponseWriter, r *http.Request) {
	h.renderMissing(w, r, http.StatusOK, "")
}

func (h *handlers) renderMissing(w http.ResponseWriter, r *http.Request, status int, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.fees.invoices.missing.title")
	year, years, ok := h.moneyYear(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	all, err := h.d.Fees.ListMissingInvoices(ctx, &year)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p := missingPage{R: h.moneyRights(ctx), All: all, T: web.TableOf(r.URL), Codes: h.programmeCodes(ctx), Alert: alert, Report: web.BulkReportOf(r)}
	p.T.Path = "/admin/fees/invoices/missing"
	p.T.Query.Set("year", year.String())
	p.Year = feeYear{ID: year}
	for _, y := range years {
		if y.ID == year {
			p.Year.Code = y.Code
		}
	}
	p.Years = moneyYearTabs(years, year, func(id uuid.UUID) string { return "/admin/fees/invoices/missing?year=" + id.String() })
	p.Tab = p.T.Get("tab")
	if p.Tab != "ready" && p.Tab != "waiting" {
		p.Tab = "all"
	}
	q := strings.ToLower(p.T.Get("q"))
	var rows []fee.MissingInvoice
	for _, m := range all {
		if m.StructureReady {
			p.Ready++
		}
		switch {
		case p.Tab == "ready" && !m.StructureReady, p.Tab == "waiting" && m.StructureReady,
			q != "" && !strings.HasPrefix(strings.ToLower(m.Student.Matricule), q) && !strings.Contains(strings.ToLower(m.Student.Name), q):
			continue
		}
		rows = append(rows, m)
	}
	for _, tab := range []struct {
		key string
		n   int
	}{{"all", len(all)}, {"ready", p.Ready}, {"waiting", len(all) - p.Ready}} {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.fees.invoices.missing.tab." + tab.key), Href: p.T.Href("tab", strings.TrimPrefix(tab.key, "all")),
			Count: web.Number(v, tab.n), Active: tab.key == p.Tab})
	}
	p.Rows = web.Slice(&p.T, rows)
	p.Pager = p.T.Pager(v, len(rows), len(p.Rows))
	p.Search = c.SearchProps{Action: p.T.Path, Value: p.T.Get("q"), Placeholder: v.T("web.fees.invoices.search"), Hidden: p.T.Keep("q")}
	switch r.URL.Query().Get("done") {
	case "issued":
		p.Flash = v.T("web.fees.invoices.missing.issued")
	}
	if p.R.Issue && slices.ContainsFunc(p.Rows, func(m fee.MissingInvoice) bool { return m.StructureReady }) {
		p.Bulk = &c.BulkProps{Form: "missing-bulk", Action: "/admin/fees/invoices/missing/bulk", Hidden: p.T.Bulk(v),
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"),
			Actions: []c.BulkAction{{Label: v.T("web.fees.invoices.missing.issue"), Value: "issue"}}}
	}
	web.Render(w, r, status, v, missingView(v, h.moneyShell(r, v, "invoices"), p))
}

// issueMissing issues one student's invoice now; back to the list (or the student's page).
func (h *handlers) issueMissing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	student, serr := uuid.Parse(r.PostFormValue("student"))
	year, yerr := uuid.Parse(r.PostFormValue("year"))
	if serr != nil || yerr != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if _, err := h.d.Fees.IssueInvoiceNow(ctx, student, &year); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.fees.invoices.missing.title")
		h.replayMissing(w, r, year, message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/fees/invoices/missing?year="+year.String()+"&done=issued")
}

func (h *handlers) replayMissing(w http.ResponseWriter, r *http.Request, year uuid.UUID, alert string) {
	to := "/admin/fees/invoices/missing?year=" + year.String()
	w.Header().Set("HX-Replace-Url", to)
	out := r.Clone(r.Context())
	out.Method, out.URL, out.Form, out.PostForm = http.MethodGet, &url.URL{Path: "/admin/fees/invoices/missing", RawQuery: "year=" + year.String()}, nil, nil
	h.renderMissing(w, out, http.StatusUnprocessableEntity, alert)
}

// issueAllMissing issues every invoice whose structure is now published, and reports who is
// still without one.
func (h *handlers) issueAllMissing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.fees.invoices.missing.title")
	year, err := uuid.Parse(r.PostFormValue("year"))
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	names := map[uuid.UUID]string{}
	if all, err := h.d.Fees.ListMissingInvoices(ctx, &year); err == nil {
		for _, m := range all {
			names[m.Gap.StudentID] = m.Student.Matricule + " · " + h.studentName(m.Student)
		}
	}
	rep, err := h.d.Fees.IssueMissingInvoices(ctx, &year)
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.replayMissing(w, r, year, message(v.Locale, err))
		return
	}
	var run web.BulkRun
	run.OK = len(rep.Issued)
	for _, id := range rep.Still {
		run.Add(names[id], v.T("web.fees.invoices.missing.still"))
	}
	h.missingReport(w, r, year, run)
}

func (h *handlers) missingReport(w http.ResponseWriter, r *http.Request, year uuid.UUID, run web.BulkRun) {
	v := web.NewView(r, "web.fees.invoices.missing.title")
	report := run.Report(v, v.T(plural(run.OK, "web.fees.invoices.missing.bulk.done_one", "web.fees.invoices.missing.bulk.done")),
		v.T(plural(len(run.Failed), "web.fees.invoices.missing.bulk.failed_one", "web.fees.invoices.missing.bulk.failed")))
	b := web.Bulk{Back: "/admin/fees/invoices/missing?year=" + year.String()}
	if back := web.BulkOf(r, "/admin/fees/invoices/missing").Back; strings.Contains(back, "year=") {
		b.Back = back
	}
	h.missingInvoices(w, web.Replay(w, r, b, report))
}

// bulkMissing issues the ticked students' invoices, one service call each.
func (h *handlers) bulkMissing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.fees.invoices.missing.title")
	b := web.BulkOf(r, "/admin/fees/invoices/missing")
	u, _ := url.Parse(b.Back)
	year, err := uuid.Parse(u.Query().Get("year"))
	if b.Do != "issue" || err != nil {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	names := map[uuid.UUID]string{}
	if all, err := h.d.Fees.ListMissingInvoices(ctx, &year); err == nil {
		for _, m := range all {
			names[m.Gap.StudentID] = m.Student.Matricule + " · " + h.studentName(m.Student)
		}
	}
	var run web.BulkRun
	for _, it := range b.Items {
		name, ok := names[it.ID]
		if !ok {
			continue // issued meanwhile, or not on the list
		}
		_, err := h.d.Fees.IssueInvoiceNow(ctx, it.ID, &year)
		run.Add(name, bulkWhy(v, err))
	}
	h.missingReport(w, r, year, run)
}

// ---------- a student's fees ----------

type studentFeesPage struct {
	R         moneyRights
	F         fee.StudentFeesView
	Programme string
	Years     []c.Tab
	Waiver    *waiverForm
	Flash     string
	Alert     string
	Here      string
}

// waiverForm is the Request a waiver drawer as typed.
type waiverForm struct {
	Lines   map[string]bool
	Mode    string // amount, percent
	Value   string
	Sponsor string
	Reason  string
	Errs    map[string]string
	Alert   string
}

// waiverLine is a line the waiver may cover: a fee item, or every penalty.
type waiverLine struct {
	Code   string
	Label  string
	Amount money.XAF
}

func waiverLines(v web.View, d *fee.InvoiceDetail) []waiverLine {
	if d == nil {
		return nil
	}
	var out []waiverLine
	var penalties money.XAF
	for _, l := range d.Lines {
		switch l.Kind {
		case fee.LineCharge:
			out = append(out, waiverLine{Code: l.Item, Label: l.Label, Amount: l.Amount})
		case fee.LinePenalty:
			penalties += l.Amount
		}
	}
	if penalties > 0 {
		out = append(out, waiverLine{Code: "penalty", Label: v.T("web.fees.student.penalties"), Amount: penalties})
	}
	return out
}

func (h *handlers) studentFees(w http.ResponseWriter, r *http.Request) {
	var f *waiverForm
	if r.URL.Query().Get("waiver") == "1" {
		f = &waiverForm{Lines: map[string]bool{}, Mode: "amount", Errs: map[string]string{}}
	}
	h.renderStudentFees(w, r, http.StatusOK, f, "")
}

func (h *handlers) renderStudentFees(w http.ResponseWriter, r *http.Request, status int, form *waiverForm, alert string) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.fees.student.title")
	year, years, ok := h.moneyYear(r)
	var yp *uuid.UUID
	if ok {
		yp = &year
	}
	sf, err := h.d.Fees.GetStudentFees(ctx, id, yp)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p := studentFeesPage{R: h.moneyRights(ctx), F: sf, Alert: alert,
		Here: "/admin/fees/students/" + id.String() + "?year=" + sf.AcademicYear.ID.String()}
	p.Programme = h.programmeCodes(ctx)[sf.Student.ProgrammeID]
	p.Years = moneyYearTabs(years, sf.AcademicYear.ID, func(y uuid.UUID) string { return "/admin/fees/students/" + id.String() + "?year=" + y.String() })
	switch r.URL.Query().Get("done") {
	case "waiver":
		p.Flash = v.T("web.fees.student.waiver_requested")
	case "issued":
		p.Flash = v.T("web.fees.student.issued")
	}
	if form != nil && p.R.Request && sf.Invoice != nil {
		p.Waiver = form
	}
	web.Render(w, r, status, v, studentFeesView(v, h.moneyShell(r, v, "invoices"), p))
}

// requestWaiver records a waiver request on the student's invoice.
func (h *handlers) requestWaiver(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.fees.student.title")
	f := &waiverForm{Lines: map[string]bool{}, Mode: r.PostForm.Get("mode"), Value: strings.TrimSpace(r.PostForm.Get("value")),
		Sponsor: strings.TrimSpace(r.PostForm.Get("sponsor")), Reason: strings.TrimSpace(r.PostForm.Get("reason")), Errs: map[string]string{}}
	if f.Mode != "percent" {
		f.Mode = "amount"
	}
	in := fee.WaiverInput{Sponsor: f.Sponsor, Reason: f.Reason}
	for _, l := range r.PostForm["line"] {
		f.Lines[l] = true
		in.Lines = append(in.Lines, l)
	}
	invoice, ierr := uuid.Parse(r.PostForm.Get("invoice"))
	year := r.PostForm.Get("year")
	if ierr != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	in.InvoiceID = invoice
	if f.Mode == "percent" {
		bp, ok := basisPoints(f.Value)
		if !ok || bp <= 0 || bp > 10000 {
			f.Errs["value"] = v.T("web.fees.student.invalid.percent")
		}
		in.PercentBP = bp
	} else {
		n, ok := amountOf(f.Value)
		if !ok || n == 0 {
			f.Errs["value"] = v.T("web.fees.student.invalid.amount")
		}
		in.Amount = n
	}
	if len(in.Lines) == 0 {
		f.Errs["lines"] = v.T("web.fees.student.invalid.lines")
	}
	if f.Sponsor == "" {
		f.Errs["sponsor"] = v.T("web.fees.student.invalid.sponsor")
	}
	if f.Reason == "" {
		f.Errs["reason"] = v.T("web.fees.student.invalid.reason")
	}
	back := "/admin/fees/students/" + id.String() + "?year=" + year
	if len(f.Errs) == 0 {
		_, err := h.d.Fees.RequestWaiver(ctx, in)
		if err == nil {
			redirect(w, r, back+"&done=waiver")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Alert = waiverMessage(v, err)
		if field := errField(err); field != "" {
			if field == "percent" || field == "amount" {
				field = "value"
			}
			f.Errs[field], f.Alert = f.Alert, ""
		}
	}
	w.Header().Set("HX-Replace-Url", back+"&waiver=1")
	out := r.Clone(ctx)
	out.URL = &url.URL{Path: r.URL.Path, RawQuery: "year=" + url.QueryEscape(year)}
	h.renderStudentFees(w, out, http.StatusUnprocessableEntity, f, "")
}

// issueStudentInvoice issues a missing invoice from the student's page.
func (h *handlers) issueStudentInvoice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	year, yerr := uuid.Parse(r.PostFormValue("year"))
	if err != nil || yerr != nil {
		web.NotFound(w, r)
		return
	}
	back := "/admin/fees/students/" + id.String() + "?year=" + year.String()
	if _, err := h.d.Fees.IssueInvoiceNow(ctx, id, &year); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.fees.student.title")
		w.Header().Set("HX-Replace-Url", back)
		out := r.Clone(ctx)
		out.URL = &url.URL{Path: r.URL.Path, RawQuery: "year=" + year.String()}
		h.renderStudentFees(w, out, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, back+"&done=issued")
}

// waiverMessage is a waiver refusal in words; over the limit, it says how much is left.
func waiverMessage(v web.View, err error) string {
	if errCode(err) == "waiver.exceeds_balance" {
		if lim, ok := errParam(err, "limit"); ok {
			return strconvReplace(v.T("web.fees.waivers.exceeds"), "{limit}", xaf(v, money.XAF(lim)))
		}
	}
	if f := errField(err); f != "" {
		if s := v.T("web.fees.student.invalid." + f); s != "web.fees.student.invalid."+f {
			return s
		}
	}
	return message(v.Locale, err)
}

// ---------- waivers ----------

type waiversPage struct {
	R       moneyRights
	Tab     string // requested, approved, rejected
	Tabs    []c.Tab
	Rows    []fee.WaiverItem
	Names   map[uuid.UUID]string // requesters
	Me      uuid.UUID
	T       web.Table
	Search  c.SearchProps
	Pager   c.PagerProps
	Bulk    *c.BulkProps
	Report  *c.BulkReportProps
	Flash   string
	Failed  string
	Reject  *fee.WaiverItem
	RejErr  string
	RejText string
}

func (h *handlers) waivers(w http.ResponseWriter, r *http.Request) {
	h.renderWaivers(w, r, http.StatusOK, "", "", "")
}

func (h *handlers) renderWaivers(w http.ResponseWriter, r *http.Request, status int, failed, rejErr, rejText string) {
	ctx := r.Context()
	v := web.NewView(r, "web.fees.waivers.title")
	all, err := h.d.Fees.ListWaivers(ctx, fee.WaiverFilter{})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	a, _ := actor.From(ctx)
	p := waiversPage{R: h.moneyRights(ctx), T: web.TableOf(r.URL), Names: map[uuid.UUID]string{}, Me: a.UserID,
		Report: web.BulkReportOf(r), Failed: failed, RejErr: rejErr, RejText: rejText}
	p.T.Path = "/admin/fees/waivers"
	p.T.Query.Del("reject")
	p.Tab = p.T.Get("tab")
	if p.Tab != string(fee.WaiverApproved) && p.Tab != string(fee.WaiverRejected) {
		p.Tab = string(fee.WaiverRequested)
	}
	counts := map[fee.WaiverStatus]int{}
	q := strings.ToLower(p.T.Get("q"))
	var rows []fee.WaiverItem
	for _, it := range all {
		counts[it.Status]++
		if string(it.Status) != p.Tab {
			continue
		}
		if q != "" && !strings.HasPrefix(strings.ToLower(it.Student.Matricule), q) && !strings.Contains(strings.ToLower(it.Student.Name), q) &&
			!strings.Contains(strings.ToLower(it.Sponsor), q) {
			continue
		}
		rows = append(rows, it)
	}
	for _, st := range []fee.WaiverStatus{fee.WaiverRequested, fee.WaiverApproved, fee.WaiverRejected} {
		key := string(st)
		if st == fee.WaiverRequested {
			key = ""
		}
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.fees.waivers.tab." + string(st)), Href: p.T.Href("tab", key),
			Count: web.Number(v, counts[st]), Active: string(st) == p.Tab})
	}
	p.Rows = web.Slice(&p.T, rows)
	p.Pager = p.T.Pager(v, len(rows), len(p.Rows))
	p.Search = c.SearchProps{Action: p.T.Path, Value: p.T.Get("q"), Placeholder: v.T("web.fees.waivers.search"), Hidden: p.T.Keep("q")}
	for _, it := range p.Rows {
		if _, ok := p.Names[it.RequestedBy]; ok || it.RequestedBy == p.Me {
			continue
		}
		p.Names[it.RequestedBy] = ""
		if h.d.Roles != nil {
			if pr, err := h.d.Roles.Person(ctx, it.RequestedBy); err == nil {
				p.Names[it.RequestedBy] = strings.TrimSpace(pr.GivenNames + " " + pr.FamilyName)
			}
		}
	}
	switch r.URL.Query().Get("done") {
	case "approved":
		p.Flash = v.T("web.fees.waivers.approved")
	case "rejected":
		p.Flash = v.T("web.fees.waivers.rejected")
	}
	if id, err := uuid.Parse(r.URL.Query().Get("reject")); err == nil {
		for i := range all {
			if all[i].ID == id && all[i].CanDecide {
				p.Reject = &all[i]
			}
		}
	}
	if p.Tab == string(fee.WaiverRequested) && slices.ContainsFunc(p.Rows, func(it fee.WaiverItem) bool { return it.CanDecide }) {
		p.Bulk = &c.BulkProps{Form: "waivers-bulk", Action: "/admin/fees/waivers/bulk", Hidden: p.T.Bulk(v),
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"),
			Actions: []c.BulkAction{
				{Label: v.T("web.fees.waivers.approve"), Value: "approve", Confirm: v.T("web.fees.waivers.bulk.approve_body"), Submit: v.T("web.fees.waivers.approve")},
				{Label: v.T("web.fees.waivers.reject"), Value: "reject", Danger: true, Confirm: v.T("web.fees.waivers.bulk.reject_body"),
					Reason: v.T("web.fees.waivers.reason"), Submit: v.T("web.fees.waivers.reject")},
			}}
	}
	web.Render(w, r, status, v, waiversView(v, h.moneyShell(r, v, "waivers"), p))
}

// waiversBack is where a decision returns: the posted table view, else the requested tab.
func waiversBack(r *http.Request) string {
	if back := r.PostFormValue("back"); strings.HasPrefix(back, "/admin/fees/waivers") && !strings.HasPrefix(back, "//") {
		return back
	}
	return "/admin/fees/waivers"
}

func withDone(back, done string) string {
	u, err := url.Parse(back)
	if err != nil {
		return "/admin/fees/waivers?done=" + done
	}
	q := u.Query()
	q.Del("reject")
	q.Set("done", done)
	u.RawQuery = q.Encode()
	return u.RequestURI()
}

func (h *handlers) replayWaivers(w http.ResponseWriter, r *http.Request, back, failed, rejErr, rejText string) {
	u, err := url.Parse(back)
	if err != nil {
		u = &url.URL{Path: "/admin/fees/waivers"}
	}
	w.Header().Set("HX-Replace-Url", u.RequestURI())
	out := r.Clone(r.Context())
	out.Method, out.URL, out.Form, out.PostForm = http.MethodGet, u, nil, nil
	h.renderWaivers(w, out, http.StatusUnprocessableEntity, failed, rejErr, rejText)
}

func (h *handlers) approveWaiver(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	back := waiversBack(r)
	if _, err := h.d.Fees.ApproveWaiver(r.Context(), id, formVersion(r)); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.fees.waivers.title")
		h.replayWaivers(w, r, back, waiverMessage(v, err), "", "")
		return
	}
	redirect(w, r, withDone(back, "approved"))
}

func (h *handlers) rejectWaiver(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return
	}
	back := waiversBack(r)
	v := web.NewView(r, "web.fees.waivers.title")
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	reopen := func(why string) {
		u, _ := url.Parse(back)
		q := u.Query()
		q.Set("reject", id.String())
		u.RawQuery = q.Encode()
		h.replayWaivers(w, r, u.RequestURI(), "", why, reason)
	}
	if reason == "" {
		reopen(v.T("web.fees.waivers.reason_required"))
		return
	}
	if _, err := h.d.Fees.RejectWaiver(r.Context(), id, formVersion(r), reason); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		reopen(waiverMessage(v, err))
		return
	}
	redirect(w, r, withDone(back, "rejected"))
}

// bulkWaivers approves or rejects the ticked waivers, one service call each.
func (h *handlers) bulkWaivers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.fees.waivers.title")
	b := web.BulkOf(r, "/admin/fees/waivers")
	if b.Do != "approve" && b.Do != "reject" {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	all, err := h.d.Fees.ListWaivers(ctx, fee.WaiverFilter{})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	byID := map[uuid.UUID]fee.WaiverItem{}
	for _, it := range all {
		byID[it.ID] = it
	}
	var run web.BulkRun
	for _, it := range b.Items {
		wv, ok := byID[it.ID]
		if !ok {
			continue
		}
		var err error
		switch {
		case b.Do == "approve":
			_, err = h.d.Fees.ApproveWaiver(ctx, it.ID, it.Version)
		case b.Reason == "":
			err = errReasonRequired
		default:
			_, err = h.d.Fees.RejectWaiver(ctx, it.ID, it.Version, b.Reason)
		}
		why := bulkWhy(v, err)
		if err != nil && errReasonRequired != err && errCode(err) != "" {
			why = waiverMessage(v, err)
		}
		run.Add(wv.Student.Matricule+" · "+xaf(v, wv.Amount), why)
	}
	done := "web.fees.waivers.bulk.approved"
	if b.Do == "reject" {
		done = "web.fees.waivers.bulk.rejected"
	}
	report := run.Report(v, v.T(plural(run.OK, done+"_one", done)),
		v.T(plural(len(run.Failed), "web.fees.waivers.bulk.failed_one", "web.fees.waivers.bulk.failed")))
	h.waivers(w, web.Replay(w, r, b, report))
}

// waiverLinesText names what a waiver covers: "Tuition, Late penalties".
func waiverLinesText(v web.View, lines []string) string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l == "penalty" {
			out = append(out, v.T("web.fees.student.penalties"))
			continue
		}
		out = append(out, itemLabel(v, l))
	}
	return strings.Join(out, ", ")
}

// waiverStatus is a waiver's state as a word and a tone.
func waiverStatus(v web.View, s fee.WaiverStatus) (string, c.Tone) {
	tone := map[fee.WaiverStatus]c.Tone{fee.WaiverRequested: c.Warning, fee.WaiverApproved: c.Success, fee.WaiverRejected: c.Danger}[s]
	return v.T("web.fees.waivers.status." + string(s)), tone
}

// errField is the field a validation error names, "" if none.
func errField(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		f, _ := e.Params["field"].(string)
		return f
	}
	return ""
}

// errParam is an error's whole-number parameter.
func errParam(err error, key string) (int64, bool) {
	var e *apperr.Error
	if !errors.As(err, &e) {
		return 0, false
	}
	switch n := e.Params[key].(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}
