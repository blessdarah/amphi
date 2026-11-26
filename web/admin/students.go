package admin

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/programme"
	"unisys/internal/lifecycle/student"
	"unisys/web"
	c "unisys/web/components"
)

// Students → Records (A-14, Paper P3-14): the records table in the caller's scope, a student's
// record page, and the queues: documents to review (faculty officer), corrections to locked
// fields (the Registrar decides), and status changes (entered by an officer, approved, returned
// or refused by the Vice-Dean student records, recorded by the Registrar). Rights are the
// service's, asked per student (student.RightsOn), so a page shows only what would be allowed.

// ---------- the records table ----------

// The records table pages in SQL (a school has thousands of students): CountStudents tallies the
// search per status, faculty, programme and level, so one query gives the tabs' counts, the
// Filter menu options with their counts and the total, all in the caller's scope.

type studentsPage struct {
	Rows       []student.Listed
	Programmes map[uuid.UUID]string // codes
	Tabs       []c.Tab
	Search     c.SearchProps
	FilterBar  c.FilterBarProps
	Pager      c.PagerProps
	Notice     string
	Holds      map[uuid.UUID]int // M17: holds in force per student; nil: no Holds column (holds.go)
}

var studentTabs = []student.Status{student.StatusActive, student.StatusDeferred, student.StatusSuspended, student.StatusWithdrawn, student.StatusGraduated}

func (h *handlers) studentsList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.title")
	t := listTable(r, "/admin/students")
	p := studentsPage{Programmes: h.programmeCodes(ctx), Notice: noticeText(v, "students", r.URL.Query().Get("done"), "1")}
	f := student.StudentFilter{Query: t.Get("q")}
	if s := student.Status(t.Get("status")); slices.Contains(studentTabs, s) {
		f.Status = s
	}
	facultyNames := h.facultyNames(ctx, v)
	if id := idParam(t, "faculty"); id != nil && facultyNames[*id] != "" {
		f.FacultyID = id
	}
	if id := idParam(t, "programme"); id != nil && p.Programmes[*id] != "" {
		f.ProgrammeID = id
	}
	if n, err := strconv.Atoi(t.Get("level")); err == nil && n > 0 {
		f.Level = &n
	}
	counts, err := h.d.Students.CountStudents(ctx, f.Query)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	// a count row is in the table when it passes every filter but the one skipped
	in := func(x student.StudentCount, skip string) bool {
		return (skip == "status" || f.Status == "" || x.Status == f.Status) &&
			(skip == "faculty" || f.FacultyID == nil || x.FacultyID == *f.FacultyID) &&
			(skip == "programme" || f.ProgrammeID == nil || x.ProgrammeID == *f.ProgrammeID) &&
			(skip == "level" || f.Level == nil || x.Level == *f.Level)
	}
	total := 0
	byStatus, byFaculty, byProgramme, byLevel := map[student.Status]int{}, map[uuid.UUID]int{}, map[uuid.UUID]int{}, map[int]int{}
	for _, x := range counts {
		if in(x, "") {
			total += x.N
		}
		if in(x, "status") {
			byStatus[x.Status] += x.N
			byStatus[""] += x.N
		}
		if in(x, "faculty") {
			byFaculty[x.FacultyID] += x.N
		}
		if in(x, "programme") {
			byProgramme[x.ProgrammeID] += x.N
		}
		if in(x, "level") {
			byLevel[x.Level] += x.N
		}
	}
	fitPage(&t, total)
	f.Offset = t.Offset()
	rows, _, err := h.d.Students.ListStudents(ctx, f, t.Size)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Rows = rows
	p.Holds = h.holdCountsFor(ctx, rows)
	p.Tabs = []c.Tab{{Label: v.T("web.admin.students.tab.all"), Href: t.Href("status", ""), Count: web.Number(v, byStatus[""]), Active: f.Status == ""}}
	for _, s := range studentTabs {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admin.students.status." + string(s)), Href: t.Href("status", string(s)),
			Count: web.Number(v, byStatus[s]), Active: f.Status == s})
	}
	p.Search = c.SearchProps{Action: t.Path, Value: f.Query, Placeholder: v.T("web.admin.students.search"), Hidden: t.Keep("q")}
	faculties := web.Filter{Key: "faculty", Label: v.T("web.admin.students.filter.faculty")}
	for id, name := range facultyNames {
		if byFaculty[id] > 0 || (f.FacultyID != nil && *f.FacultyID == id) {
			faculties.Options = append(faculties.Options, web.FilterValue{Value: id.String(), Label: name, Count: byFaculty[id]})
		}
	}
	programmes := web.Filter{Key: "programme", Label: v.T("web.admin.window.col.programme")}
	for id, code := range p.Programmes {
		if byProgramme[id] > 0 || (f.ProgrammeID != nil && *f.ProgrammeID == id) {
			programmes.Options = append(programmes.Options, web.FilterValue{Value: id.String(), Label: code, Count: byProgramme[id]})
		}
	}
	levels := web.Filter{Key: "level", Label: v.T("web.admin.window.col.level")}
	if f.Level != nil {
		if _, ok := byLevel[*f.Level]; !ok {
			byLevel[*f.Level] = 0 // the applied level keeps its chip when the search finds nobody there
		}
	}
	for _, n := range slices.Sorted(maps.Keys(byLevel)) {
		levels.Options = append(levels.Options, web.FilterValue{Value: strconv.Itoa(n), Label: strconv.Itoa(n), Count: byLevel[n]})
	}
	sortOptions(&faculties)
	sortOptions(&programmes)
	p.FilterBar = t.Filters(v, v.T(plural(total, "web.admin.students.match_one", "web.admin.students.match")), total, faculties, programmes, levels)
	p.Pager = t.Pager(v, total, len(rows))
	web.Render(w, r, http.StatusOK, v, studentsView(v, h.studentsShell(r, v, "students"), p))
}

