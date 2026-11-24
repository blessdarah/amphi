package admin

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Money → Fee structures (A-09, Paper P2-09): a year's matrix of programme × level × category
// with what is published or drafted, every version of the year, and one structure's page: its
// items and instalments (editable while a draft), the sample invoice and what publishing still
// needs. The Bursar starts, copies, saves, publishes, versions and deletes; the VC and Deans
// (their faculty) read. The rules are fee.Service's; the page only shows what it would allow.
//
// Overlays open from the URL (?new=1, ?copy=1, ?delete=1), so they work without JavaScript.

// ---------- the list ----------

type feeYear struct {
	ID   uuid.UUID
	Code string
}

type feesPage struct {
	Manage   bool
	Year     feeYear
	Years    []c.Tab
	Others   []c.Option // years to copy from
	CopyFrom string     // the year before, by default
	View     string     // matrix, versions
	Cov      fee.Coverage
	Rows     []coverageRow
	Versions []fee.StructureView
	Counts   map[string]int // published, drafts
	Flash    string         // after a copy

	// All versions as a records table: ?q=, ?status= (phase), ?programme=, ?level=, ?category=,
	// ?page=, ?rows=. The coverage matrix is fixed (no pager).
	T         web.Table
	ViewTabs  []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Bulk      *c.BulkProps       // All versions, for who manages: publish or delete many drafts at once
	Report    *c.BulkReportProps // what a bulk action just did

	New  *newStructureForm
	Copy *copyForm
}

// coverageRow is one programme and level of the matrix, a cell per category.
type coverageRow struct {
	Programme string
	Level     int
	Cells     []fee.CoverageCell
}

type newStructureForm struct {
	Programme, Level, Category string
	Programmes, Levels         []c.Option
	Errs                       map[string]string
	Alert                      string
}

type copyForm struct {
	From  string
	Alert string
}

func (h *handlers) feesList(w http.ResponseWriter, r *http.Request) {
	h.renderFees(w, r, http.StatusOK, r.URL.Query().Get("year"), nil, nil)
}

// renderFees draws the list for a year (its id as given, else the current one). A form posted
// back with errors replaces the overlay the URL would open.
func (h *handlers) renderFees(w http.ResponseWriter, r *http.Request, status int, yearID string, nf *newStructureForm, cf *copyForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.fees.title")
	q := r.URL.Query()
	years, _ := h.d.Calendar.ListYears(ctx, nil)
	p := feesPage{Manage: h.d.Fees.CanManageStructures(ctx), View: q.Get("view"), Counts: map[string]int{}}
	if p.View != "versions" {
		p.View = "matrix"
	}
	year, ok := pickYear(years, yearID, dash.Today(dash.Now(ctx, h.d.Clock)))
	if !ok {
		web.Render(w, r, status, v, feesEmptyView(v, h.moneyShell(r, v, "structures")))
		return
	}
	cov, err := h.d.Fees.StructureCoverage(ctx, year)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.Cov, p.Year = cov, feeYear{ID: year, Code: cov.Year.Code}
	p.Rows = coverageRows(cov)
	for _, cell := range cov.Cells {
		if cell.Published != nil {
			p.Counts["published"]++
		}
		if cell.Draft != nil {
			p.Counts["drafts"]++
		}
	}
	p.T = feesTable(r, p.Year, p.View)
	if p.View == "versions" {
		all, err := h.d.Fees.ListStructures(ctx, fee.StructureFilter{YearID: &year})
		if err != nil {
			h.problem(w, r, err)
			return
		}
		pageVersions(v, &p, all)
		p.Bulk = versionsBulk(v, p)
	}
	p.Report = web.BulkReportOf(r)
	p.ViewTabs = []c.Tab{
		{Label: v.T("web.admin.fees.view.matrix"), Href: p.T.Href(append([]string{"view", ""}, clearVersionFilters...)...), Active: p.View == "matrix"},
		{Label: v.T("web.admin.fees.view.versions"), Href: p.T.Href("view", "versions"), Active: p.View == "versions"},
	}
	p.Years, p.Others, p.CopyFrom = yearTabs(years, p.Year, p.View)
	if n := q.Get("copied"); n != "" {
		p.Flash = strconvReplace(v.T("web.admin.fees.copied"), "{n}", digitsOnly(n), "{skipped}", digitsOnly(q.Get("skipped")))
	}
	if p.Manage {
		switch {
		case nf != nil:
			p.New = nf
		case q.Get("new") == "1":
			p.New = &newStructureForm{Category: q.Get("category"), Programme: q.Get("programme"), Level: q.Get("level"), Errs: map[string]string{}}
		}
		if p.New != nil {
			p.New.Programmes, p.New.Levels = structureOptions(v, cov)
		}
		switch {
		case cf != nil:
			p.Copy = cf
		case q.Get("copy") == "1":
			p.Copy = &copyForm{From: p.CopyFrom}
		}
	}
	web.Render(w, r, status, v, feesPageView(v, h.moneyShell(r, v, "structures"), p))
}

