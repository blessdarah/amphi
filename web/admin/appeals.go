package admin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Academics → Results → Appeals (M15, A-21, Paper P5-21 grade appeals): the queue, filing a
// student's appeal (the Registry), the case page where the Registry sends it to the Dean or
// declines it, the Dean asks a blind second marker, upholds or changes the grade, and the second
// marker re-marks the exam; and the log of grades changed after publication.

// Appeals is what the pages need of grade appeals (results.Service).
type Appeals interface {
	Appeals(ctx context.Context, q results.AppealQuery) ([]results.AppealView, error)
	GetAppeal(ctx context.Context, id uuid.UUID) (results.AppealView, error)
	Appealable(ctx context.Context, student uuid.UUID) ([]results.AppealableCourse, error)
	File(ctx context.Context, in results.FileAppeal) (results.AppealView, error)
	Send(ctx context.Context, id uuid.UUID, version int) (results.AppealView, error)
	Decline(ctx context.Context, id uuid.UUID, version int, reason string) (results.AppealView, error)
	Assign(ctx context.Context, id uuid.UUID, version int, in results.AssignMarker) (results.AppealView, error)
	Mark(ctx context.Context, id uuid.UUID, version int, exam int) (results.AppealView, error)
	Uphold(ctx context.Context, id uuid.UUID, version int, reason string) (results.AppealView, error)
	Change(ctx context.Context, id uuid.UUID, version int, total int, reason string) (results.AppealView, error)
	GradeChanges(ctx context.Context, semester uuid.UUID) ([]results.GradeChangeView, error)
	FindStaff(ctx context.Context, faculty uuid.UUID, query string, limit int) ([]results.Person, error)
}

const appealsPath = "/admin/appeals"

// ---------- the queue ----------

type appealsQueue struct {
	Queue    string // open, decided
	Rows     []results.AppealView
	Tabs     []c.Tab
	ViewTabs []c.Tab
	File     *fileForm
	Flash    string
}

// fileForm is the File appeal drawer: the student found and chosen, their courses, the reason.
type fileForm struct {
	Q        string
	Found    []transcript.Student
	Searched bool
	Student  string
	Name     string
	Courses  []results.AppealableCourse
	Offering string
	Reason   string
	Errs     map[string]string
	Alert    string
}

func (h *handlers) appealsQueue(w http.ResponseWriter, r *http.Request) {
	h.renderAppeals(w, r, http.StatusOK, nil)
}