// facultyNames are the faculties and schools by id, in the page's language.
func (h *handlers) facultyNames(ctx context.Context, v web.View) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		return out
	}
	for _, f := range s.Faculties {
		out[f.ID] = f.NameEN
		if v.Locale == "fr" && f.NameFR != "" {
			out[f.ID] = f.NameFR
		}
	}
	return out
}

// ---------- list tables ----------

// listTable is a list page's table state. path is the list's own (a POST that renders the list
// again has another), and the one-off keys (a dialog to open, a notice) are left out of its links.
func listTable(r *http.Request, path string, oneOff ...string) web.Table {
	t := web.TableOf(r.URL)
	t.Path = path
	for _, k := range oneOff {
		t.Query.Del(k)
	}
	return t
}

// fitPage goes back to the last page when the filters leave fewer rows than the page asks for.
func fitPage(t *web.Table, total int) {
	if last := max((total+t.Size-1)/t.Size, 1); t.Page > last {
		t.Page = last
	}
}

// here is the list page as it is now (filters and page), for a dialog's close link and its form's
// back field.
func here(t web.Table) string { return t.Href("page", strconv.Itoa(t.Page)) }

// openOn is the link that opens a row's dialog (key=id) on the list as it is now.
func openOn(t web.Table, key, id string) string {
	return t.Href(key, id, "page", strconv.Itoa(t.Page))
}

// backTo points a failed dialog post at the list it came from (the form's back field: its filters
// and page) with the dialog open again, and returns that URL for HX-Replace-Url.
func backTo(r *http.Request, path, key, id string) string {
	q := url.Values{}
	if u, err := url.Parse(r.PostFormValue("back")); err == nil && u.Path == path {
		q = u.Query()
	}
	if key != "" {
		q.Set(key, id)
	}
	r.URL.RawQuery = q.Encode()
	if r.URL.RawQuery == "" {
		return path
	}
	return path + "?" + r.URL.RawQuery
}

func idParam(t web.Table, key string) *uuid.UUID {
	if id, err := uuid.Parse(t.Get(key)); err == nil {
		return &id
	}
	return nil
}

func sortOptions(f *web.Filter) {
	slices.SortFunc(f.Options, func(a, b web.FilterValue) int { return strings.Compare(a.Label, b.Label) })
}

// programmeCodes are every programme's code by id, for the tables.
func (h *handlers) programmeCodes(ctx context.Context) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	page, err := h.d.Programmes.List(ctx, programme.Filter{}, 1000)
	if err != nil {
		return out
	}
	for _, p := range page.Items {
		out[p.ID] = p.Code
	}
	return out
}

func studentStatus(v web.View, s student.Status) (string, c.Tone) {
	tone := c.Neutral
	switch s {
	case student.StatusActive:
		tone = c.Success
	case student.StatusDeferred:
		tone = c.Info
	case student.StatusSuspended:
		tone = c.Danger
	case student.StatusGraduated:
		tone = c.Info
	}
	return v.T("web.admin.students.status." + string(s)), tone
}

// ---------- one student ----------

type recordPage struct {
	P          student.Profile
	Programme  string
	R          student.Rights
	Requests   []student.StatusRequest
	Programmes []c.Option // for a transfer
	Request    *statusForm
	Notice     string
	Holds      *holdPanel // M17: the student's holds (holds.go); nil for those who don't read holds
	Fees       bool       // a link to the student's fees (Money), for who reads invoices
}

type statusForm struct {
	Kind, Reason, Effective, Until, ToProgramme, ToLevel string
	Errs                                                 map[string]string
	Alert                                                string
}

func (h *handlers) studentRecord(w http.ResponseWriter, r *http.Request) {
	h.renderRecord(w, r, http.StatusOK, nil)
}

func (h *handlers) renderRecord(w http.ResponseWriter, r *http.Request, status int, form *statusForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.record")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	prof, err := h.d.Students.GetProfile(ctx, id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := recordPage{P: prof, R: h.d.Students.RightsOn(ctx, id), Notice: noticeText(v, "students", r.URL.Query().Get("done"), "1")}
	p.Fees = h.d.Fees != nil && h.d.Fees.CanReadInvoices(ctx)
	if pr, err := h.d.Programmes.Get(ctx, prof.Student.ProgrammeID); err == nil {
		p.Programme = pr.Code + " · " + pr.NameEN
		if v.Locale == "fr" {
			p.Programme = pr.Code + " · " + pr.NameFR
		}
	}
	p.Requests, _ = h.d.Students.Requests(ctx, &id, "", 20)
	switch {
	case form != nil:
		p.Request = form
	case r.URL.Query().Get("request") == "1" && p.R.Request:
		p.Request = &statusForm{Effective: time.Now().Format(time.DateOnly), Errs: map[string]string{}}
	}
	if p.Request != nil {
		p.Programmes = h.programmeOptions(ctx, v)
	}
	p.Holds = h.holdsPanel(r, v, prof)
	web.Render(w, r, status, v, recordView(v, h.studentsShell(r, v, "students"), p))
}

