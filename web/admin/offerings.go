package admin

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/foundation/course"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/lifecycle/registration"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Teaching → Course offerings (A-15, Paper P4-15): a department's offerings for a
// semester. The HOD starts from the curriculum, adds groups, sets lecturers, weekly slots and
// capacity in a drawer, and submits them to the Dean, who approves or returns them all. An
// approved offering can be withdrawn while nobody is registered on it; its class list is a page.
// Rights are the service's: offering.read to see, offering.manage (HOD) to change and submit,
// offering.approve (Dean) to decide. Overlays open from the URL, so nothing needs JavaScript.

const maxSlotRows = 14

type offeringsPage struct {
	Sem     semesterPick
	Depts   []deptChoice
	Dept    deptChoice
	Manage  bool
	Approve bool
	Show    string // all, draft, submitted, approved, withdrawn
	All     []registration.OfferingView
	Rows    []registration.OfferingView // this page
	Counts  map[string]int              // by status, of every offering (the banner and buttons)

	// the table (Paper "09 Tables"): status tabs, search, lecturer and day filters, the pager
	T         web.Table
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Filtered  bool               // a search or filter is applied
	Returned  string             // the Dean's comment on returned offerings
	Notice    string             // what just happened
	Alert     string             // what didn't work
	Bulk      *c.BulkProps       // withdraw or delete the ticked offerings (the HOD); nil: no tick boxes
	Report    *c.BulkReportProps // what the last bulk action did

	Form     *offeringForm
	Return   *reasonForm
	Withdraw *registration.OfferingView
	Delete   *registration.OfferingView
}

type deptChoice struct {
	ID      uuid.UUID
	Code    string
	Name    string
	Faculty string
}

// offeringForm is the drawer that adds a group or changes an offering's plan.
type offeringForm struct {
	ID, Version string
	Course      string // a new offering's course
	Courses     []c.Option
	Title       string // an existing offering's course, e.g. CSC201 · Programming II
	Group       string
	Capacity    string
	Lecturers   []lecturerPick
	Q           string
	People      []registration.Lecturer
	Slots       []slotRow
	Published   bool // approved: only lecturers and capacity change
	Errs        map[string]string
	Alert       string
}

type lecturerPick struct {
	ID   string
	Name string
}

type slotRow struct {
	Day, Start, End string
}

// ---------- the page ----------

func (h *handlers) offerings(w http.ResponseWriter, r *http.Request) {
	h.renderOfferings(w, r, http.StatusOK, &offeringsPage{})
}

// renderOfferings shows the page for the semester and department in the query. o carries a form
// posted back with errors, or an alert.
func (h *handlers) renderOfferings(w http.ResponseWriter, r *http.Request, status int, o *offeringsPage) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.offerings.title")
	q := r.URL.Query()
	p, err := h.offeringsBase(ctx, v, q.Get("semester"), q.Get("dept"))
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Notice = noticeText(v, "offerings", q.Get("done"), q.Get("n"))
	p.Alert = o.Alert
	p.Report = web.BulkReportOf(r)
	if p.Sem.Sel != nil && p.Dept.ID != uuid.Nil {
		p.All, err = h.d.Registration.ListOfferings(ctx, registration.OfferingFilter{SemesterID: p.Sem.Sel.ID, Departments: []uuid.UUID{p.Dept.ID}})
		if err != nil {
			h.problem(w, r, err)
			return
		}
	}
	slices.SortFunc(p.All, func(a, b registration.OfferingView) int {
		return strings.Compare(a.CourseCode+" "+a.Group, b.CourseCode+" "+b.Group)
	})
	for _, x := range p.All {
		p.Counts[showOf(x.Status)]++
		if x.Status == registration.OfferingReturned && x.ReturnComment != "" {
			p.Returned = x.ReturnComment
		}
	}
	p.Counts["all"] = len(p.All)
	t := termTable(r, "add", "edit", "return", "withdraw", "delete", "n")
	if p.Sem.Sel != nil {
		t.Query.Set("semester", p.Sem.ID())
	}
	if p.Dept.ID != uuid.Nil {
		t.Query.Set("dept", p.Dept.ID.String())
	}
	p.buildTable(v, t)
	h.offeringOverlays(ctx, v, q, &p, o)
	web.Render(w, r, status, v, offeringsView(v, h.academicsShell(r, v, "offerings"), p))
}