func (h *handlers) renderAppeals(w http.ResponseWriter, r *http.Request, status int, form *fileForm) {
	if h.d.Appeals == nil {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.appeals.title")
	q := r.URL.Query()
	p := appealsQueue{Queue: q.Get("queue")}
	if p.Queue != "decided" {
		p.Queue = "open"
	}
	// Each queue is its own query, filtered before the limit: newer decided appeals never push an
	// older open one off the page (review on PR #5).
	counts := map[string]int{}
	for _, qu := range []string{"open", "decided"} {
		open := qu == "open"
		list, err := h.d.Appeals.Appeals(r.Context(), results.AppealQuery{Open: &open})
		if err != nil {
			h.problem(w, r, err)
			return
		}
		counts[qu] = len(list)
		if qu == p.Queue {
			p.Rows = list
		}
	}
	for _, qu := range []string{"open", "decided"} {
		count := itoa(counts[qu])
		if counts[qu] >= results.AppealsLimit {
			count += "+"
		}
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.appeals.queue." + qu), Href: appealsPath + "?queue=" + qu, Count: count, Active: p.Queue == qu})
	}
	p.ViewTabs = h.resultsTabs(v, "appeals", "")
	switch {
	case form != nil:
		p.File = form
	case q.Get("new") == "1":
		p.File = &fileForm{Errs: map[string]string{}}
	}
	if done := q.Get("done"); done == "declined" {
		p.Flash = v.T("web.appeals.flash.declined")
	}
	web.Render(w, r, status, v, appealsView(v, h.academicsShell(r, v, "results"), p))
}

// fileAppeal reads the File appeal drawer: find a student, pick them (their appealable courses
// show), then file.
func (h *handlers) fileAppeal(w http.ResponseWriter, r *http.Request) {
	if h.d.Appeals == nil {
		web.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.appeals.title")
	vals := r.PostForm
	f := &fileForm{Q: strings.TrimSpace(vals.Get("q")), Student: vals.Get("student"), Name: vals.Get("name"), Offering: vals.Get("offering"),
		Reason: strings.TrimSpace(vals.Get("reason")), Errs: map[string]string{}}
	w.Header().Set("HX-Replace-Url", appealsPath+"?new=1")
	do := vals.Get("do")
	if vals.Has("pick") {
		do = "pick"
	}
	switch do {
	case "search":
		f.Searched, f.Student, f.Name = true, "", ""
		if f.Q != "" && h.d.Transcripts != nil {
			found, err := h.d.Transcripts.FindStudents(ctx, f.Q, 8)
			if err != nil {
				h.problem(w, r, err)
				return
			}
			f.Found = found
		}
		h.renderAppeals(w, r, http.StatusOK, f)
		return
	case "pick":
		for _, s := range strings.Split(vals.Get("pick"), "|") { // id|name
			if f.Student == "" {
				f.Student = s
			} else {
				f.Name = s
			}
		}
	}
	student, err := uuid.Parse(f.Student)
	if err != nil {
		f.Errs["student"] = v.T("web.transcripts.new.student_required")
		h.renderAppeals(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	if f.Courses, err = h.d.Appeals.Appealable(ctx, student); err != nil {
		h.problem(w, r, err)
		return
	}
	if do == "pick" {
		h.renderAppeals(w, r, http.StatusOK, f)
		return
	}
	offering, err := uuid.Parse(f.Offering)
	if err != nil {
		f.Errs["offering"] = v.T("web.appeals.file.course_required")
	}
	if f.Reason == "" {
		f.Errs["reason"] = v.T("appeals.reason_required")
	}
	if len(f.Errs) == 0 {
		a, err := h.d.Appeals.File(ctx, results.FileAppeal{Student: student, Offering: offering, Reason: f.Reason})
		if err == nil {
			redirect(w, r, appealsPath+"/"+a.ID.String()+"?done=filed")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Alert = message(v.Locale, err)
	}
	h.renderAppeals(w, r, http.StatusUnprocessableEntity, f)
}

// ---------- one appeal ----------

type appealPage struct {
	A      results.AppealView
	Dialog string // send, decline, assign
	Assign *markerForm
	Decide verdictForm
	Mark   markForm
	Reason string // decline
	Err    string // decline
	Flash  string
	Alert  string
	Steps  []appealStep
}

type markerForm struct {
	Q        string
	Found    []results.Person
	Searched bool
	Marker   string
	MarkBy   string
	Blind    bool
	Note     string
	Errs     map[string]string
}

type verdictForm struct {
	Choice, Total, Reason string
	Errs                  map[string]string
}

type markForm struct {
	Exam, Err string
}

// appealStep is one line of the case's trail (P5-21 audit trail).
type appealStep struct {
	Key  string // filed, sent, assigned, marked, decided
	Who  string
	When *time.Time
	Note string
}

func (h *handlers) appealID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Appeals == nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) appealCase(w http.ResponseWriter, r *http.Request) {
	h.renderAppeal(w, r, http.StatusOK, appealPage{})
}

func (h *handlers) renderAppeal(w http.ResponseWriter, r *http.Request, status int, p appealPage) {
	id, ok := h.appealID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.appeals.title")
	a, err := h.d.Appeals.GetAppeal(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	p.A = a
	q := r.URL.Query()
	if p.Dialog == "" {
		switch dl := q.Get("dialog"); {
		case dl == "decline" && a.Rights.Decline:
			p.Dialog = dl
		case dl == "assign" && a.Rights.Assign:
			p.Dialog = dl
			p.Assign = &markerForm{Blind: true, Errs: map[string]string{},
				MarkBy: dash.Today(dash.Now(ctx, h.d.Clock)).AddDate(0, 0, 7).Format(time.DateOnly)}
		}
	}
	if p.Decide.Errs == nil {
		p.Decide = verdictForm{Choice: "change", Errs: map[string]string{}}
		if a.SecondTotal != nil {
			p.Decide.Total = tenthsInt(*a.SecondTotal)
		}
	}
	switch q.Get("done") {
	case "filed", "sent", "assigned", "marked", "upheld", "changed":
		p.Flash = v.T("web.appeals.flash." + q.Get("done"))
	}
	p.Steps = appealSteps(a)
	web.Render(w, r, status, v, appealView(v, h.academicsShell(r, v, "results"), p))
}

// appealSteps is the case's trail, oldest first; the steps still to come have no date.
func appealSteps(a results.AppealView) []appealStep {
	name := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return a.Names[*id]
	}
	filed := a.FiledBy
	out := []appealStep{{Key: "filed", Who: a.Names[filed], When: &a.FiledAt}}
	if a.Status == results.AppealDeclined {
		return append(out, appealStep{Key: "declined", Who: name(a.DecidedBy), When: a.DecidedAt, Note: a.Decision})
	}
	out = append(out, appealStep{Key: "sent", Who: name(a.SentBy), When: a.SentAt})
	if a.AssignedAt != nil {
		out = append(out, appealStep{Key: "assigned", Who: name(a.MarkerID), When: a.AssignedAt},
			appealStep{Key: "marked", Who: name(a.MarkerID), When: a.MarkedAt})
	}
	key := "decided"
	if a.Status == results.AppealUpheld || a.Status == results.AppealChanged {
		key = string(a.Status)
	}
	return append(out, appealStep{Key: key, Who: name(a.DecidedBy), When: a.DecidedAt, Note: a.Decision})
}

func appealHref(id uuid.UUID, extra string) string { return appealsPath + "/" + id.String() + extra }

// appealWrite goes back to the appeal: done, or with the refusal on the page.
func (h *handlers) appealWrite(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error, done string, p appealPage) {
	if err == nil {
		redirect(w, r, appealHref(id, "?done="+done))
		return
	}
	if denied(err) && errCode(err) != "appeals.own_script" && errCode(err) != "appeals.not_marker" {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.appeals.title")
	if p.Alert == "" && p.Err == "" && p.Mark.Err == "" && len(p.Decide.Errs) == 0 && (p.Assign == nil || len(p.Assign.Errs) == 0) {
		p.Alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", appealHref(id, ""))
	h.renderAppeal(w, r, http.StatusUnprocessableEntity, p)
}

func (h *handlers) sendAppeal(w http.ResponseWriter, r *http.Request) {
	id, ok := h.appealID(w, r)
	if !ok {
		return
	}
	_, err := h.d.Appeals.Send(r.Context(), id, formVersion(r))
	h.appealWrite(w, r, id, err, "sent", appealPage{})
}

func (h *handlers) declineAppeal(w http.ResponseWriter, r *http.Request) {
	id, ok := h.appealID(w, r)
	if !ok {
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	if reason == "" {
		v := web.NewView(r, "web.appeals.title")
		w.Header().Set("HX-Replace-Url", appealHref(id, "?dialog=decline"))
		h.renderAppeal(w, r, http.StatusUnprocessableEntity, appealPage{Dialog: "decline", Err: v.T("appeals.decision_reason_required")})
		return
	}
	_, err := h.d.Appeals.Decline(r.Context(), id, formVersion(r), reason)
	if err == nil {
		redirect(w, r, appealsPath+"?queue=decided&done=declined")
		return
	}
	h.appealWrite(w, r, id, err, "", appealPage{Dialog: "decline", Reason: reason})
}

// assignMarker reads the Assign second marker dialog: a search keeps it open with the staff
// found; otherwise the marker is asked.
func (h *handlers) assignMarker(w http.ResponseWriter, r *http.Request) {
	id, ok := h.appealID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.appeals.title")
	vals := r.PostForm
	f := &markerForm{Q: strings.TrimSpace(vals.Get("q")), Marker: vals.Get("marker"), MarkBy: strings.TrimSpace(vals.Get("markBy")),
		Blind: vals.Get("blind") == "on", Note: strings.TrimSpace(vals.Get("note")), Errs: map[string]string{}}
	page := appealPage{Dialog: "assign", Assign: f}
	w.Header().Set("HX-Replace-Url", appealHref(id, "?dialog=assign"))
	if vals.Get("do") == "search" {
		a, err := h.d.Appeals.GetAppeal(ctx, id)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		f.Searched = true
		if f.Q != "" {
			if f.Found, err = h.d.Appeals.FindStaff(ctx, a.FacultyID, f.Q, 8); err != nil {
				h.problem(w, r, err)
				return
			}
		}
		h.renderAppeal(w, r, http.StatusOK, page)
		return
	}
	marker, err := uuid.Parse(f.Marker)
	if err != nil {
		f.Errs["marker"] = v.T("web.appeals.assign.marker_required")
	}
	by, err := time.Parse(time.DateOnly, f.MarkBy)
	if err != nil {
		f.Errs["markBy"] = v.T("web.appeals.assign.date_required")
	}
	if len(f.Errs) > 0 {
		h.renderAppeal(w, r, http.StatusUnprocessableEntity, page)
		return
	}
	_, err = h.d.Appeals.Assign(ctx, id, formVersion(r), results.AssignMarker{Marker: marker, MarkBy: by, Blind: f.Blind, Note: f.Note})
	if err != nil && !denied(err) || errCode(err) == "appeals.own_script" {
		f.Errs["marker"] = message(v.Locale, err)
	}
	h.appealWrite(w, r, id, err, "assigned", page)
}

// markAppeal records the second marker's exam mark.
func (h *handlers) markAppeal(w http.ResponseWriter, r *http.Request) {
	id, ok := h.appealID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.appeals.title")
	f := markForm{Exam: strings.TrimSpace(r.PostFormValue("exam"))}
	t, ok := marks.ParseTenths(f.Exam)
	if !ok {
		f.Err = v.T("web.appeals.mark.invalid")
		h.appealWrite(w, r, id, errInvalidForm, "", appealPage{Mark: f})
		return
	}
	_, err := h.d.Appeals.Mark(r.Context(), id, formVersion(r), int(t))
	if err != nil && !denied(err) {
		f.Err = message(v.Locale, err)
	}
	h.appealWrite(w, r, id, err, "marked", appealPage{Mark: f})
}

// decideAppeal reads the Dean's decision: change the grade (a new mark, a reason) or uphold it.
func (h *handlers) decideAppeal(w http.ResponseWriter, r *http.Request) {
	id, ok := h.appealID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.appeals.title")
	f := verdictForm{Choice: r.PostFormValue("choice"), Total: strings.TrimSpace(r.PostFormValue("total")),
		Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	var err error
	done := "upheld"
	if f.Choice == "uphold" {
		_, err = h.d.Appeals.Uphold(r.Context(), id, formVersion(r), f.Reason)
	} else {
		done = "changed"
		t, ok := marks.ParseTenths(f.Total)
		switch {
		case !ok:
			f.Errs["total"] = v.T("web.appeals.decide.total_invalid")
		case f.Reason == "":
			f.Errs["reason"] = v.T("web.appeals.decide.reason_required")
		}
		if len(f.Errs) > 0 {
			h.appealWrite(w, r, id, errInvalidForm, "", appealPage{Decide: f})
			return
		}
		_, err = h.d.Appeals.Change(r.Context(), id, formVersion(r), int(t), f.Reason)
	}
	if err != nil && (!denied(err) || errCode(err) == "appeals.own_script") {
		f.Errs["total"] = message(v.Locale, err)
	}
	h.appealWrite(w, r, id, err, done, appealPage{Decide: f})
}

// ---------- the grade change log ----------

type gradeChangesPage struct {
	Sem      semesterPick
	Rows     []results.GradeChangeView
	SemTabs  []c.Tab
	ViewTabs []c.Tab
	Show     string // all, changed, upheld, resit
	Tabs     []c.Tab
}

func (h *handlers) gradeChanges(w http.ResponseWriter, r *http.Request) {
	if h.d.Appeals == nil {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.appeals.changes.title")
	q := r.URL.Query()
	p := gradeChangesPage{Sem: h.semesters(ctx, q.Get("semester")), Show: q.Get("show")}
	if !slices.Contains([]string{"changed", "upheld", "resit"}, p.Show) {
		p.Show = ""
	}
	var all []results.GradeChangeView
	if p.Sem.Sel != nil {
		var err error
		if all, err = h.d.Appeals.GradeChanges(ctx, p.Sem.Sel.ID); err != nil {
			h.problem(w, r, err)
			return
		}
	}
	counts := map[string]int{}
	for _, gc := range all {
		counts[gc.Kind]++
		if p.Show == "" || gc.Kind == p.Show {
			p.Rows = append(p.Rows, gc)
		}
	}
	href := func(show string) string {
		u := appealsPath + "/changes?semester=" + p.Sem.ID()
		if show != "" {
			u += "&show=" + show
		}
		return u
	}
	p.Tabs = []c.Tab{{Label: v.T("web.appeals.changes.all"), Href: href(""), Count: itoa(len(all)), Active: p.Show == ""}}
	for _, k := range []string{"changed", "upheld", "resit"} {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.appeals.changes.kind." + k), Href: href(k), Count: itoa(counts[k]), Active: p.Show == k})
	}
	p.ViewTabs = h.resultsTabs(v, "appeals", p.Sem.ID())
	for _, s := range p.Sem.List {
		name := s.NameEN
		if v.Locale == "fr" {
			name = s.NameFR
		}
		p.SemTabs = append(p.SemTabs, c.Tab{Label: name, Href: appealsPath + "/changes?semester=" + s.ID.String(), Active: p.Sem.Sel != nil && p.Sem.Sel.ID == s.ID})
	}
	web.Render(w, r, http.StatusOK, v, gradeChangesView(v, h.academicsShell(r, v, "results"), p))
}

// ---------- words the templates share ----------

func appealStatus(v web.View, s results.AppealStatus) (string, c.Tone) {
	tone := map[results.AppealStatus]c.Tone{results.AppealFiled: c.Info, results.AppealAtDean: c.Warning, results.AppealSecondMarking: c.Warning,
		results.AppealUpheld: c.Neutral, results.AppealChanged: c.Success, results.AppealDeclined: c.Neutral}[s]
	return v.T("web.appeals.status." + string(s)), tone
}

// appealSubject: "Nde Gilbert · CSC301", or the course alone for a blind second marker.
func appealSubject(a results.AppealView) string {
	if a.Student.Name == "" {
		return a.CourseCode
	}
	return a.Student.Name + " · " + a.CourseCode
}

func appealCourse(v web.View, a results.AppealView) string {
	t := a.Course.TitleEN
	if v.Locale == "fr" && a.Course.TitleFR != "" {
		t = a.Course.TitleFR
	}
	if t == "" {
		return a.CourseCode
	}
	return t
}

// gradeOf: "44 · D".
func markGrade(total int, letter string) string {
	if letter == "" {
		return tenthsInt(total)
	}
	return tenthsInt(total) + " · " + letter
}

func ptrTenths(p *int) string {
	if p == nil {
		return "—"
	}
	return tenthsInt(*p)
}

func itoa(n int) string { return strconv.Itoa(n) }

// errInvalidForm: the form was refused before reaching the service; its errors are on the page.
var errInvalidForm = errors.New("invalid form")