func (h *handlers) programmeOptions(ctx context.Context, v web.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.admin.students.request.pick_programme")}}
	active := programme.StatusActive
	page, err := h.d.Programmes.List(ctx, programme.Filter{Status: &active}, 500)
	if err != nil {
		return out
	}
	for _, p := range page.Items {
		name := p.NameEN
		if v.Locale == "fr" {
			name = p.NameFR
		}
		out = append(out, c.Option{Value: p.ID.String(), Label: p.Code + " · " + name})
	}
	return out
}

// requestStatusChange enters a status change for a student (A-14): it goes to the Vice-Dean.
func (h *handlers) requestStatusChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.record")
	f := &statusForm{Kind: r.PostFormValue("kind"), Reason: strings.TrimSpace(r.PostFormValue("reason")), Effective: r.PostFormValue("effective"),
		Until: r.PostFormValue("until"), ToProgramme: r.PostFormValue("toProgramme"), ToLevel: r.PostFormValue("toLevel"), Errs: map[string]string{}}
	back := "/admin/students/" + id.String() + "?request=1"
	fail := func() {
		w.Header().Set("HX-Replace-Url", back)
		h.renderRecord(w, r, http.StatusUnprocessableEntity, f)
	}
	in := student.RequestInput{Kind: student.RequestKind(f.Kind), Reason: f.Reason}
	if t, err := time.Parse(time.DateOnly, f.Effective); err == nil {
		in.EffectiveOn = t
	} else {
		f.Errs["effectiveOn"] = v.T("web.admin.students.invalid.date")
		fail()
		return
	}
	if f.Until != "" {
		t, err := time.Parse(time.DateOnly, f.Until)
		if err != nil {
			f.Errs["untilOn"] = v.T("web.admin.students.invalid.date")
			fail()
			return
		}
		in.UntilOn = &t
	}
	if in.Kind == student.KindTransfer {
		if pid, err := uuid.Parse(f.ToProgramme); err == nil {
			in.ToProgrammeID = &pid
		}
		if n, err := strconv.Atoi(f.ToLevel); err == nil {
			in.ToLevel = &n
		}
	}
	if _, err := h.d.Students.RequestFor(ctx, id, in); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if fe := fieldErrors(v.Locale, err); fe != nil {
			for k, m := range fe {
				f.Errs[k] = m
			}
		} else {
			f.Alert = message(v.Locale, err)
		}
		fail()
		return
	}
	redirect(w, r, "/admin/students/"+id.String()+"?done=requested")
}