// buildTable filters the department's offerings (status tab, search, lecturer, day), counts
// what each tab and filter would show, and cuts the page: a department's offerings for a
// semester are few, so they are loaded whole.
func (p *offeringsPage) buildTable(v web.View, t web.Table) {
	p.Show = t.Get("show")
	switch p.Show {
	case "draft", "submitted", "approved", "withdrawn":
	default:
		p.Show = "all"
	}
	search, lecturer, day := t.Get("q"), t.Get("lecturer"), t.Get("day")
	tabs := map[string]int{}
	lecturers, days := map[string]int{}, map[string]int{}
	names := map[string]string{}
	var rows []registration.OfferingView
	for _, x := range p.All {
		if !matches(search, x.CourseCode, x.TitleEN, x.TitleFR, x.Group, lecturerNames(x)) {
			continue
		}
		inTab := p.Show == "all" || showOf(x.Status) == p.Show
		byLecturer := lecturer == "" || hasLecturer(x, lecturer)
		onDay := day == "" || hasDay(x, day)
		if byLecturer && onDay {
			tabs["all"]++
			tabs[showOf(x.Status)]++
		}
		if inTab && onDay {
			if len(x.Lecturers) == 0 {
				lecturers["none"]++
			}
			for _, l := range x.Lecturers {
				lecturers[l.String()]++
				names[l.String()] = x.LecturerNames[l]
			}
		}
		if inTab && byLecturer {
			seen := map[int]bool{}
			for _, s := range x.Slots {
				if !seen[s.Day] {
					seen[s.Day] = true
					days[strconv.Itoa(s.Day)]++
				}
			}
		}
		if inTab && byLecturer && onDay {
			rows = append(rows, x)
		}
	}
	p.Filtered = search != "" || lecturer != "" || day != ""
	p.Tabs = nil
	for _, s := range []string{"all", "draft", "submitted", "approved", "withdrawn"} {
		value := s
		if s == "all" {
			value = ""
		}
		tb := termTab(t, "show", value, v.T("web.admin.offerings.tab."+s), tabs[s])
		tb.Active = p.Show == s
		p.Tabs = append(p.Tabs, tb)
	}
	p.Search = termSearch(t, v.T("web.admin.offerings.search"))
	byName := web.Filter{Key: "lecturer", Label: v.T("web.admin.offerings.col.lecturer")}
	ids := make([]string, 0, len(names))
	for id := range names {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int { return strings.Compare(names[a], names[b]) })
	if lecturer != "" && lecturer != "none" && names[lecturer] == "" {
		for _, x := range p.All { // the chip of a lecturer the other filters leave out
			for _, l := range x.Lecturers {
				if l.String() == lecturer {
					names[lecturer] = x.LecturerNames[l]
				}
			}
		}
		if names[lecturer] != "" {
			ids = append(ids, lecturer)
		}
	}
	byName.Options = append(byName.Options, web.FilterValue{Value: "none", Label: v.T("web.admin.offerings.no_lecturer"), Count: lecturers["none"]})
	for _, id := range ids {
		byName.Options = append(byName.Options, web.FilterValue{Value: id, Label: names[id], Count: lecturers[id]})
	}
	byDay := web.Filter{Key: "day", Label: v.T("web.admin.offerings.col.day")}
	for d := 1; d <= 7; d++ {
		k := strconv.Itoa(d)
		if days[k] > 0 || day == k {
			byDay.Options = append(byDay.Options, web.FilterValue{Value: k, Label: v.T("web.admin.offerings.day." + k), Count: days[k]})
		}
	}
	p.FilterBar = t.Filters(v, v.T(plural(len(rows), "web.admin.offerings.match_one", "web.admin.offerings.match_many")), len(rows), byName, byDay)
	p.Rows = web.Slice(&t, rows)
	p.Pager = t.Pager(v, len(rows), len(p.Rows))
	p.T = t
	p.bulkBar(v)
}

