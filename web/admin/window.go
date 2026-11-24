package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/lifecycle/registration"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
)

// Students → Semester → Registration (A-17, Paper P4-17): the registration window's progress
// board by programme and level, who hasn't registered and what blocks them, and the exceptions
// queue, where the Registrar lets a student register late (with a last day) and the HOD raises a
// student's credit maximum. Rights are the service's: registration.monitor to follow,
// registration.late.decide and registration.credit.decide to decide.

type windowPage struct {
	Sem       semesterPick
	Board     registration.Board
	Faculties map[uuid.UUID]string // faculty codes
	Pending   int
}

func (h *handlers) windowBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.title")
	p := windowPage{Sem: h.semesters(ctx, r.URL.Query().Get("semester")), Faculties: map[uuid.UUID]string{}}
	if !h.d.Registration.CanFollowWindow(ctx) {
		h.problem(w, r, forbidden())
		return
	}
	if p.Sem.Sel != nil {
		b, err := h.d.Registration.Progress(ctx, p.Sem.Sel.ID)
		if err != nil && !denied(err) {
			h.problem(w, r, err)
			return
		}
		p.Board = b
		for _, n := range b.Pending {
			p.Pending += n
		}
	}
	if s, err := h.d.Units.Structure(ctx, false); err == nil {
		for _, f := range s.Faculties {
			p.Faculties[f.ID] = f.Code
		}
	}
	web.Render(w, r, http.StatusOK, v, windowView(v, h.studentsShell(r, v, "registration"), p))
}

// ---------- who hasn't registered ----------

// notRegisteredPage is a programme's students who haven't registered (Paper "09 Tables"): tabs by
// state, search, a level filter and the pager. It can be a whole programme, so it is filtered,
// counted and paged in the query (Registration.NotRegisteredPage).
type notRegisteredPage struct {
	Sem       semesterPick
	Programme string
	Code      string
	Level     int
	Rows      []registration.NotRegisteredRow
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Filtered  bool // a state, level or search is applied
}