// studentFile opens a file on a student's record (a document, proof or evidence) through a
// short-lived link.
func (h *handlers) studentFile(w http.ResponseWriter, r *http.Request) {
	id, err1 := uuid.Parse(r.PathValue("id"))
	file, err2 := uuid.Parse(r.PathValue("file"))
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	to, _, err := h.d.Students.FileURL(r.Context(), id, file)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// ---------- status changes ----------

type requestsPage struct {
	Status    string // submitted, approved, returned, recorded, all
	Rows      []requestRow
	Decide    *requestDecision
	Notice    string
	Alert     string
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Table     web.Table
	Bulk      *c.BulkProps       // the Submitted tab for the Vice-Dean (approve, return, refuse), the Approved tab for the Registrar (record)
	Report    *c.BulkReportProps // what a bulk action just did
}

// ticks: the row has a tick box (the bar's actions apply to it).
func (p requestsPage) ticks(row requestRow) bool {
	if p.Bulk == nil {
		return false
	}
	switch row.Q.Status {
	case student.RequestSubmitted:
		return p.Status == string(student.RequestSubmitted) && row.R.Approve
	case student.RequestApproved:
		return p.Status == string(student.RequestApproved) && row.R.Record
	}
	return false
}

type requestRow struct {
	Q       student.StatusRequest
	Student *student.Profile
	R       student.Rights
}

type requestDecision struct {
	Row  requestRow
	Note string
	Errs map[string]string
}

func (h *handlers) statusRequests(w http.ResponseWriter, r *http.Request) {
	h.renderRequests(w, r, http.StatusOK, nil, "")
}

func (h *handlers) renderRequests(w http.ResponseWriter, r *http.Request, status int, failed *requestDecision, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.requests")
	q := r.URL.Query()
	t := listTable(r, "/admin/students/status-requests", "decide")
	p := requestsPage{Status: t.Get("status"), Notice: noticeText(v, "students", q.Get("done"), "1"), Alert: alert}
	switch student.RequestStatus(p.Status) {
	case student.RequestApproved, student.RequestReturned, student.RequestRecorded, student.RequestRejected, student.RequestCancelled:
	case "all":
	default:
		p.Status = string(student.RequestSubmitted)
	}
	f := student.RequestFilter{Status: student.RequestStatus(p.Status), Query: t.Get("q")}
	if p.Status == "all" {
		f.Status = ""
	}
	if k := student.RequestKind(t.Get("kind")); slices.Contains(requestKindList, k) {
		f.Kind = k
	}
	counts, err := h.d.Students.CountRequests(ctx, f.Query)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	total, byStatus, byKind := 0, map[student.RequestStatus]int{}, map[student.RequestKind]int{}
	for _, x := range counts {
		inStatus, inKind := f.Status == "" || x.Status == f.Status, f.Kind == "" || x.Kind == f.Kind
		if inStatus && inKind {
			total += x.N
		}
		if inKind {
			byStatus[x.Status] += x.N
			byStatus[""] += x.N
		}
		if inStatus {
			byKind[x.Kind] += x.N
		}
	}
	fitPage(&t, total)
	f.Offset = t.Offset()
	list, err := h.d.Students.ListRequests(ctx, f, t.Size)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Table = t
	tab := func(s student.RequestStatus, label, value string) c.Tab {
		return c.Tab{Label: label, Href: t.Href("status", value), Count: web.Number(v, byStatus[s]), Active: p.Status == string(s) || (s == "" && p.Status == "all")}
	}
	p.Tabs = []c.Tab{tab(student.RequestSubmitted, v.T("web.admin.students.request_status.submitted"), "")}
	for _, s := range []student.RequestStatus{student.RequestApproved, student.RequestReturned, student.RequestRecorded} {
		p.Tabs = append(p.Tabs, tab(s, v.T("web.admin.students.request_status."+string(s)), string(s)))
	}
	p.Tabs = append(p.Tabs, tab("", v.T("web.admin.students.tab.all"), "all"))
	p.Search = c.SearchProps{Action: t.Path, Value: f.Query, Placeholder: v.T("web.admin.students.search"), Hidden: t.Keep("q")}
	kinds := web.Filter{Key: "kind", Label: v.T("web.admin.window.col.request")}
	for _, k := range requestKindList {
		if byKind[k] > 0 || f.Kind == k {
			kinds.Options = append(kinds.Options, web.FilterValue{Value: string(k), Label: v.T("web.admin.students.kind." + string(k)), Count: byKind[k]})
		}
	}
	p.FilterBar = t.Filters(v, v.T(plural(total, "web.admin.students.requests_match_one", "web.admin.students.requests_match")), total, kinds)
	p.Pager = t.Pager(v, total, len(list))
	profiles := map[uuid.UUID]*student.Profile{}
	rights := map[uuid.UUID]student.Rights{}
	for _, x := range list {
		if _, ok := profiles[x.StudentID]; !ok {
			if pr, err := h.d.Students.GetProfile(ctx, x.StudentID); err == nil {
				profiles[x.StudentID] = &pr
			} else {
				profiles[x.StudentID] = nil
			}
			rights[x.StudentID] = h.d.Students.RightsOn(ctx, x.StudentID)
		}
		row := requestRow{Q: x, Student: profiles[x.StudentID], R: rights[x.StudentID]}
		p.Rows = append(p.Rows, row)
		if failed != nil && failed.Row.Q.ID == x.ID {
			failed.Row = row
			p.Decide = failed
		} else if failed == nil && q.Get("decide") == x.ID.String() && row.R.Approve && x.Status == student.RequestSubmitted {
			p.Decide = &requestDecision{Row: row, Errs: map[string]string{}}
		}
	}
	p.Report = web.BulkReportOf(r)
	p.requestsBulk(v)
	web.Render(w, r, status, v, requestsView(v, h.studentsShell(r, v, "status"), p))
}

// decideStatusRequest is the Vice-Dean's answer: approve, return or refuse (a note is needed
// for the last two).
func (h *handlers) decideStatusRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.requests")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	decision, note := r.PostFormValue("decision"), strings.TrimSpace(r.PostFormValue("note"))
	f := &requestDecision{Row: requestRow{Q: student.StatusRequest{ID: id}}, Note: note, Errs: map[string]string{}}
	fail := func(msg string) {
		f.Errs["note"] = msg
		w.Header().Set("HX-Replace-Url", backTo(r, "/admin/students/status-requests", "decide", id.String()))
		h.renderRequests(w, r, http.StatusUnprocessableEntity, f, "")
	}
	if decision != "approve" && note == "" {
		fail(v.T("web.admin.students.decide.note_required"))
		return
	}
	if _, err := h.d.Students.DecideRequest(ctx, id, version, decision, note); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		fail(message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/students/status-requests?done=decided")
}

// recordStatusRequest is the Registrar's last step: the record changes now.
func (h *handlers) recordStatusRequest(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	if _, err := h.d.Students.RecordRequest(r.Context(), id, version); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.admin.students.requests")
		r.URL.RawQuery = "status=approved"
		w.Header().Set("HX-Replace-Url", "/admin/students/status-requests?status=approved")
		h.renderRequests(w, r, http.StatusUnprocessableEntity, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/students/status-requests?status=recorded&done=recorded")
}

// requestsBulk is the bar: on the Submitted tab for whoever may decide one of its rows, on the
// Approved tab for whoever may record one.
func (p *requestsPage) requestsBulk(v web.View) {
	var actions []c.BulkAction
	for _, row := range p.Rows {
		switch {
		case p.Status == string(student.RequestSubmitted) && row.R.Approve:
			actions = []c.BulkAction{
				{Label: v.T("web.admin.students.decide.approve"), Value: "approve"},
				{Label: v.T("web.admin.students.decide.return"), Value: "return", Confirm: v.T("web.admin.students.bulk.request_return_body"),
					Reason: v.T("web.admin.students.decide.note"), Submit: v.T("web.admin.students.bulk.return_submit")},
				{Label: v.T("web.admin.students.decide.reject"), Value: "reject", Danger: true, Confirm: v.T("web.admin.students.bulk.request_refuse_body"),
					Reason: v.T("web.admin.students.decide.note"), Submit: v.T("web.admin.students.bulk.refuse_submit")},
			}
		case p.Status == string(student.RequestApproved) && row.R.Record:
			actions = []c.BulkAction{{Label: v.T("web.admin.students.record_it"), Value: "record", Confirm: v.T("web.admin.students.bulk.record_body"),
				Submit: v.T("web.admin.students.bulk.record_submit")}}
		}
		if actions != nil {
			p.Bulk = studentsBar(v, p.Table, "requests-bulk", actions)
			return
		}
	}
}

// bulkRequests approves, returns or refuses the requests ticked on the Submitted tab
// (Vice-Dean), or records those ticked on the Approved tab (Registrar), each with its own
// service call. The answer is the tab again, with what was done and what couldn't be, by student.
func (h *handlers) bulkRequests(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.requests")
	b := web.BulkOf(r, "/admin/students/status-requests")
	from := student.RequestSubmitted
	switch b.Do {
	case "approve", "return", "reject":
	case "record":
		from = student.RequestApproved
	default:
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	list, err := h.d.Students.ListRequests(ctx, student.RequestFilter{Status: from}, bulkLookup)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	students := map[uuid.UUID]uuid.UUID{}
	for _, x := range list {
		students[x.ID] = x.StudentID
	}
	names := h.studentNames(ctx)
	var run web.BulkRun
	for _, it := range b.Items {
		sid, ok := students[it.ID]
		if !ok {
			continue // not a request waiting for this step: ignored
		}
		name := names(sid)
		switch {
		case b.Do == "record":
			_, err = h.d.Students.RecordRequest(ctx, it.ID, it.Version)
		case b.Do != "approve" && b.Reason == "":
			run.Add(name, v.T("web.admin.students.decide.note_required"))
			continue
		default:
			_, err = h.d.Students.DecideRequest(ctx, it.ID, it.Version, b.Do, b.Reason)
		}
		run.Add(name, bulkWhy(v, err))
	}
	done := map[string]string{"approve": "web.admin.students.bulk.requests_approved", "return": "web.admin.students.bulk.requests_returned",
		"reject": "web.admin.students.bulk.requests_refused", "record": "web.admin.students.bulk.requests_recorded"}[b.Do]
	h.renderRequests(w, web.Replay(w, r, b, studentsReport(v, run, done)), http.StatusOK, nil, "")
}

// ---------- bulk actions on the queues ----------

// bulkLookup bounds the open queue a bulk action reads to know its rows by name.
const bulkLookup = 1000

// studentsBar is a queue's bulk bar; it posts to the queue's path + "/bulk".
func studentsBar(v web.View, t web.Table, form string, actions []c.BulkAction) *c.BulkProps {
	return &c.BulkProps{Form: form, Action: t.Path + "/bulk", Hidden: t.Bulk(v), Selected: v.T("web.table.selected"),
		ClearLabel: v.T("web.table.clear_selection"), Actions: actions}
}

// studentsReport is a queue's bulk report; done is the catalogue key of what worked (done +
// "_one" for one).
func studentsReport(v web.View, run web.BulkRun, done string) c.BulkReportProps {
	return run.Report(v, v.T(plural(run.OK, done+"_one", done)),
		v.T(plural(len(run.Failed), "web.admin.students.bulk.failed_one", "web.admin.students.bulk.failed")))
}

// studentNames names a student the way staff know them, "matricule · name" (each looked up once).
func (h *handlers) studentNames(ctx context.Context) func(uuid.UUID) string {
	seen := map[uuid.UUID]string{}
	return func(id uuid.UUID) string {
		if n, ok := seen[id]; ok {
			return n
		}
		n := id.String()
		if pr, err := h.d.Students.GetProfile(ctx, id); err == nil {
			n = pr.Student.Matricule + " · " + studentName(&pr)
		}
		seen[id] = n
		return n
	}
}

var requestKindList = []student.RequestKind{student.KindDefer, student.KindWithdraw, student.KindReturn, student.KindSuspend,
	student.KindReinstate, student.KindExclude, student.KindTransfer}

func requestStatus(v web.View, s student.RequestStatus) (string, c.Tone) {
	tone := c.Neutral
	switch s {
	case student.RequestSubmitted:
		tone = c.Warning
	case student.RequestApproved:
		tone = c.Info
	case student.RequestRecorded:
		tone = c.Success
	case student.RequestRejected:
		tone = c.Danger
	case student.RequestReturned:
		tone = c.Warning
	}
	return v.T("web.admin.students.request_status." + string(s)), tone
}

func studentName(p *student.Profile) string {
	if p == nil {
		return "—"
	}
	return p.Person.GivenNames + " " + p.Person.FamilyName
}

func studentMatricule(p *student.Profile) string {
	if p == nil {
		return ""
	}
	return p.Student.Matricule
}

// ---------- documents to review ----------

type documentsPage struct {
	Rows      []student.QueueItem
	Reject    *rejectForm
	Notice    string
	Alert     string
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Table     web.Table
	Bulk      *c.BulkProps       // accept or reject many at once (the queue is only what the caller may review)
	Report    *c.BulkReportProps // what a bulk action just did
}

// documentQueueLimit bounds the review queue: only documents waiting for review, in the
// caller's programmes, so it is loaded whole, then searched, filtered and paged here.
const documentQueueLimit = 1000

type rejectForm struct {
	Item   student.QueueItem
	Reason string
	Errs   map[string]string
}

func (h *handlers) documentQueue(w http.ResponseWriter, r *http.Request) {
	h.renderDocuments(w, r, http.StatusOK, nil, "")
}

func (h *handlers) renderDocuments(w http.ResponseWriter, r *http.Request, status int, failed *rejectForm, alert string) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.documents")
	q := r.URL.Query()
	t := listTable(r, "/admin/students/documents", "reject")
	all, err := h.d.Students.ReviewQueue(ctx, documentQueueLimit)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := documentsPage{Notice: noticeText(v, "students", q.Get("done"), "1"), Alert: alert}
	search, prog, doc := strings.ToLower(t.Get("q")), t.Get("programme"), t.Get("document")
	codes := h.programmeCodes(ctx)
	if id, err := uuid.Parse(prog); err != nil || codes[id] == "" {
		prog = ""
	}
	byProgramme, byDocument, docNames := map[string]int{}, map[string]int{}, map[string]string{}
	var list []student.QueueItem
	for _, x := range all {
		if search != "" && !strings.HasPrefix(strings.ToLower(x.Matricule), search) && !strings.Contains(strings.ToLower(x.Name), search) {
			continue
		}
		inProg, inDoc := prog == "" || x.ProgrammeID.String() == prog, doc == "" || x.RequirementCode == doc
		if inDoc {
			byProgramme[x.ProgrammeID.String()]++
		}
		if inProg {
			byDocument[x.RequirementCode]++
		}
		docNames[x.RequirementCode] = requirementName(v, x)
		if inProg && inDoc {
			list = append(list, x)
		}
	}
	programmes := web.Filter{Key: "programme", Label: v.T("web.admin.window.col.programme")}
	for id, code := range codes {
		if byProgramme[id.String()] > 0 || prog == id.String() {
			programmes.Options = append(programmes.Options, web.FilterValue{Value: id.String(), Label: code, Count: byProgramme[id.String()]})
		}
	}
	documents := web.Filter{Key: "document", Label: v.T("web.admin.students.col.document")}
	for code, name := range docNames {
		documents.Options = append(documents.Options, web.FilterValue{Value: code, Label: name, Count: byDocument[code]})
	}
	if _, ok := docNames[doc]; doc != "" && !ok {
		documents.Options = append(documents.Options, web.FilterValue{Value: doc, Label: doc})
	}
	sortOptions(&programmes)
	sortOptions(&documents)
	p.Rows = web.Slice(&t, list)
	p.Table = t
	p.Search = c.SearchProps{Action: t.Path, Value: t.Get("q"), Placeholder: v.T("web.admin.students.search"), Hidden: t.Keep("q")}
	p.FilterBar = t.Filters(v, v.T(plural(len(list), "web.admin.students.documents_match_one", "web.admin.students.documents_match")), len(list), programmes, documents)
	p.Pager = t.Pager(v, len(list), len(p.Rows))
	for _, x := range p.Rows {
		if failed != nil && failed.Item.ID == x.ID {
			failed.Item = x
			p.Reject = failed
		} else if failed == nil && q.Get("reject") == x.ID.String() {
			p.Reject = &rejectForm{Item: x, Errs: map[string]string{}}
		}
	}
	p.Report = web.BulkReportOf(r)
	p.documentsBulk(v)
	web.Render(w, r, status, v, documentsView(v, h.studentsShell(r, v, "documents"), p))
}

// documentsBulk is the bar: the queue holds only what the caller may review, so whoever sees a
// row may accept or reject it.
func (p *documentsPage) documentsBulk(v web.View) {
	if len(p.Rows) == 0 {
		return
	}
	p.Bulk = studentsBar(v, p.Table, "documents-bulk", []c.BulkAction{
		{Label: v.T("web.admin.students.review.accept"), Value: "accept"},
		{Label: v.T("web.admin.students.review.reject"), Value: "reject", Danger: true, Confirm: v.T("web.admin.students.bulk.reject_body"),
			Reason: v.T("web.table.reason"), Submit: v.T("web.admin.students.bulk.reject_submit")},
	})
}

// reviewDocument accepts a document, or rejects it with a reason the student reads.
func (h *handlers) reviewDocument(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.documents")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	accept := r.PostFormValue("decision") == "accept"
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	f := &rejectForm{Item: student.QueueItem{Submission: student.Submission{ID: id}}, Reason: reason, Errs: map[string]string{}}
	fail := func(msg string) {
		if accept {
			w.Header().Set("HX-Replace-Url", backTo(r, "/admin/students/documents", "", ""))
			h.renderDocuments(w, r, http.StatusUnprocessableEntity, nil, msg)
			return
		}
		f.Errs["reason"] = msg
		w.Header().Set("HX-Replace-Url", backTo(r, "/admin/students/documents", "reject", id.String()))
		h.renderDocuments(w, r, http.StatusUnprocessableEntity, f, "")
	}
	if !accept && reason == "" {
		fail(v.T("web.admin.students.review.reason_required"))
		return
	}
	if _, err := h.d.Students.ReviewDocument(r.Context(), id, version, accept, reason); err != nil {
		if denied(err) && errCode(err) != "student.own_document" {
			h.problem(w, r, err)
			return
		}
		fail(message(v.Locale, err))
		return
	}
	done := "rejected"
	if accept {
		done = "accepted"
	}
	redirect(w, r, "/admin/students/documents?done="+done)
}

// bulkDocuments accepts or rejects the documents ticked on the review queue, each with its own
// service call. The answer is the queue again, with what was done and what couldn't be, by
// student and document.
func (h *handlers) bulkDocuments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.documents")
	b := web.BulkOf(r, "/admin/students/documents")
	if b.Do != "accept" && b.Do != "reject" {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	queue, err := h.d.Students.ReviewQueue(ctx, documentQueueLimit)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	names := map[uuid.UUID]string{}
	for _, x := range queue {
		names[x.ID] = x.Matricule + " · " + x.Name + " · " + requirementName(v, x)
	}
	var run web.BulkRun
	for _, it := range b.Items {
		name, ok := names[it.ID]
		if !ok {
			continue // not waiting for the caller's review: ignored
		}
		switch {
		case b.Do == "accept":
			_, err = h.d.Students.ReviewDocument(ctx, it.ID, it.Version, true, "")
		case b.Reason == "":
			run.Add(name, v.T("web.admin.students.review.reason_required"))
			continue
		default:
			_, err = h.d.Students.ReviewDocument(ctx, it.ID, it.Version, false, b.Reason)
		}
		run.Add(name, bulkWhy(v, err))
	}
	done := "web.admin.students.bulk.accepted"
	if b.Do == "reject" {
		done = "web.admin.students.bulk.rejected"
	}
	h.renderDocuments(w, web.Replay(w, r, b, studentsReport(v, run, done)), http.StatusOK, nil, "")
}

func requirementName(v web.View, x student.QueueItem) string {
	if v.Locale == "fr" && x.NameFR != "" {
		return x.NameFR
	}
	return x.NameEN
}

// ---------- corrections ----------

type correctionsPage struct {
	Status    string
	Rows      []correctionRow
	Decide    *correctionDecision
	Decider   bool
	Notice    string
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Table     web.Table
	Bulk      *c.BulkProps       // the Submitted tab, for the Registrar: approve, refuse or ask for more on many at once
	Report    *c.BulkReportProps // what a bulk action just did
}

var correctionTabs = []student.CorrectionStatus{student.CorrectionSubmitted, student.CorrectionNeedsInfo, student.CorrectionApproved, student.CorrectionRejected}

type correctionRow struct {
	C       student.Correction
	Student *student.Profile
}

type correctionDecision struct {
	Row  correctionRow
	Note string
	Errs map[string]string
}

func (h *handlers) corrections(w http.ResponseWriter, r *http.Request) {
	h.renderCorrections(w, r, http.StatusOK, nil)
}

func (h *handlers) renderCorrections(w http.ResponseWriter, r *http.Request, status int, failed *correctionDecision) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.corrections")
	q := r.URL.Query()
	t := listTable(r, "/admin/students/corrections", "decide")
	p := correctionsPage{Status: t.Get("status"), Notice: noticeText(v, "students", q.Get("done"), "1"), Decider: h.d.Students.CanDecideCorrections(ctx)}
	if !slices.Contains(correctionTabs, student.CorrectionStatus(p.Status)) {
		p.Status = string(student.CorrectionSubmitted)
	}
	f := student.CorrectionFilter{Status: student.CorrectionStatus(p.Status), Query: t.Get("q")}
	if slices.Contains(student.CorrectionFields, t.Get("field")) {
		f.Field = t.Get("field")
	}
	counts, err := h.d.Students.CountCorrections(ctx, f.Query)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	total, byStatus, byField := 0, map[student.CorrectionStatus]int{}, map[string]int{}
	for _, x := range counts {
		inStatus, inField := x.Status == f.Status, f.Field == "" || x.Field == f.Field
		if inStatus && inField {
			total += x.N
		}
		if inField {
			byStatus[x.Status] += x.N
		}
		if inStatus {
			byField[x.Field] += x.N
		}
	}
	fitPage(&t, total)
	f.Offset = t.Offset()
	list, err := h.d.Students.ListCorrections(ctx, f, t.Size)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p.Table = t
	for i, s := range correctionTabs {
		value := string(s)
		if i == 0 {
			value = "" // the default tab
		}
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.admin.students.correction_status." + string(s)), Href: t.Href("status", value),
			Count: web.Number(v, byStatus[s]), Active: p.Status == string(s)})
	}
	p.Search = c.SearchProps{Action: t.Path, Value: f.Query, Placeholder: v.T("web.admin.students.search"), Hidden: t.Keep("q")}
	fields := web.Filter{Key: "field", Label: v.T("web.admin.students.col.field")}
	for _, k := range student.CorrectionFields {
		if byField[k] > 0 || f.Field == k {
			fields.Options = append(fields.Options, web.FilterValue{Value: k, Label: v.T("web.admin.students.field." + k), Count: byField[k]})
		}
	}
	sortOptions(&fields)
	p.FilterBar = t.Filters(v, v.T(plural(total, "web.admin.students.corrections_match_one", "web.admin.students.corrections_match")), total, fields)
	p.Pager = t.Pager(v, total, len(list))
	profiles := map[uuid.UUID]*student.Profile{}
	for _, x := range list {
		if _, ok := profiles[x.StudentID]; !ok {
			if pr, err := h.d.Students.GetProfile(ctx, x.StudentID); err == nil {
				profiles[x.StudentID] = &pr
			} else {
				profiles[x.StudentID] = nil
			}
		}
		row := correctionRow{C: x, Student: profiles[x.StudentID]}
		p.Rows = append(p.Rows, row)
		if failed != nil && failed.Row.C.ID == x.ID {
			failed.Row = row
			p.Decide = failed
		} else if failed == nil && q.Get("decide") == x.ID.String() && p.Decider && x.Status == student.CorrectionSubmitted {
			p.Decide = &correctionDecision{Row: row, Errs: map[string]string{}}
		}
	}
	p.Report = web.BulkReportOf(r)
	p.correctionsBulk(v)
	web.Render(w, r, status, v, correctionsView(v, h.studentsShell(r, v, "corrections"), p))
}