// bulkBar is the HOD's bar over the ticked offerings: withdraw the approved ones, delete the drafts
// (the row actions, so only for whoever manages the department and only when the page has such rows).
func (p *offeringsPage) bulkBar(v web.View) {
	p.Bulk = nil
	if !p.Manage || p.Sem.Sel == nil {
		return
	}
	var acts []c.BulkAction
	if slices.ContainsFunc(p.Rows, func(x registration.OfferingView) bool { return x.Status == registration.OfferingApproved }) {
		acts = append(acts, c.BulkAction{Label: v.T("web.admin.offerings.withdraw"), Value: "withdraw", Danger: true,
			Confirm: v.T("web.admin.offerings.bulk.withdraw_body"), Submit: v.T("web.admin.offerings.bulk.withdraw_submit")})
	}
	if slices.ContainsFunc(p.Rows, func(x registration.OfferingView) bool { return x.Deletable() }) {
		acts = append(acts, c.BulkAction{Label: v.T("web.admin.offerings.delete"), Value: "delete", Danger: true,
			Confirm: v.T("web.admin.offerings.bulk.delete_body"), Submit: v.T("web.admin.offerings.bulk.delete_submit")})
	}
	if len(acts) > 0 {
		p.Bulk = &c.BulkProps{Form: "offerings-bulk", Action: "/admin/offerings/bulk", Hidden: termBulk(v, p.T, "done", "n"),
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"), Actions: acts}
	}
}

// bulkable: the offering has a row action the bar offers (withdraw an approved one, delete a draft).
func bulkable(x registration.OfferingView) bool {
	return x.Status == registration.OfferingApproved || x.Deletable()
}

// termBulk is a bulk bar's hidden fields (Table.Bulk) without the keys of a notice already shown.
func termBulk(v web.View, t web.Table, drop ...string) map[string]string {
	t.Query = maps.Clone(t.Query)
	for _, k := range drop {
		t.Query.Del(k)
	}
	return t.Bulk(v)
}

func hasLecturer(x registration.OfferingView, id string) bool {
	if id == "none" {
		return len(x.Lecturers) == 0
	}
	return slices.ContainsFunc(x.Lecturers, func(l uuid.UUID) bool { return l.String() == id })
}

func hasDay(x registration.OfferingView, day string) bool {
	return slices.ContainsFunc(x.Slots, func(s registration.Slot) bool { return strconv.Itoa(s.Day) == day })
}

// offeringsBase is the semester, the departments the caller follows and the one chosen, with
// what the caller may do there.
func (h *handlers) offeringsBase(ctx context.Context, v web.View, sem, dept string) (offeringsPage, error) {
	p := offeringsPage{Sem: h.semesters(ctx, sem), Counts: map[string]int{}}
	s, err := h.d.Units.Structure(ctx, false)
	if err != nil {
		return p, err
	}
	var manage, approve []deptChoice
	for _, f := range s.Faculties {
		if f.Status != orgunit.StatusActive {
			continue
		}
		for _, d := range f.Departments {
			if d.Status != orgunit.StatusActive || !h.d.Registration.CanReadOfferings(ctx, d.ID) {
				continue
			}
			ch := deptChoice{ID: d.ID, Code: d.Code, Name: d.Name(v.Locale), Faculty: f.Code}
			p.Depts = append(p.Depts, ch)
			if h.d.Registration.CanManageOfferings(ctx, d.ID) {
				manage = append(manage, ch)
			} else if h.d.Registration.CanApproveOfferings(ctx, d.ID) {
				approve = append(approve, ch)
			}
		}
	}
	for _, d := range p.Depts {
		if d.ID.String() == dept {
			p.Dept = d
		}
	}
	if p.Dept.ID == uuid.Nil {
		switch {
		case len(manage) > 0:
			p.Dept = manage[0]
		case len(approve) > 0:
			p.Dept = approve[0]
		case len(p.Depts) > 0:
			p.Dept = p.Depts[0]
		}
	}
	if p.Dept.ID != uuid.Nil {
		p.Manage = h.d.Registration.CanManageOfferings(ctx, p.Dept.ID)
		p.Approve = h.d.Registration.CanApproveOfferings(ctx, p.Dept.ID)
	}
	return p, nil
}

// offeringOverlays opens what the URL asks for, unless a posted form already supplies it.
func (h *handlers) offeringOverlays(ctx context.Context, v web.View, q url.Values, p *offeringsPage, o *offeringsPage) {
	find := func(id string) *registration.OfferingView {
		for i := range p.All {
			if p.All[i].ID.String() == id {
				return &p.All[i]
			}
		}
		return nil
	}
	switch {
	case o.Form != nil:
		p.Form = o.Form
	case q.Get("add") == "1" && p.Manage && p.Sem.Sel != nil:
		p.Form = &offeringForm{Group: "G1", Errs: map[string]string{}}
	case q.Get("edit") != "" && p.Manage:
		if x := find(q.Get("edit")); x != nil && editable(x.Status) {
			p.Form = offeringFormOf(*x, v.Locale)
		}
	}
	if p.Form != nil {
		if p.Form.ID == "" {
			p.Form.Courses = h.courseOptions(ctx, v, p.Dept.ID)
		}
		if !p.Form.Published { // two empty rows to add slots without JavaScript
			for want := min(len(p.Form.Slots)+2, maxSlotRows); len(p.Form.Slots) < want; {
				p.Form.Slots = append(p.Form.Slots, slotRow{Day: "1"})
			}
		}
	}
	switch {
	case o.Return != nil:
		p.Return = o.Return
	case q.Get("return") == "1" && p.Approve && p.Counts["submitted"] > 0:
		p.Return = &reasonForm{Errs: map[string]string{}}
	}
	if x := find(q.Get("withdraw")); x != nil && p.Manage && x.Status == registration.OfferingApproved {
		p.Withdraw = x
	}
	if x := find(q.Get("delete")); x != nil && p.Manage && x.Deletable() {
		p.Delete = x
	}
}

func (h *handlers) courseOptions(ctx context.Context, v web.View, dept uuid.UUID) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.admin.offerings.form.pick_course")}}
	active := course.StatusActive
	page, err := h.d.Courses.List(ctx, course.Filter{DepartmentID: &dept, Status: &active}, 500)
	if err != nil {
		return out
	}
	for _, x := range page.Items {
		title := x.TitleEN
		if v.Locale == "fr" {
			title = x.TitleFR
		}
		out = append(out, c.Option{Value: x.ID.String(), Label: x.Code + " · " + title})
	}
	return out
}