func (h *handlers) notRegistered(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.not_registered")
	t := termTable(r)
	prog, err := uuid.Parse(t.Get("programme"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p := notRegisteredPage{Sem: h.semesters(ctx, t.Get("semester")), Programme: prog.String()}
	level := termLevel(t)
	if level != nil {
		p.Level = *level
	}
	state := t.Get("state")
	if state != registration.StateStarted && state != registration.StateNotStarted {
		state = ""
	}
	if pr, err := h.d.Programmes.Get(ctx, prog); err == nil {
		p.Code = pr.Code
	}
	list := registration.NotRegisteredList{States: map[string]int{}, Levels: map[int]int{}}
	if p.Sem.Sel != nil {
		t.Query.Set("semester", p.Sem.ID())
		q := registration.NotRegisteredQuery{Semester: p.Sem.Sel.ID, Programme: prog, Level: level, State: state, Q: t.Get("q"),
			Offset: t.Offset(), Limit: t.Size}
		if list, err = h.d.Registration.NotRegisteredPage(ctx, q); err != nil {
			h.problem(w, r, err)
			return
		}
		if last := termLastPage(t, list.Total); t.Page > last { // past the end: the last page
			t.Page = last
			q.Offset = t.Offset()
			if list, err = h.d.Registration.NotRegisteredPage(ctx, q); err != nil {
				h.problem(w, r, err)
				return
			}
		}
	}
	p.buildTable(v, t, state, list)
	web.Render(w, r, http.StatusOK, v, notRegisteredView(v, h.studentsShell(r, v, "registration"), p))
}

// buildTable is the list's tabs, search, level filter and pager, from the page the service cut.
func (p *notRegisteredPage) buildTable(v web.View, t web.Table, state string, list registration.NotRegisteredList) {
	p.Rows, p.Filtered = list.Rows, state != "" || termLevel(t) != nil || t.Get("q") != ""
	p.Tabs = nil
	for _, s := range []struct{ value, key string }{{"", "all"}, {registration.StateStarted, "draft"}, {registration.StateNotStarted, "not_started"}} {
		tb := termTab(t, "state", s.value, v.T("web.admin.window.state."+s.key), list.States[s.value])
		tb.Active = state == s.value
		p.Tabs = append(p.Tabs, tb)
	}
	p.Search = termSearch(t, v.T("web.admin.window.search_students"))
	p.FilterBar = t.Filters(v, v.T(plural(list.Total, "web.admin.window.match_student", "web.admin.window.match_students")), list.Total,
		termLevelFilter(v, t, list.Levels))
	p.Pager = t.Pager(v, list.Total, len(list.Rows))
}

// gateText is what blocks a student, in the page's language.
func gateText(v web.View, reason string) string {
	if s := v.T(reason); s != reason {
		return s
	}
	return reason
}

// ---------- the exceptions queue ----------

type exceptionsPage struct {
	Sem       semesterPick
	Status    string // pending, approved, refused
	T         web.Table
	Rows      []exceptionRow // this page
	Pending   int
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Filtered  bool // a kind, level or search is applied
	Decide    *decideForm
	Notice    string
	Bulk      *c.BulkProps       // approve or refuse the ticked requests the caller decides; nil: no tick boxes
	Report    *c.BulkReportProps // what the last bulk decision did
	Until     string             // the bulk approval's last day for late registrations (a week from today)
}

type exceptionRow struct {
	E      registration.ExceptionView
	Decide bool // the caller decides it
}

type decideForm struct {
	E     registration.ExceptionView
	Until string
	Note  string
	Errs  map[string]string
	Alert string
}

func (h *handlers) exceptions(w http.ResponseWriter, r *http.Request) {
	h.renderExceptions(w, r, http.StatusOK, nil)
}

// renderExceptions is the queue (Paper "09 Tables"): tabs by status, search, filters by kind and
// level, and the pager. A semester's requests are few, so they are loaded whole and paged here.
func (h *handlers) renderExceptions(w http.ResponseWriter, r *http.Request, status int, failed *decideForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.exceptions")
	t := termTable(r, "decide")
	q := r.URL.Query()
	p := exceptionsPage{Sem: h.semesters(ctx, t.Get("semester")), Status: t.Get("status"),
		Notice: noticeText(v, "window", q.Get("done"), "1")}
	if p.Status != "approved" && p.Status != "refused" {
		p.Status = "pending"
	}
	byStatus := map[string][]exceptionRow{}
	if p.Sem.Sel != nil {
		t.Query.Set("semester", p.Sem.ID())
		for _, st := range []registration.ExceptionStatus{registration.ExceptionPending, registration.ExceptionApproved, registration.ExceptionRefused} {
			list, err := h.d.Registration.ListExceptions(ctx, registration.ExceptionFilter{SemesterID: p.Sem.Sel.ID, Status: &st})
			if err != nil {
				h.problem(w, r, err)
				return
			}
			for _, e := range list {
				row := exceptionRow{E: e, Decide: e.Status == registration.ExceptionPending && h.d.Registration.CanDecideException(ctx, e.Kind, e.DepartmentID)}
				byStatus[string(st)] = append(byStatus[string(st)], row)
			}
		}
	}
	for _, row := range byStatus[p.Status] {
		e := row.E
		if row.Decide && failed == nil && q.Get("decide") == e.ID.String() {
			p.Decide = &decideForm{E: e, Errs: map[string]string{}}
			if e.Kind == registration.ExceptionLate {
				p.Decide.Until = time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
			}
		}
		if failed != nil && failed.E.ID == e.ID {
			failed.E = e
			p.Decide = failed
		}
	}
	p.Until = time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
	p.Report = web.BulkReportOf(r)
	p.buildTable(v, t, byStatus)
	web.Render(w, r, status, v, exceptionsView(v, h.studentsShell(r, v, "registration"), p))
}

// buildTable filters the queue (status tab, search, kind, level), counts what each tab and
// filter would show, and cuts the page.
func (p *exceptionsPage) buildTable(v web.View, t web.Table, byStatus map[string][]exceptionRow) {
	p.Pending = len(byStatus["pending"])
	kind, search, level := t.Get("kind"), t.Get("q"), termLevel(t)
	tabs, kinds, levels := map[string]int{}, map[string]int{}, map[int]int{}
	var rows []exceptionRow
	for status, list := range byStatus {
		for _, row := range list {
			e := row.E
			if search != "" && !matches(search, e.Student.Name, e.Student.Matricule, e.Reason) {
				continue
			}
			inTab := status == p.Status
			ofKind := kind == "" || string(e.Kind) == kind
			atLevel := level == nil || e.Student.Level == *level
			if ofKind && atLevel {
				tabs[status]++
			}
			if inTab && atLevel {
				kinds[string(e.Kind)]++
			}
			if inTab && ofKind {
				levels[e.Student.Level]++
			}
			if inTab && ofKind && atLevel {
				rows = append(rows, row)
			}
		}
	}
	p.Filtered = kind != "" || level != nil || search != ""
	p.Tabs = nil
	for _, s := range []string{"pending", "approved", "refused"} {
		value := s
		if s == "pending" {
			value = ""
		}
		tb := termTab(t, "status", value, v.T("web.admin.window.status."+s), tabs[s])
		tb.Active = p.Status == s
		p.Tabs = append(p.Tabs, tb)
	}
	p.Search = termSearch(t, v.T("web.admin.window.search_requests"))
	kindFilter := web.Filter{Key: "kind", Label: v.T("web.admin.window.col.request"), Options: []web.FilterValue{
		{Value: "late", Label: v.T("web.admin.window.kind.late"), Count: kinds["late"]},
		{Value: "over_credit", Label: v.T("web.admin.window.kind.over_credit"), Count: kinds["over_credit"]},
	}}
	p.FilterBar = t.Filters(v, v.T(plural(len(rows), "web.admin.window.match_request", "web.admin.window.match_requests")), len(rows),
		kindFilter, termLevelFilter(v, t, levels))
	p.Rows = web.Slice(&t, rows)
	p.Pager = t.Pager(v, len(rows), len(p.Rows))
	p.T = t
	p.bulkBar(v)
}

// bulkBar is the bar over the ticked pending requests the caller decides (the Registrar late
// registrations, the HOD credit maximums): approve, with one last day for every late one ticked,
// or refuse with one note the students read.
func (p *exceptionsPage) bulkBar(v web.View) {
	p.Bulk = nil
	decide, late := false, false
	for _, row := range p.Rows {
		if row.Decide {
			decide = true
			late = late || row.E.Kind == registration.ExceptionLate
		}
	}
	if p.Status != "pending" || !decide {
		return
	}
	approve := c.BulkAction{Label: v.T("web.admin.window.decide.approve"), Value: "approve",
		Confirm: v.T("web.admin.window.bulk.approve_body"), Submit: v.T("web.admin.window.bulk.approve_submit")}
	if late {
		approve.Field = bulkUntil(v, p.Until)
	}
	p.Bulk = &c.BulkProps{Form: "exceptions-bulk", Action: "/admin/registration/exceptions/bulk", Hidden: termBulk(v, p.T, "done"),
		Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"), Actions: []c.BulkAction{approve,
			{Label: v.T("web.admin.window.decide.refuse"), Value: "refuse", Danger: true, Confirm: v.T("web.admin.window.bulk.refuse_body"),
				Reason: v.T("web.admin.window.decide.note"), Submit: v.T("web.admin.window.bulk.refuse_submit")}}}
}

// errUntilRequired is a bulk approval of a late registration posted without a valid last day.
var errUntilRequired = errors.New("last day required")

// bulkExceptions approves or refuses the requests ticked in the queue, each with its own service
// call (the same rights, rules, audit and version check as one at a time). A late registration
// approved in bulk gets the one last day typed in the bar; a refusal needs the note. The answer
// is the queue again, with what was decided and each request that wasn't, by student.
func (h *handlers) bulkExceptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.admin.window.exceptions")
	b := web.BulkOf(r, "/admin/registration/exceptions")
	back, err := url.Parse(b.Back)
	if err != nil {
		http.Redirect(w, r, "/admin/registration/exceptions", http.StatusSeeOther)
		return
	}
	sem, err := uuid.Parse(back.Query().Get("semester"))
	if (b.Do != "approve" && b.Do != "refuse") || err != nil {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	list, err := h.d.Registration.ListExceptions(ctx, registration.ExceptionFilter{SemesterID: sem})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	byID := map[uuid.UUID]registration.ExceptionView{}
	for _, e := range list {
		byID[e.ID] = e
	}
	var until *time.Time
	if d, err := time.Parse(time.DateOnly, strings.TrimSpace(r.PostFormValue("until"))); err == nil {
		until = &d
	}
	var run web.BulkRun
	for _, it := range b.Items {
		e, ok := byID[it.ID]
		if !ok {
			continue // not a request of this semester: ignored
		}
		in := registration.DecideInput{Approve: b.Do == "approve", Note: b.Reason}
		switch {
		case !in.Approve && b.Reason == "":
			err = errReasonRequired
		case in.Approve && e.Kind == registration.ExceptionLate && until == nil:
			err = errUntilRequired
		default:
			if in.Approve && e.Kind == registration.ExceptionLate {
				in.UntilOn = until
			}
			_, err = h.d.Registration.DecideException(ctx, e.ID, it.Version, in)
		}
		run.Add(e.Student.Matricule+" · "+e.Student.Name, exceptionWhy(v, err))
	}
	failed := v.T(plural(len(run.Failed), "web.structure.bulk.failed_one", "web.structure.bulk.failed"))
	report := run.Report(v, v.T(plural(run.OK, "web.structure.bulk.approved_one", "web.structure.bulk.approved")), failed)
	if b.Do == "refuse" {
		report = run.Report(v, v.T(plural(run.OK, "web.structure.bulk.refused_one", "web.structure.bulk.refused")), failed)
	}
	h.renderExceptions(w, web.Replay(w, r, b, report), http.StatusOK, nil)
}

// exceptionWhy is bulkWhy for a decision: a missing note or last day, or a date the service
// refuses, in the decision dialog's words.
func exceptionWhy(v web.View, err error) string {
	switch {
	case errors.Is(err, errReasonRequired):
		return v.T("web.admin.window.decide.note_required")
	case errors.Is(err, errUntilRequired):
		return v.T("web.admin.window.bulk.until_required")
	case errors.Is(err, registration.ErrExceptionStale):
		return v.T("web.table.changed")
	}
	if fe := fieldErrors(v.Locale, err); fe["untilOn"] != "" {
		return v.T("web.admin.window.bulk.until_past")
	}
	return bulkWhy(v, err)
}

// decideExceptionPost is the decider's answer: approve (a late registration needs its last day)
// or refuse with a note the student reads.
func (h *handlers) decideExceptionPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.admin.window.exceptions")
	sem := r.PostFormValue("semester")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	f := &decideForm{E: registration.ExceptionView{Exception: registration.Exception{ID: id}}, Until: r.PostFormValue("until"),
		Note: strings.TrimSpace(r.PostFormValue("note")), Errs: map[string]string{}}
	in := registration.DecideInput{Approve: r.PostFormValue("decision") == "approve", Note: f.Note}
	back := withQuery("/admin/registration/exceptions", "semester", sem, "decide", id.String())
	fail := func() {
		r.URL.RawQuery = url.Values{"semester": {sem}}.Encode()
		w.Header().Set("HX-Replace-Url", back)
		h.renderExceptions(w, r, http.StatusUnprocessableEntity, f)
	}
	if in.Approve && f.Until != "" {
		t, err := time.Parse(time.DateOnly, f.Until)
		if err != nil {
			f.Errs["untilOn"] = v.T("web.admin.window.decide.until_invalid")
			fail()
			return
		}
		in.UntilOn = &t
	}
	if !in.Approve && f.Note == "" {
		f.Errs["note"] = v.T("web.admin.window.decide.note_required")
		fail()
		return
	}
	if _, err := h.d.Registration.DecideException(ctx, id, version, in); err != nil {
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
	redirect(w, r, withQuery("/admin/registration/exceptions", "semester", sem, "done", "decided"))
}

// ---------- shown on the pages ----------

// phaseText is where the window stands: Open, Closed, Add/drop open …
func phaseText(v web.View, ph registration.Phase) (string, c.Tone) {
	switch ph {
	case registration.PhaseRegistration, registration.PhaseAddDrop:
		return v.T("web.admin.window.phase." + string(ph)), c.Success
	case registration.PhaseNotYet, registration.PhaseBetween:
		return v.T("web.admin.window.phase." + string(ph)), c.Info
	}
	return v.T("web.admin.window.phase.closed"), c.Neutral
}

func pct(n, of int) int {
	if of == 0 {
		return 0
	}
	return n * 100 / of
}

func windowFigures(v web.View, p windowPage) []c.Figure {
	t := p.Board.Totals
	return []c.Figure{
		{Label: v.T("web.admin.window.fig.registered"), Value: strconv.Itoa(pct(t.Registered, t.Enrolled)) + "%",
			Unit: strconvReplace(v.T("web.admin.window.fig.of"), "{k}", strconv.Itoa(t.Registered), "{n}", strconv.Itoa(t.Enrolled)),
			Bars: []c.Bar{{Percent: pct(t.Registered, t.Enrolled)}, {Percent: pct(t.Draft, t.Enrolled), Light: true}}},
		{Label: v.T("web.admin.window.fig.draft"), Value: strconv.Itoa(t.Draft), Note: v.T("web.admin.window.fig.draft_note")},
		{Label: v.T("web.admin.window.fig.not_started"), Value: strconv.Itoa(t.NotStarted), NoteTone: warnIf(t.NotStarted > 0),
			Note: v.T("web.admin.window.fig.not_started_note")},
		{Label: v.T("web.admin.window.fig.pending"), Value: strconv.Itoa(p.Pending), NoteTone: warnIf(p.Pending > 0),
			Note: strconvReplace(v.T("web.admin.window.fig.pending_note"), "{late}", strconv.Itoa(p.Board.Pending[registration.ExceptionLate]),
				"{credit}", strconv.Itoa(p.Board.Pending[registration.ExceptionOverCredit]))},
	}
}

func warnIf(b bool) c.Tone {
	if b {
		return c.Warning
	}
	return ""
}

func levelText(v web.View, level int) string {
	return strconvReplace(v.T("web.admin.window.level"), "{n}", strconv.Itoa(level))
}

func exceptionKindText(v web.View, e registration.Exception) string {
	if e.Kind == registration.ExceptionOverCredit && e.Credits != nil {
		return count(v.T("web.admin.window.kind.over_credit_n"), *e.Credits)
	}
	return v.T("web.admin.window.kind." + string(e.Kind))
}

func exceptionStatus(v web.View, e registration.Exception) (string, c.Tone) {
	switch e.Status {
	case registration.ExceptionApproved:
		return v.T("web.admin.window.status.approved"), c.Success
	case registration.ExceptionRefused:
		return v.T("web.admin.window.status.refused"), c.Danger
	}
	return v.T("web.admin.window.status.pending"), c.Warning
}

func boardBack(p semesterPick) string { return withQuery("/admin/registration", "semester", p.ID()) }

// forbidden is the 403 for a page whose service has no list to refuse with.
func forbidden() error { return apperr.Forbidden() }