// correctionsBulk is the bar: the Submitted tab, for whoever decides corrections.
func (p *correctionsPage) correctionsBulk(v web.View) {
	if !p.Decider || p.Status != string(student.CorrectionSubmitted) || len(p.Rows) == 0 {
		return
	}
	p.Bulk = studentsBar(v, p.Table, "corrections-bulk", []c.BulkAction{
		{Label: v.T("web.admin.students.decide.approve"), Value: "approve"},
		{Label: v.T("web.admin.students.decide.ask"), Value: "ask", Confirm: v.T("web.admin.students.bulk.correction_ask_body"),
			Reason: v.T("web.admin.students.decide.note"), Submit: v.T("web.admin.students.decide.ask")},
		{Label: v.T("web.admin.students.decide.reject"), Value: "reject", Danger: true, Confirm: v.T("web.admin.students.bulk.correction_refuse_body"),
			Reason: v.T("web.admin.students.decide.note"), Submit: v.T("web.admin.students.bulk.refuse_submit")},
	})
}

// decideCorrection is the Registrar's answer: approve (the record changes), reject, or ask for
// more (both with a note).
func (h *handlers) decideCorrection(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.students.corrections")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	decision, note := r.PostFormValue("decision"), strings.TrimSpace(r.PostFormValue("note"))
	f := &correctionDecision{Row: correctionRow{C: student.Correction{ID: id}}, Note: note, Errs: map[string]string{}}
	fail := func(msg string) {
		f.Errs["note"] = msg
		w.Header().Set("HX-Replace-Url", backTo(r, "/admin/students/corrections", "decide", id.String()))
		h.renderCorrections(w, r, http.StatusUnprocessableEntity, f)
	}
	if decision != "approve" && note == "" {
		fail(v.T("web.admin.students.decide.note_required"))
		return
	}
	if _, err := h.d.Students.DecideCorrection(r.Context(), id, version, decision, note); err != nil {
		if denied(err) && errCode(err) != "student.own_correction" {
			h.problem(w, r, err)
			return
		}
		fail(message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/students/corrections?done=decided")
}

// bulkCorrections approves, refuses or asks for more on the corrections ticked on the Submitted
// tab, each with its own service call. The answer is the tab again, with what was done and what
// couldn't be, by student and field.
func (h *handlers) bulkCorrections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.students.corrections")
	b := web.BulkOf(r, "/admin/students/corrections")
	if b.Do != "approve" && b.Do != "reject" && b.Do != "ask" {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	list, err := h.d.Students.ListCorrections(ctx, student.CorrectionFilter{Status: student.CorrectionSubmitted}, bulkLookup)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	waiting := map[uuid.UUID]student.Correction{}
	for _, x := range list {
		waiting[x.ID] = x
	}
	names := h.studentNames(ctx)
	var run web.BulkRun
	for _, it := range b.Items {
		x, ok := waiting[it.ID]
		if !ok {
			continue // not a correction waiting for a decision: ignored
		}
		name := names(x.StudentID) + " · " + v.T("web.admin.students.field."+x.Field)
		if b.Do != "approve" && b.Reason == "" {
			run.Add(name, v.T("web.admin.students.decide.note_required"))
			continue
		}
		_, err = h.d.Students.DecideCorrection(ctx, it.ID, it.Version, b.Do, b.Reason)
		run.Add(name, bulkWhy(v, err))
	}
	done := map[string]string{"approve": "web.admin.students.bulk.corrections_approved", "ask": "web.admin.students.bulk.corrections_asked",
		"reject": "web.admin.students.bulk.corrections_refused"}[b.Do]
	h.renderCorrections(w, web.Replay(w, r, b, studentsReport(v, run, done)), http.StatusOK, nil)
}

func correctionStatus(v web.View, s student.CorrectionStatus) (string, c.Tone) {
	tone := c.Warning
	switch s {
	case student.CorrectionApproved:
		tone = c.Success
	case student.CorrectionRejected:
		tone = c.Danger
	case student.CorrectionNeedsInfo:
		tone = c.Info
	}
	return v.T("web.admin.students.correction_status." + string(s)), tone
}

func requestKinds(v web.View) []c.Option {
	out := []c.Option{}
	for _, k := range requestKindList {
		out = append(out, c.Option{Value: string(k), Label: v.T("web.admin.students.kind." + string(k))})
	}
	return out
}

func dateOf(v web.View, t *time.Time) string {
	if t == nil {
		return "—"
	}
	return shortDate(v, *t)
}

func intOr(p *int) string {
	if p == nil {
		return "—"
	}
	return strconv.Itoa(*p)
}