func offeringFormOf(x registration.OfferingView, locale string) *offeringForm {
	f := &offeringForm{ID: x.ID.String(), Version: strconv.Itoa(x.Version), Title: x.CourseCode + " · " + x.Title(locale),
		Group: x.Group, Published: x.Status == registration.OfferingApproved, Errs: map[string]string{}}
	if x.Capacity != nil {
		f.Capacity = strconv.Itoa(*x.Capacity)
	}
	for _, l := range x.Lecturers {
		f.Lecturers = append(f.Lecturers, lecturerPick{ID: l.String(), Name: x.LecturerNames[l]})
	}
	for _, s := range x.Slots {
		f.Slots = append(f.Slots, slotRow{Day: strconv.Itoa(s.Day), Start: registration.FormatClock(s.Start), End: registration.FormatClock(s.End)})
	}
	return f
}

// editable: the HOD can change a draft or returned offering, and an approved one's lecturers and capacity.
func editable(s registration.OfferingStatus) bool {
	return s == registration.OfferingDraft || s == registration.OfferingReturned || s == registration.OfferingApproved
}

// showOf is the filter tab an offering falls under: returned offerings are drafts again.
func showOf(s registration.OfferingStatus) string {
	if s == registration.OfferingReturned {
		return "draft"
	}
	return string(s)
}

func lecturerNames(x registration.OfferingView) string {
	var out []string
	for _, l := range x.Lecturers {
		out = append(out, x.LecturerNames[l])
	}
	return strings.Join(out, ", ")
}

// noticeText is the success line after an action (?done=), from web.admin.<area>.done.<done>.
func noticeText(v web.View, area, done, n string) string {
	key := "web.admin." + area + ".done." + done
	if done == "" || strings.ContainsAny(done, "./") || v.T(key) == key {
		return ""
	}
	return strings.ReplaceAll(v.T(key), "{n}", n)
}