// clearVersionFilters are Href pairs that drop the versions table's search and filters.
var clearVersionFilters = []string{"q", "", "status", "", "programme", "", "level", "", "category", ""}

// feesTable is the list's place in its table, for the shown year and view, without the
// overlays and notices.
func feesTable(r *http.Request, year feeYear, view string) web.Table {
	t := web.TableOf(r.URL)
	t.Path = "/admin/fees/structures"
	for _, k := range []string{"new", "copy", "copied", "skipped"} {
		t.Query.Del(k)
	}
	if r.Method != http.MethodGet { // a form posted back: its fields aren't filters
		t.Query, t.Page = url.Values{}, 1
	}
	t.Query.Set("year", year.ID.String())
	t.Query.Del("view")
	if view == "versions" {
		t.Query.Set("view", view)
	}
	return t
}

// pageVersions filters the year's versions (search on programme and category; status,
// programme, level, category), keeps one page of them and builds the table's props. A year
// has a few hundred structures at most, so they are paged in memory.
func pageVersions(v web.View, p *feesPage, all []fee.StructureView) {
	t := &p.T
	search := strings.ToLower(t.Get("q"))
	type facet struct {
		key, label string
		of         func(fee.StructureView) (string, string) // value, label
	}
	facets := []facet{
		{"status", v.T("web.admin.fees.col.status"), func(s fee.StructureView) (string, string) {
			l, _ := phaseStatus(v, s.Phase)
			return string(s.Phase), l
		}},
		{"programme", v.T("web.admin.fees.col.programme"), func(s fee.StructureView) (string, string) { return s.ProgrammeID.String(), s.ProgrammeCode }},
		{"level", v.T("web.admin.fees.col.level"), func(s fee.StructureView) (string, string) {
			return strconv.Itoa(s.Level), levelLabel(v, s.Level)
		}},
		{"category", v.T("web.admin.fees.category"), func(s fee.StructureView) (string, string) { return s.Category, s.Category }},
	}
	var rows []fee.StructureView
	filters := make([]web.Filter, len(facets))
	counts := make([]map[string]int, len(facets))
	for i, f := range facets {
		filters[i], counts[i] = web.Filter{Key: f.key, Label: f.label}, map[string]int{}
	}
	for _, s := range all {
		if search != "" && !strings.Contains(strings.ToLower(s.ProgrammeCode+" "+s.Category), search) {
			continue
		}
		keep := true
		for i, f := range facets {
			val, label := f.of(s)
			if counts[i][val] == 0 {
				filters[i].Options = append(filters[i].Options, web.FilterValue{Value: val, Label: label})
			}
			counts[i][val]++
			if cur := t.Get(f.key); cur != "" && cur != val {
				keep = false
			}
		}
		if keep {
			rows = append(rows, s)
		}
	}
	// every phase is on offer, so a status with no structure still shows as a chip
	phases := []fee.Phase{fee.PhaseDraft, fee.PhaseApproved, fee.PhaseActive, fee.PhaseClosed, fee.PhaseSuperseded}
	filters[0].Options = nil
	for _, ph := range phases {
		l, _ := phaseStatus(v, ph)
		filters[0].Options = append(filters[0].Options, web.FilterValue{Value: string(ph), Label: l})
	}
	for i := range filters {
		for j, o := range filters[i].Options {
			filters[i].Options[j].Count = counts[i][o.Value]
		}
		switch facets[i].key {
		case "programme", "category":
			slices.SortStableFunc(filters[i].Options, func(a, b web.FilterValue) int { return strings.Compare(a.Label, b.Label) })
		case "level":
			slices.SortStableFunc(filters[i].Options, func(a, b web.FilterValue) int {
				x, _ := strconv.Atoi(a.Value)
				y, _ := strconv.Atoi(b.Value)
				return x - y
			})
		}
	}
	p.Versions = web.Slice(t, rows)
	p.Pager = t.Pager(v, len(rows), len(p.Versions))
	p.FilterBar = t.Filters(v, v.T(plural(len(rows), "web.admin.fees.match_one", "web.admin.fees.match")), len(rows), filters...)
	p.Search = c.SearchProps{Action: t.Path, Value: t.Get("q"), Placeholder: v.T("web.admin.fees.search"), Hidden: t.Keep("q")}
}

// pickYear is the year asked for, else the one today falls in, else the next to start, else
// the latest.
func pickYear(years []calendar.Year, asked string, today time.Time) (uuid.UUID, bool) {
	if id, err := uuid.Parse(asked); err == nil {
		return id, true
	}
	var next *calendar.Year
	for i := range years {
		y := &years[i]
		if !today.Before(y.StartsOn) && !today.After(y.EndsOn) {
			return y.ID, true
		}
		if y.StartsOn.After(today) && (next == nil || y.StartsOn.Before(next.StartsOn)) {
			next = y
		}
	}
	switch {
	case next != nil:
		return next.ID, true
	case len(years) > 0:
		return years[0].ID, true
	}
	return uuid.Nil, false
}

// yearTabs are the year switcher (the shown year first among its neighbours), the other years
// to copy from, and the year just before the shown one.
func yearTabs(years []calendar.Year, shown feeYear, view string) ([]c.Tab, []c.Option, string) {
	sorted := slices.Clone(years)
	slices.SortFunc(sorted, func(a, b calendar.Year) int { return b.StartsOn.Compare(a.StartsOn) }) // newest first
	var tabs []c.Tab
	var others []c.Option
	prev, found, at := "", false, -1
	for i, y := range sorted {
		if y.ID == shown.ID {
			found, at = true, i
			continue
		}
		others = append(others, c.Option{Value: y.ID.String(), Label: y.Code})
		if found && prev == "" {
			prev = y.ID.String()
		}
	}
	href := func(id uuid.UUID) string {
		u := "/admin/fees/structures?year=" + id.String()
		if view == "versions" {
			u += "&view=versions"
		}
		return u
	}
	lo := max(0, at-1)
	if at < 0 {
		tabs = append(tabs, c.Tab{Label: shown.Code, Href: href(shown.ID), Active: true})
		lo = 0
	}
	for i := lo; i < len(sorted) && len(tabs) < 3; i++ {
		tabs = append(tabs, c.Tab{Label: sorted[i].Code, Href: href(sorted[i].ID), Active: sorted[i].ID == shown.ID})
	}
	if prev == "" && len(others) > 0 {
		prev = others[0].Value
	}
	return tabs, others, prev
}

// coverageRows groups the matrix's cells by programme and level, in the categories' order.
func coverageRows(cov fee.Coverage) []coverageRow {
	var rows []coverageRow
	for _, cell := range cov.Cells {
		if n := len(rows); n == 0 || rows[n-1].Programme != cell.ProgrammeCode || rows[n-1].Level != cell.Level {
			rows = append(rows, coverageRow{Programme: cell.ProgrammeCode, Level: cell.Level})
		}
		rows[len(rows)-1].Cells = append(rows[len(rows)-1].Cells, cell)
	}
	return rows
}

// structureOptions are the New fee structure drawer's programmes and levels, from the matrix.
func structureOptions(v web.View, cov fee.Coverage) ([]c.Option, []c.Option) {
	var programmes []c.Option
	seen := map[uuid.UUID]bool{}
	top := 0
	for _, cell := range cov.Cells {
		if !seen[cell.ProgrammeID] {
			seen[cell.ProgrammeID] = true
			programmes = append(programmes, c.Option{Value: cell.ProgrammeID.String(), Label: cell.ProgrammeCode})
		}
		top = max(top, cell.Level)
	}
	levels := []c.Option{}
	for l := 100; l <= max(top, 100); l += 100 {
		levels = append(levels, c.Option{Value: strconv.Itoa(l), Label: levelLabel(v, l)})
	}
	return programmes, levels
}

func levelLabel(v web.View, level int) string {
	return strings.ReplaceAll(v.T("web.admin.fees.level"), "{n}", strconv.Itoa(level))
}