// ---------- actions ----------

// offeringsBack is the page's address for a semester and department, with more query.
func offeringsBack(sem, dept string, more ...string) string {
	return withQuery("/admin/offerings", append([]string{"semester", sem, "dept", dept}, more...)...)
}

// failOfferings re-renders the page from a post, with the form or alert.
func (h *handlers) failOfferings(w http.ResponseWriter, r *http.Request, sem, dept string, o *offeringsPage, back string) {
	r.URL.RawQuery = url.Values{"semester": {sem}, "dept": {dept}}.Encode()
	w.Header().Set("HX-Replace-Url", back)
	h.renderOfferings(w, r, http.StatusUnprocessableEntity, o)
}

// batchIDs reads the semester and department a page-wide action is for.
func batchIDs(r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	_ = r.ParseForm()
	sem, err1 := uuid.Parse(r.PostFormValue("semester"))
	dept, err2 := uuid.Parse(r.PostFormValue("dept"))
	return sem, dept, err1 == nil && err2 == nil
}

// startOfferings drafts a G1 of each course the curriculum puts in the semester.
func (h *handlers) startOfferings(w http.ResponseWriter, r *http.Request) {
	sem, dept, ok := batchIDs(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	out, err := h.d.Registration.StartFromCurriculum(r.Context(), sem, dept)
	h.afterBatch(w, r, sem, dept, "started", len(out), err)
}

// submitOfferings sends the department's drafts to the Dean.
func (h *handlers) submitOfferings(w http.ResponseWriter, r *http.Request) {
	sem, dept, ok := batchIDs(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	out, err := h.d.Registration.SubmitOfferings(r.Context(), sem, dept)
	h.afterBatch(w, r, sem, dept, "submitted", len(out), err)
}

// decideOfferings is the Dean's answer: approve all, or return all with a comment.
func (h *handlers) decideOfferings(w http.ResponseWriter, r *http.Request) {
	sem, dept, ok := batchIDs(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	approve := r.PostFormValue("decision") == "approve"
	comment := strings.TrimSpace(r.PostFormValue("comment"))
	if !approve && comment == "" {
		v := web.NewView(r, "web.admin.offerings.title")
		f := &reasonForm{Errs: map[string]string{"comment": v.T("web.admin.offerings.return.comment_required")}}
		h.failOfferings(w, r, sem.String(), dept.String(), &offeringsPage{Return: f}, offeringsBack(sem.String(), dept.String(), "return", "1"))
		return
	}
	out, err := h.d.Registration.DecideOfferings(r.Context(), sem, dept, approve, comment)
	done := "returned"
	if approve {
		done = "approved"
	}
	h.afterBatch(w, r, sem, dept, done, len(out), err)
}

func (h *handlers) afterBatch(w http.ResponseWriter, r *http.Request, sem, dept uuid.UUID, done string, n int, err error) {
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.admin.offerings.title")
		h.failOfferings(w, r, sem.String(), dept.String(), &offeringsPage{Alert: message(v.Locale, err)}, offeringsBack(sem.String(), dept.String()))
		return
	}
	redirect(w, r, offeringsBack(sem.String(), dept.String(), "done", done, "n", strconv.Itoa(n)))
}

// offeringFormFrom reads the drawer: the plan, the lecturers kept and found, and the slots typed.
func (h *handlers) offeringFormFrom(ctx context.Context, dept uuid.UUID, vals url.Values) *offeringForm {
	f := &offeringForm{ID: vals.Get("id"), Version: vals.Get("version"), Course: vals.Get("course"), Title: vals.Get("title"),
		Group: strings.ToUpper(strings.TrimSpace(vals.Get("group"))), Capacity: strings.TrimSpace(vals.Get("capacity")),
		Q: strings.TrimSpace(vals.Get("who")), Published: vals.Get("published") == "1", Errs: map[string]string{}}
	for _, id := range vals["lecturer"] {
		if _, err := uuid.Parse(id); err == nil && !slices.ContainsFunc(f.Lecturers, func(l lecturerPick) bool { return l.ID == id }) {
			f.Lecturers = append(f.Lecturers, lecturerPick{ID: id, Name: vals.Get("ln." + id)})
		}
	}
	days, starts, ends := vals["slotDay"], vals["slotStart"], vals["slotEnd"]
	for i := range starts {
		row := slotRow{Start: strings.TrimSpace(starts[i])}
		if i < len(days) {
			row.Day = days[i]
		}
		if i < len(ends) {
			row.End = strings.TrimSpace(ends[i])
		}
		if row.Start != "" || row.End != "" {
			f.Slots = append(f.Slots, row)
		}
	}
	if f.Q != "" {
		people, _ := h.d.Registration.FindLecturers(ctx, dept, f.Q, 8)
		for _, p := range people {
			if !slices.ContainsFunc(f.Lecturers, func(l lecturerPick) bool { return l.ID == p.PersonID.String() }) {
				f.People = append(f.People, p)
			}
		}
	}
	return f
}

// input turns the drawer into what the service takes; bad names a field that isn't valid.
func (f *offeringForm) input() (registration.OfferingInput, string) {
	in := registration.OfferingInput{Group: f.Group}
	if f.Capacity != "" {
		n, err := strconv.Atoi(f.Capacity)
		if err != nil {
			return in, "capacity"
		}
		in.Capacity = &n
	}
	for _, l := range f.Lecturers {
		in.Lecturers = append(in.Lecturers, uuid.MustParse(l.ID))
	}
	for _, s := range f.Slots {
		day, err := strconv.Atoi(s.Day)
		if err != nil {
			return in, "slots"
		}
		start, err := registration.ParseClock(s.Start)
		if err != nil {
			return in, "slots"
		}
		end := 24 * 60
		if s.End != "24:00" {
			if end, err = registration.ParseClock(s.End); err != nil {
				return in, "slots"
			}
		}
		in.Slots = append(in.Slots, registration.Slot{Day: day, Start: start, End: end})
	}
	return in, ""
}

// saveOffering is the drawer: a new group of a course, or an offering's changed plan. Find
// (do=search) posts the drawer back to look for a lecturer, keeping what was typed.
func (h *handlers) saveOffering(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sem, dept, ok := batchIDs(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.admin.offerings.title")
	f := h.offeringFormFrom(ctx, dept, r.PostForm)
	back := offeringsBack(sem.String(), dept.String(), "add", "1")
	if f.ID != "" {
		back = offeringsBack(sem.String(), dept.String(), "edit", f.ID)
	}
	if r.PostFormValue("do") == "search" || (f.Q != "" && r.PostFormValue("do") != "save") {
		r.URL.RawQuery = url.Values{"semester": {sem.String()}, "dept": {dept.String()}}.Encode()
		w.Header().Set("HX-Replace-Url", back)
		h.renderOfferings(w, r, http.StatusOK, &offeringsPage{Form: f})
		return
	}
	in, bad := f.input()
	if bad != "" {
		f.Errs[bad] = v.T("web.admin.offerings.invalid." + bad)
		h.failOfferings(w, r, sem.String(), dept.String(), &offeringsPage{Form: f}, back)
		return
	}
	var err error
	done := "saved"
	if f.ID == "" {
		courseID, perr := uuid.Parse(f.Course)
		if perr != nil {
			f.Errs["course"] = v.T("web.admin.offerings.invalid.course")
			h.failOfferings(w, r, sem.String(), dept.String(), &offeringsPage{Form: f}, back)
			return
		}
		_, err = h.d.Registration.CreateOffering(ctx, sem, courseID, in)
		done = "created"
	} else {
		id, perr := uuid.Parse(f.ID)
		version, _ := strconv.Atoi(f.Version)
		if perr != nil {
			http.NotFound(w, r)
			return
		}
		_, err = h.d.Registration.UpdateOffering(ctx, id, version, in)
	}
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if fe := fieldErrors(v.Locale, err); fe != nil {
			for k, m := range fe {
				f.Errs[k] = m
			}
		} else if errCode(err) == "offering.group_taken" {
			f.Errs["group"] = message(v.Locale, err)
		} else {
			f.Alert = message(v.Locale, err)
		}
		h.failOfferings(w, r, sem.String(), dept.String(), &offeringsPage{Form: f}, back)
		return
	}
	redirect(w, r, offeringsBack(sem.String(), dept.String(), "done", done, "n", "1"))
}

// withdrawOffering takes an approved offering out of registration; deleteOffering removes a draft.
func (h *handlers) withdrawOffering(w http.ResponseWriter, r *http.Request) {
	h.offeringAction(w, r, "withdrawn", func(ctx context.Context, id uuid.UUID, version int) error {
		_, err := h.d.Registration.WithdrawOffering(ctx, id, version)
		return err
	})
}

func (h *handlers) deleteOffering(w http.ResponseWriter, r *http.Request) {
	h.offeringAction(w, r, "deleted", h.d.Registration.DeleteOffering)
}

func (h *handlers) offeringAction(w http.ResponseWriter, r *http.Request, done string, fn func(context.Context, uuid.UUID, int) error) {
	sem, dept, ok := batchIDs(r)
	id, err := uuid.Parse(r.PathValue("id"))
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	if err := fn(r.Context(), id, version); err != nil {
		h.afterBatch(w, r, sem, dept, done, 0, err)
		return
	}
	redirect(w, r, offeringsBack(sem.String(), dept.String(), "done", done, "n", "1"))
}

// bulkOfferings withdraws or deletes the offerings ticked on the page, each with its own service
// call (the same rights, rules, audit and version check as one at a time). The answer is the
// page again, with what was done and each offering it wasn't, by course and group.
func (h *handlers) bulkOfferings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.offerings.title")
	b := web.BulkOf(r, "/admin/offerings")
	back, err := url.Parse(b.Back)
	if err != nil {
		http.Redirect(w, r, "/admin/offerings", http.StatusSeeOther)
		return
	}
	sem, err1 := uuid.Parse(back.Query().Get("semester"))
	dept, err2 := uuid.Parse(back.Query().Get("dept"))
	if (b.Do != "withdraw" && b.Do != "delete") || err1 != nil || err2 != nil {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	all, err := h.d.Registration.ListOfferings(ctx, registration.OfferingFilter{SemesterID: sem, Departments: []uuid.UUID{dept}})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	byID := map[uuid.UUID]registration.OfferingView{}
	for _, x := range all {
		byID[x.ID] = x
	}
	var run web.BulkRun
	for _, it := range b.Items {
		x, ok := byID[it.ID]
		if !ok {
			continue // not an offering of this page: ignored
		}
		name := x.CourseCode + " " + x.Group
		switch {
		case b.Do == "withdraw" && x.Status != registration.OfferingApproved:
			run.Add(name, v.T("web.admin.offerings.bulk.not_approved"))
		case b.Do == "withdraw":
			_, err := h.d.Registration.WithdrawOffering(ctx, x.ID, it.Version)
			run.Add(name, bulkWhy(v, err))
		case !x.Deletable():
			run.Add(name, v.T("web.admin.offerings.bulk.not_draft"))
		default:
			run.Add(name, bulkWhy(v, h.d.Registration.DeleteOffering(ctx, x.ID, it.Version)))
		}
	}
	failed := v.T(plural(len(run.Failed), "web.structure.bulk.failed_one", "web.structure.bulk.failed"))
	report := run.Report(v, v.T(plural(run.OK, "web.admin.offerings.bulk.withdrawn_one", "web.admin.offerings.bulk.withdrawn")), failed)
	if b.Do == "delete" {
		report = run.Report(v, v.T(plural(run.OK, "web.admin.offerings.bulk.deleted_one", "web.admin.offerings.bulk.deleted")), failed)
	}
	h.renderOfferings(w, web.Replay(w, r, b, report), http.StatusOK, &offeringsPage{})
}

// ---------- the class list ----------

// classListPage is an offering's registered students (Paper "09 Tables"): search, a level
// filter and the pager. A class list is bounded by the offering's seats, so it is paged here.
type classListPage struct {
	O         registration.OfferingView
	Students  []registration.ClassListEntry // this page
	Total     int                           // registered, before any filter
	Back      string
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Filtered  bool
}

func (h *handlers) classList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.offerings.class_list")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	o, err := h.d.Registration.GetOffering(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	list, err := h.d.Registration.ClassList(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	t := termTable(r)
	search, level := t.Get("q"), termLevel(t)
	levels := map[int]int{}
	var rows []registration.ClassListEntry
	for _, s := range list {
		if !matches(search, s.Matricule, s.Name) {
			continue
		}
		levels[s.Level]++
		if level == nil || s.Level == *level {
			rows = append(rows, s)
		}
	}
	p := classListPage{O: o, Total: len(list), Back: offeringsBack(o.SemesterID.String(), o.DepartmentID.String()),
		Search: termSearch(t, v.T("web.admin.window.search_students")), Filtered: search != "" || level != nil}
	p.FilterBar = t.Filters(v, v.T(plural(len(rows), "web.admin.window.match_student", "web.admin.window.match_students")), len(rows),
		termLevelFilter(v, t, levels))
	p.Students = web.Slice(&t, rows)
	p.Pager = t.Pager(v, len(rows), len(p.Students))
	web.Render(w, r, http.StatusOK, v, classListView(v, h.academicsShell(r, v, "offerings"), p))
}

// ---------- shown on the page ----------

// offeringStatus is the status pill: a draft without a lecturer says so (Paper "Needs lecturer").
func offeringStatus(v web.View, x registration.OfferingView) (string, c.Tone) {
	switch x.Status {
	case registration.OfferingDraft:
		if len(x.Lecturers) == 0 {
			return v.T("web.admin.offerings.status.needs_lecturer"), c.Warning
		}
		return v.T("web.admin.offerings.status.draft"), c.Neutral
	case registration.OfferingSubmitted:
		return v.T("web.admin.offerings.status.submitted"), c.Info
	case registration.OfferingApproved:
		return v.T("web.admin.offerings.status.approved"), c.Success
	case registration.OfferingReturned:
		return v.T("web.admin.offerings.status.returned"), c.Warning
	}
	return v.T("web.admin.offerings.status.withdrawn"), c.Neutral
}

// slotText is "Mon 08:00–10:00, Wed 10:00–12:00".
func slotText(v web.View, ss []registration.Slot) string {
	var out []string
	for _, s := range ss {
		out = append(out, v.T("web.admin.offerings.day_short."+strconv.Itoa(s.Day))+" "+registration.FormatClock(s.Start)+"–"+registration.FormatClock(s.End))
	}
	return strings.Join(out, ", ")
}

// seatsText is "12 / 40", or "12 · no limit".
func seatsText(v web.View, x registration.OfferingView) string {
	if x.Capacity == nil {
		return strconv.Itoa(x.SeatsTaken) + " · " + v.T("web.admin.offerings.no_limit")
	}
	return strconv.Itoa(x.SeatsTaken) + " / " + strconv.Itoa(*x.Capacity)
}

func dayOptions(v web.View) []c.Option {
	out := []c.Option{}
	for d := 1; d <= 7; d++ {
		out = append(out, c.Option{Value: strconv.Itoa(d), Label: v.T("web.admin.offerings.day." + strconv.Itoa(d))})
	}
	return out
}

func deptOptions(ds []deptChoice) []c.Option {
	out := make([]c.Option, 0, len(ds))
	for _, d := range ds {
		out = append(out, c.Option{Value: d.ID.String(), Label: d.Faculty + " · " + d.Code + " · " + d.Name})
	}
	return out
}

// readyLine is the table's footer: "13 of 14 ready · 1 needs a lecturer".
func readyLine(v web.View, all []registration.OfferingView) string {
	open, missing := 0, 0
	for _, x := range all {
		if x.Status == registration.OfferingDraft || x.Status == registration.OfferingReturned {
			open++
			if len(x.Lecturers) == 0 {
				missing++
			}
		}
	}
	if open == 0 {
		return ""
	}
	return strconvReplace(v.T("web.admin.offerings.ready_line"), "{k}", strconv.Itoa(open-missing), "{n}", strconv.Itoa(open), "{m}", strconv.Itoa(missing))
}