func digitsOnly(s string) string {
	if _, err := strconv.Atoi(s); err != nil {
		return "0"
	}
	return s
}

// createStructure starts a draft: from the New fee structure drawer, or a matrix cell's Start.
func (h *handlers) createStructure(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.fees.title")
	f := &newStructureForm{Programme: r.PostFormValue("programme"), Level: r.PostFormValue("level"),
		Category: strings.ToLower(strings.TrimSpace(r.PostFormValue("category"))), Errs: map[string]string{}}
	yearID := r.PostFormValue("year")
	year, yerr := uuid.Parse(yearID)
	programme, perr := uuid.Parse(f.Programme)
	level, lerr := strconv.Atoi(f.Level)
	switch {
	case yerr != nil:
		http.Error(w, "bad year", http.StatusBadRequest)
		return
	case perr != nil:
		f.Errs["programme"] = v.T("web.admin.fees.invalid.programme")
	case lerr != nil:
		f.Errs["level"] = v.T("web.admin.fees.invalid.level")
	case f.Category == "":
		f.Errs["category"] = v.T("web.admin.fees.invalid.category")
	}
	if len(f.Errs) == 0 {
		s, err := h.d.Fees.CreateStructure(ctx, fee.StructureInput{YearID: year, ProgrammeID: programme, Level: level, Category: f.Category})
		if err == nil {
			redirect(w, r, "/admin/fees/structures/"+s.ID.String())
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		feeError(v, err, f.Errs, &f.Alert)
	}
	w.Header().Set("HX-Replace-Url", "/admin/fees/structures?year="+year.String()+"&new=1")
	h.renderFees(w, r, http.StatusUnprocessableEntity, year.String(), f, nil)
}

// copyStructures drafts the shown year from another year's published structures.
func (h *handlers) copyStructures(w http.ResponseWriter, r *http.Request) {
	from, ferr := uuid.Parse(r.PostFormValue("from"))
	to, terr := uuid.Parse(r.PostFormValue("to"))
	if terr != nil {
		http.Error(w, "bad year", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.admin.fees.title")
	cf := &copyForm{From: r.PostFormValue("from")}
	if ferr != nil {
		cf.Alert = v.T("web.admin.fees.copy.pick")
	} else {
		res, err := h.d.Fees.CopyStructures(r.Context(), from, to)
		if err == nil {
			redirect(w, r, "/admin/fees/structures?year="+to.String()+"&copied="+strconv.Itoa(len(res.Created))+"&skipped="+strconv.Itoa(len(res.Skipped)))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		cf.Alert = feeMessage(v, err)
	}
	w.Header().Set("HX-Replace-Url", "/admin/fees/structures?year="+to.String()+"&copy=1")
	h.renderFees(w, r, http.StatusUnprocessableEntity, to.String(), nil, cf)
}

// ---------- one structure ----------

type feeStructurePage struct {
	Manage   bool
	S        fee.StructureView
	P        fee.StructurePreview
	Editable bool // a draft, and the caller is the Bursar
	Form     structureForm
	Delete   bool
	Flash    string
	Alert    string
	Tab      string    // items, penalties, holds
	Rules    rulesForm // the penalty and hold settings (as posted back when a save failed)
}

// structureForm is the draft's items and instalments as typed.
type structureForm struct {
	Items map[string]string // item code → amount
	Inst  []instalmentRow
	Errs  map[string]string
}

type instalmentRow struct {
	Percent, Due string
	Blocks       bool
}

func (h *handlers) feeStructure(w http.ResponseWriter, r *http.Request) {
	h.renderStructurePage(w, r, http.StatusOK, nil, "")
}

func (h *handlers) structureID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

// renderStructurePage draws a structure; form is what was posted back when a save failed.
func (h *handlers) renderStructurePage(w http.ResponseWriter, r *http.Request, status int, form *structureForm, alert string) {
	h.renderFeeStructure(w, r, status, form, nil, alert)
}

// renderFeeStructure draws a structure on its tab (?tab=, or the posted tab); rules is the penalty
// or hold settings posted back when their save failed.
func (h *handlers) renderFeeStructure(w http.ResponseWriter, r *http.Request, status int, form *structureForm, rules *rulesForm, alert string) {
	ctx := r.Context()
	id, ok := h.structureID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.admin.fees.title")
	prev, err := h.d.Fees.PreviewStructure(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p := feeStructurePage{Manage: h.d.Fees.CanManageStructures(ctx), S: prev.Structure, P: prev, Alert: alert}
	p.Tab = r.URL.Query().Get("tab")
	if p.Tab == "" && r.Method == http.MethodPost {
		p.Tab = r.PostFormValue("tab")
	}
	p.Tab = structureTab(p.Tab)
	if rules != nil {
		p.Rules = *rules
		if p.Alert == "" {
			p.Alert = rules.Alert
		}
	} else {
		p.Rules = rulesFormOf(p.S.Rules)
	}
	p.Editable = p.Manage && p.S.Status == fee.StructureDraft
	p.Delete = p.Editable && r.URL.Query().Get("delete") == "1"
	switch r.URL.Query().Get("done") {
	case "saved":
		p.Flash = v.T("web.admin.fees.saved")
	case "published":
		p.Flash = v.T("web.admin.fees.published")
	case "version":
		p.Flash = v.T("web.admin.fees.version_opened")
	}
	if form != nil {
		p.Form = *form
		p.Tab = tabWithErrors(p.Tab, form.Errs)
	} else {
		p.Form = formOf(p.S.Structure)
	}
	if p.Editable { // room to add instalments
		for len(p.Form.Inst) < fee.MaxInstalments && len(p.Form.Inst) < max(2, len(p.S.Instalments)+1) {
			p.Form.Inst = append(p.Form.Inst, instalmentRow{})
		}
	}
	web.Render(w, r, status, v, feeStructureView(v, h.moneyShell(r, v, "structures"), p))
}

// formOf is a structure's contents as the form shows them.
func formOf(s fee.Structure) structureForm {
	f := structureForm{Items: map[string]string{}, Errs: map[string]string{}}
	for _, it := range s.Items {
		f.Items[it.Code] = strconv.FormatInt(int64(it.Amount), 10)
	}
	for _, in := range s.Instalments {
		f.Inst = append(f.Inst, instalmentRow{Percent: percentText(in.BasisPoints), Due: in.DueOn.Format(time.DateOnly), Blocks: in.BlocksRegistration})
	}
	return f
}

// percentText is basis points as a percentage: 4050 → "40.5", 6000 → "60".
func percentText(bp int) string {
	return strconv.FormatFloat(float64(bp)/100, 'f', -1, 64)
}

// readStructureForm reads the posted items and instalments. Empty amounts and empty instalment
// rows are left out. Errs names what can't be read.
func readStructureForm(v web.View, vals url.Values) (structureForm, []fee.StructureItem, []fee.StructureInstalment) {
	f := structureForm{Items: map[string]string{}, Errs: map[string]string{}}
	var items []fee.StructureItem
	for _, code := range fee.ItemCodes {
		raw := strings.TrimSpace(vals.Get("item." + code))
		f.Items[code] = raw
		if raw == "" {
			continue
		}
		n, ok := amountOf(raw)
		if !ok {
			f.Errs["item."+code] = v.T("web.admin.fees.invalid.amount")
			continue
		}
		items = append(items, fee.StructureItem{Code: code, Amount: n})
	}
	var inst []fee.StructureInstalment
	for i := range fee.MaxInstalments {
		k := strconv.Itoa(i)
		row := instalmentRow{Percent: strings.TrimSpace(vals.Get("inst" + k + ".percent")), Due: strings.TrimSpace(vals.Get("inst" + k + ".due")),
			Blocks: vals.Get("inst"+k+".blocks") != ""}
		if row.Percent == "" && row.Due == "" {
			continue
		}
		f.Inst = append(f.Inst, row)
		bp, ok := basisPoints(row.Percent)
		if !ok {
			f.Errs["inst"+k+".percent"] = v.T("web.admin.fees.invalid.percent")
		}
		due, err := time.Parse(time.DateOnly, row.Due)
		if err != nil {
			f.Errs["inst"+k+".due"] = v.T("web.admin.fees.invalid.due")
		}
		inst = append(inst, fee.StructureInstalment{BasisPoints: bp, DueOn: due, BlocksRegistration: row.Blocks})
	}
	return f, items, inst
}

// basisPoints reads a percentage with at most two decimals ("40,5" too): 40.5 → 4050.
func basisPoints(s string) (int, bool) {
	x, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSuffix(strings.TrimSpace(s), "%"), ",", "."), 64)
	if err != nil {
		return 0, false
	}
	bp := math.Round(x * 100)
	if math.Abs(x*100-bp) > 1e-6 {
		return 0, false
	}
	return int(bp), true
}

func formVersion(r *http.Request) int {
	n, _ := strconv.Atoi(r.PostFormValue("version"))
	return n
}

// saveStructure replaces a draft's items and instalments.
func (h *handlers) saveStructure(w http.ResponseWriter, r *http.Request) {
	id, ok := h.structureID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.admin.fees.title")
	f, items, inst := readStructureForm(v, r.PostForm)
	if len(f.Errs) == 0 {
		_, err := h.d.Fees.UpdateStructure(r.Context(), id, formVersion(r), items, inst)
		if err == nil {
			to := "/admin/fees/structures/" + id.String() + "?done=saved"
			if tab := structureTab(r.PostForm.Get("tab")); tab != "items" {
				to = "/admin/fees/structures/" + id.String() + "?tab=" + tab + "&done=saved"
			}
			redirect(w, r, to)
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		alert := ""
		feeError(v, err, f.Errs, &alert)
		if alert != "" {
			h.failStructurePage(w, r, &f, alert)
			return
		}
	}
	h.failStructurePage(w, r, &f, v.T("web.admin.fees.fix"))
}

func (h *handlers) failStructurePage(w http.ResponseWriter, r *http.Request, f *structureForm, alert string) {
	to := "/admin/fees/structures/" + r.PathValue("id")
	if tab := structureTab(r.PostFormValue("tab")); tab != "items" {
		to += "?tab=" + tab
	}
	w.Header().Set("HX-Replace-Url", to)
	h.renderStructurePage(w, r, http.StatusUnprocessableEntity, f, alert)
}

// publishStructure puts a draft in force; it supersedes the version before it.
func (h *handlers) publishStructure(w http.ResponseWriter, r *http.Request) {
	h.structureAction(w, r, "published", func(ctx context.Context, id uuid.UUID) (string, error) {
		s, err := h.d.Fees.PublishStructure(ctx, id, formVersion(r))
		return s.ID.String(), err
	})
}

// newStructureVersion opens a draft copied from a published structure.
func (h *handlers) newStructureVersion(w http.ResponseWriter, r *http.Request) {
	h.structureAction(w, r, "version", func(ctx context.Context, id uuid.UUID) (string, error) {
		s, err := h.d.Fees.NewStructureVersion(ctx, id)
		return s.ID.String(), err
	})
}

// deleteStructure removes a draft and goes back to its year.
func (h *handlers) deleteStructure(w http.ResponseWriter, r *http.Request) {
	id, ok := h.structureID(w, r)
	if !ok {
		return
	}
	year := r.PostFormValue("year")
	if err := h.d.Fees.DeleteStructure(r.Context(), id, formVersion(r)); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.admin.fees.title")
		h.failStructurePage(w, r, nil, feeMessage(v, err))
		return
	}
	if _, err := uuid.Parse(year); err != nil {
		redirect(w, r, "/admin/fees/structures")
		return
	}
	redirect(w, r, "/admin/fees/structures?year="+year)
}

// versionsBulk is All versions' bulk bar, for who manages fee structures when a draft is on the
// page: publish the ticked drafts, or delete them. Only drafts get a tick box.
func versionsBulk(v web.View, p feesPage) *c.BulkProps {
	if !p.Manage || !slices.ContainsFunc(p.Versions, isDraft) {
		return nil
	}
	return &c.BulkProps{Form: "versions-bulk", Action: "/admin/fees/structures/bulk", Hidden: p.T.Bulk(v),
		Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"),
		Actions: []c.BulkAction{
			{Label: v.T("web.admin.fees.publish"), Value: "publish", Confirm: v.T("web.admin.fees.bulk.publish_body"), Submit: v.T("web.admin.fees.bulk.publish_submit")},
			{Label: v.T("web.admin.fees.delete"), Value: "delete", Danger: true, Confirm: v.T("web.admin.fees.bulk.delete_body"), Submit: v.T("web.admin.fees.bulk.delete_submit")},
		}}
}

func isDraft(s fee.StructureView) bool { return s.Status == fee.StructureDraft }

// bulkStructures publishes or deletes the drafts ticked on All versions, each with its own
// service call (the same checks, audit and version check as from the structure's page). The
// answer is the table again, with what was done and what couldn't be, by structure.
func (h *handlers) bulkStructures(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.fees.title")
	b := web.BulkOf(r, "/admin/fees/structures")
	if b.Do != "publish" && b.Do != "delete" {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	all, err := h.d.Fees.ListStructures(ctx, fee.StructureFilter{})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	byID := map[uuid.UUID]fee.StructureView{}
	for _, s := range all {
		byID[s.ID] = s
	}
	var run web.BulkRun
	for _, it := range b.Items {
		s, ok := byID[it.ID]
		if !ok {
			continue // not a structure the caller reads: ignored
		}
		if b.Do == "publish" {
			_, err = h.d.Fees.PublishStructure(ctx, it.ID, it.Version)
		} else {
			err = h.d.Fees.DeleteStructure(ctx, it.ID, it.Version)
		}
		why := bulkWhy(v, err)
		if errCode(err) == "fee.structure_incomplete" {
			why = feeMessage(v, err) // and where to see what's missing
		}
		run.Add(structureTitle(v, s)+" · v"+strconv.Itoa(s.Number), why)
	}
	done := "web.admin.fees.bulk.published"
	if b.Do == "delete" {
		done = "web.admin.fees.bulk.deleted"
	}
	report := run.Report(v, v.T(plural(run.OK, done+"_one", done)),
		v.T(plural(len(run.Failed), "web.admin.fees.bulk.failed_one", "web.admin.fees.bulk.failed")))
	h.feesList(w, web.Replay(w, r, b, report))
}

// structureAction runs a change, then shows the structure it leads to; a refusal shows on the
// structure's page.
func (h *handlers) structureAction(w http.ResponseWriter, r *http.Request, done string, do func(context.Context, uuid.UUID) (string, error)) {
	id, ok := h.structureID(w, r)
	if !ok {
		return
	}
	to, err := do(r.Context(), id)
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.admin.fees.title")
		h.failStructurePage(w, r, nil, feeMessage(v, err))
		return
	}
	redirect(w, r, "/admin/fees/structures/"+to+"?done="+done)
}

// feeError puts a fee error on its field when it names one, else in the alert.
func feeError(v web.View, err error, errs map[string]string, alert *string) {
	var e *apperr.Error
	if errors.As(err, &e) {
		if field, _ := e.Params["field"].(string); field != "" {
			key := strings.SplitN(field, ".", 2)[0]
			if s := v.T("web.admin.fees.invalid." + key); s != "web.admin.fees.invalid."+key {
				errs[key] = s
				return
			}
		}
	}
	*alert = feeMessage(v, err)
}

// feeMessage is the text for a refusal; for an incomplete structure, it names what's missing.
func feeMessage(v web.View, err error) string {
	var e *apperr.Error
	if errors.As(err, &e) && e.Code == "fee.structure_incomplete" {
		return v.T("fee.structure_incomplete") + ": " + v.T("web.admin.fees.see_checks")
	}
	return message(v.Locale, err)
}

func isMissing(err error) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// ---------- labels ----------

// phaseStatus is a structure's state as a word and a tone.
func phaseStatus(v web.View, ph fee.Phase) (string, c.Tone) {
	tone := map[fee.Phase]c.Tone{fee.PhaseDraft: c.Neutral, fee.PhaseApproved: c.Info, fee.PhaseActive: c.Success,
		fee.PhaseClosed: c.Neutral, fee.PhaseSuperseded: c.Neutral}[ph]
	return v.T("web.admin.fees.phase." + string(ph)), tone
}

// structureTitle names a structure: "BSC-CSC · Level 200 · regular".
func structureTitle(v web.View, s fee.StructureView) string {
	return s.ProgrammeCode + " · " + levelLabel(v, s.Level) + " · " + s.Category
}

func itemLabel(v web.View, code string) string { return v.T("fee.item." + code) }

func parseDate(s string) (time.Time, error) { return time.Parse(time.DateOnly, s) }

// tabWithErrors is the tab to show a form that came back with errors: the one they are on.
func tabWithErrors(tab string, errs map[string]string) string {
	inst, items := false, false
	for k := range errs {
		if strings.HasPrefix(k, "inst") {
			inst = true
		} else if strings.HasPrefix(k, "item") {
			items = true
		}
	}
	switch {
	case tab == "items" && inst && !items:
		return "penalties"
	case tab != "items" && items && !inst:
		return "items"
	}
	return tab
}
