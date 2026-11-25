package admin

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/assessment/results"
	"unisys/web"
	c "unisys/web/components"
	"unisys/web/dash"
)

// Academics → Results → Juries (M15, A-20, Paper P5-20): a semester's cohorts and whether a
// jury can sit, convening one (the Dean), the deliberation sheet where members set outcomes
// apart from the proposal with a reason, the president's signature and the Registrar's
// publication, all through the results service.

// Results is what the pages need of the results module (results.Service).
type Results interface {
	Cohorts(ctx context.Context, semester uuid.UUID) ([]results.CohortBoard, error)
	Get(ctx context.Context, id uuid.UUID) (results.View, error)
	Convene(ctx context.Context, in results.Convene) (results.View, error)
	FindStaff(ctx context.Context, faculty uuid.UUID, query string, limit int) ([]results.Person, error)
	Decide(ctx context.Context, id, student uuid.UUID, outcome results.Outcome, reason string) (results.View, error)
	Sign(ctx context.Context, id uuid.UUID, version int, minutes string) (results.View, error)
	Publish(ctx context.Context, id uuid.UUID, version int) (results.View, error)
}

// ---------- the board (P5-20 juries) ----------

type juriesBoard struct {
	Sem      semesterPick
	Rows     []results.CohortBoard
	SemTabs  []c.Tab
	ViewTabs []c.Tab
	Convene  *conveneForm
	Flash    string
}

// conveneForm is the jury drawer as typed: the cohort, the people chosen, the search.
type conveneForm struct {
	Cohort    results.CohortBoard
	Semester  string
	President string
	Members   []results.Person // chosen, president among them
	Q         string
	Found     []results.Person
	Searched  bool
	EndsOn    string
	Errs      map[string]string
	Alert     string
}

// resultsViewTabs switch between the marks sheets and the juries of Results.
func resultsViewTabs(v web.View, juries bool, sem string) []c.Tab {
	q := ""
	if sem != "" {
		q = "?semester=" + url.QueryEscape(sem)
	}
	return []c.Tab{
		{Label: v.T("web.results.view.sheets"), Href: "/admin/marks" + q, Active: !juries},
		{Label: v.T("web.results.view.juries"), Href: "/admin/results" + q, Active: juries},
	}
}

func (h *handlers) juries(w http.ResponseWriter, r *http.Request) {
	h.renderJuries(w, r, http.StatusOK, nil)
}

func (h *handlers) renderJuries(w http.ResponseWriter, r *http.Request, status int, form *conveneForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.results.title")
	q := r.URL.Query()
	sem := q.Get("semester")
	if form != nil {
		sem = form.Semester
	}
	p := juriesBoard{Sem: h.semesters(ctx, sem)}
	if q.Get("done") == "convened" {
		p.Flash = v.T("web.results.flash.convened")
	}
	if p.Sem.Sel != nil && h.d.Results != nil {
		rows, err := h.d.Results.Cohorts(ctx, p.Sem.Sel.ID)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		p.Rows = rows
	}
	p.ViewTabs = resultsViewTabs(v, true, p.Sem.ID())
	for _, s := range p.Sem.List {
		name := s.NameEN
		if v.Locale == "fr" {
			name = s.NameFR
		}
		p.SemTabs = append(p.SemTabs, c.Tab{Label: name, Href: "/admin/results?semester=" + s.ID.String(), Active: p.Sem.Sel != nil && p.Sem.Sel.ID == s.ID})
	}
	switch {
	case form != nil:
		p.Convene = form
	case q.Get("convene") != "":
		for _, row := range p.Rows {
			if cohortKey(row) == q.Get("convene") && row.CanConvene {
				p.Convene = &conveneForm{Cohort: row, Semester: p.Sem.ID(), Errs: map[string]string{},
					EndsOn: dash.Today(dash.Now(ctx, h.d.Clock)).AddDate(0, 0, 7).Format(time.DateOnly)}
			}
		}
	}
	if p.Convene != nil {
		for _, row := range p.Rows {
			if cohortKey(row) == cohortKey(p.Convene.Cohort) {
				p.Convene.Cohort = row
			}
		}
	}
	web.Render(w, r, status, v, juriesView(v, h.academicsShell(r, v, "results"), p))
}

func cohortKey(b results.CohortBoard) string {
	return b.ProgrammeID.String() + "." + strconv.Itoa(b.Level)
}

// convene reads the jury drawer: a search keeps the drawer open with the people found; otherwise
// the jury is convened and the deliberation opens.
func (h *handlers) convene(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.d.Results == nil {
		web.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.results.title")
	vals := r.PostForm
	f := &conveneForm{Semester: vals.Get("semester"), President: vals.Get("president"), Q: strings.TrimSpace(vals.Get("q")),
		EndsOn: strings.TrimSpace(vals.Get("endsOn")), Errs: map[string]string{}}
	sem, err1 := uuid.Parse(f.Semester)
	prog, err2 := uuid.Parse(vals.Get("programme"))
	level, err3 := strconv.Atoi(vals.Get("level"))
	faculty, err4 := uuid.Parse(vals.Get("faculty"))
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	f.Cohort = results.CohortBoard{Cohort: results.Cohort{ProgrammeID: prog, FacultyID: faculty, Level: level}}
	for _, id := range vals["member"] {
		u, err := uuid.Parse(id)
		if err == nil && !slices.ContainsFunc(f.Members, func(p results.Person) bool { return p.UserID == u }) {
			f.Members = append(f.Members, results.Person{UserID: u, Name: vals.Get("mn." + id), StaffNumber: vals.Get("ms." + id)})
		}
	}
	back := "/admin/results?" + url.Values{"semester": {f.Semester}, "convene": {cohortKey(f.Cohort)}}.Encode()
	if vals.Get("do") == "search" {
		f.Searched = true
		if f.Q != "" {
			found, err := h.d.Results.FindStaff(ctx, faculty, f.Q, 8)
			if err != nil {
				h.problem(w, r, err)
				return
			}
			for _, p := range found {
				if !slices.ContainsFunc(f.Members, func(m results.Person) bool { return m.UserID == p.UserID }) {
					f.Found = append(f.Found, p)
				}
			}
		}
		w.Header().Set("HX-Replace-Url", back)
		h.renderJuries(w, r, http.StatusOK, f)
		return
	}
	in := results.Convene{Semester: sem, Programme: prog, Level: level}
	president, err := uuid.Parse(f.President)
	if err != nil || !slices.ContainsFunc(f.Members, func(p results.Person) bool { return p.UserID == president }) {
		f.Errs["president"] = v.T("web.results.convene.president_required")
	}
	ends, err := time.Parse(time.DateOnly, f.EndsOn)
	if err != nil {
		f.Errs["endsOn"] = v.T("web.results.convene.ends_required")
	}
	if len(f.Errs) == 0 {
		in.President, in.EndsOn = president, ends
		for _, m := range f.Members {
			if m.UserID != president {
				in.Members = append(in.Members, m.UserID)
			}
		}
		d, err := h.d.Results.Convene(ctx, in)
		if err == nil {
			redirect(w, r, "/admin/results/"+d.ID.String()+"?done=convened")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if errCode(err) == "request.invalid" {
			f.Errs["endsOn"] = v.T("web.results.convene.ends_after")
		} else {
			f.Alert = message(v.Locale, err)
		}
	}
	w.Header().Set("HX-Replace-Url", back)
	h.renderJuries(w, r, http.StatusUnprocessableEntity, f)
}

// ---------- one deliberation (P5-20 deliberation sheet, borderline, sign-off, publish) ----------

type deliberationPage struct {
	D       results.View
	Show    string // all, borderline, resit, repeat, deferred
	Rows    []results.StudentResult
	Tabs    []c.Tab
	Counts  map[results.Outcome]int
	Decide  *outcomeForm
	Sign    *signForm
	Publish bool
	Flash   string
	Alert   string
}

type outcomeForm struct {
	Student results.StudentResult
	Outcome string
	Reason  string
	Err     string
}

type signForm struct {
	Minutes, Err string
}

var deliberationShows = []string{"borderline", "resit", "repeat", "deferred"}

func (h *handlers) deliberationID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || h.d.Results == nil {
		web.NotFound(w, r)
		return uuid.Nil, false
	}
	return id, true
}

func (h *handlers) deliberation(w http.ResponseWriter, r *http.Request) {
	h.renderDeliberation(w, r, http.StatusOK, nil, nil, "")
}

func (h *handlers) renderDeliberation(w http.ResponseWriter, r *http.Request, status int, dec *outcomeForm, sign *signForm, alert string) {
	id, ok := h.deliberationID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.results.title")
	d, err := h.d.Results.Get(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	q := r.URL.Query()
	p := deliberationPage{D: d, Show: q.Get("show"), Counts: map[results.Outcome]int{}, Alert: alert}
	if !slices.Contains(deliberationShows, p.Show) {
		p.Show = ""
	}
	borderline := 0
	for _, s := range d.Students {
		p.Counts[s.Outcome]++
		if len(s.Borderline) > 0 {
			borderline++
		}
	}
	for _, s := range d.Students {
		switch p.Show {
		case "":
		case "borderline":
			if len(s.Borderline) == 0 {
				continue
			}
		default:
			if string(s.Outcome) != p.Show {
				continue
			}
		}
		p.Rows = append(p.Rows, s)
	}
	if p.Show == "" { // the borderline students first (A-20)
		slices.SortStableFunc(p.Rows, func(a, b results.StudentResult) int { return len(b.Borderline) - len(a.Borderline) })
	}
	href := func(show string) string {
		if show == "" {
			return deliberationHref(d, "")
		}
		return deliberationHref(d, "?show="+show)
	}
	p.Tabs = []c.Tab{{Label: v.T("web.results.show.all"), Href: href(""), Count: strconv.Itoa(len(d.Students)), Active: p.Show == ""}}
	if d.Status == results.StatusOpen {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.results.show.borderline"), Href: href("borderline"), Count: strconv.Itoa(borderline),
			Active: p.Show == "borderline"})
	}
	for _, o := range []results.Outcome{results.OutcomeResit, results.OutcomeRepeat, results.OutcomeDeferred} {
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.results.outcome." + string(o)), Href: href(string(o)), Count: strconv.Itoa(p.Counts[o]),
			Active: p.Show == string(o)})
	}
	switch {
	case dec != nil:
		p.Decide = dec
	case d.Rights.Decide && q.Get("decide") != "":
		for _, s := range d.Students {
			if s.ID.String() == q.Get("decide") {
				p.Decide = &outcomeForm{Student: s, Outcome: string(s.Outcome), Reason: s.Reason}
			}
		}
	}
	if sign != nil {
		p.Sign = sign
	} else if d.Rights.Sign && q.Get("sign") == "1" {
		p.Sign = &signForm{}
	}
	p.Publish = d.Rights.Publish && q.Get("publish") == "1"
	switch q.Get("done") {
	case "convened", "decided", "signed", "published":
		p.Flash = v.T("web.results.flash." + q.Get("done"))
	}
	web.Render(w, r, status, v, deliberationView(v, h.academicsShell(r, v, "results"), p))
}

// decideResult sets one student's outcome; the proposal clears the jury's decision.
func (h *handlers) decideResult(w http.ResponseWriter, r *http.Request) {
	id, ok := h.deliberationID(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.results.title")
	student, err := uuid.Parse(r.PostFormValue("student"))
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	f := &outcomeForm{Outcome: r.PostFormValue("outcome"), Reason: strings.TrimSpace(r.PostFormValue("reason"))}
	d, err := h.d.Results.Get(r.Context(), id)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	for _, s := range d.Students {
		if s.ID == student {
			f.Student = s
		}
	}
	if f.Student.ID == uuid.Nil {
		web.NotFound(w, r)
		return
	}
	if f.Outcome != string(f.Student.Proposal) && f.Reason == "" {
		f.Err = v.T("web.results.decide.reason_required")
	} else {
		_, err := h.d.Results.Decide(r.Context(), id, student, results.Outcome(f.Outcome), f.Reason)
		if err == nil {
			redirect(w, r, deliberationHref(d, "?done=decided"))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Err = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", deliberationHref(d, "?decide="+student.String()))
	h.renderDeliberation(w, r, http.StatusUnprocessableEntity, f, nil, "")
}

func (h *handlers) signDeliberation(w http.ResponseWriter, r *http.Request) {
	id, ok := h.deliberationID(w, r)
	if !ok {
		return
	}
	f := &signForm{Minutes: strings.TrimSpace(r.PostFormValue("minutes"))}
	_, err := h.d.Results.Sign(r.Context(), id, formVersion(r), f.Minutes)
	if err == nil {
		redirect(w, r, "/admin/results/"+id.String()+"?done=signed")
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.results.title")
	f.Err = message(v.Locale, err)
	w.Header().Set("HX-Replace-Url", "/admin/results/"+id.String()+"?sign=1")
	h.renderDeliberation(w, r, http.StatusUnprocessableEntity, nil, f, "")
}

func (h *handlers) publishResults(w http.ResponseWriter, r *http.Request) {
	id, ok := h.deliberationID(w, r)
	if !ok {
		return
	}
	_, err := h.d.Results.Publish(r.Context(), id, formVersion(r))
	if err == nil {
		redirect(w, r, "/admin/results/"+id.String()+"?done=published")
		return
	}
	if denied(err) && errCode(err) != "results.own_approval" {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.results.title")
	w.Header().Set("HX-Replace-Url", "/admin/results/"+id.String())
	h.renderDeliberation(w, r, http.StatusUnprocessableEntity, nil, nil, message(v.Locale, err))
}

// ---------- words the templates share ----------

func deliberationHref(d results.View, extra string) string {
	return "/admin/results/" + d.ID.String() + extra
}

func programmeLabel(v web.View, p results.Programme) string {
	if v.Locale == "fr" && p.NameFR != "" {
		return p.NameFR
	}
	return p.NameEN
}

// cohortName: "BSc Computer Science · L300".
func cohortName(v web.View, p results.Programme, level int) string {
	return programmeLabel(v, p) + " · L" + strconv.Itoa(level)
}

// cohortStatus is a cohort's place on the board, in words and tone.
func cohortStatus(v web.View, b results.CohortBoard) (string, c.Tone) {
	if b.Deliberation != nil {
		return deliberationStatus(v, b.Deliberation.Status)
	}
	if b.Readiness.Ready() {
		return v.T("web.results.status.ready"), c.Success
	}
	return v.T("web.results.status.not_ready"), c.Neutral
}

func deliberationStatus(v web.View, s results.Status) (string, c.Tone) {
	tone := map[results.Status]c.Tone{results.StatusOpen: c.Warning, results.StatusSigned: c.Info, results.StatusPublished: c.Success}[s]
	return v.T("web.results.status." + string(s)), tone
}

// sheetsApproved: "4 of 6 sheets approved".
func sheetsApproved(v web.View, r results.Readiness) string {
	return strconvReplace(v.T("web.results.sheets_approved"), "{n}", strconv.Itoa(r.Approved), "{total}", strconv.Itoa(len(r.Courses)))
}

func outcomeTag(o results.Outcome) string {
	switch o {
	case results.OutcomePass:
		return "sage"
	case results.OutcomeCompensated:
		return "teal"
	case results.OutcomeResit:
		return "peach"
	case results.OutcomeRepeat:
		return "rose"
	}
	return "stone"
}

// courseCell finds a student's line for a course column.
func courseCell(s results.StudentResult, offering uuid.UUID) *results.CourseResult {
	for i := range s.Courses {
		if s.Courses[i].OfferingID == offering {
			return &s.Courses[i]
		}
	}
	return nil
}

func courseMark(cr *results.CourseResult) string {
	if cr == nil || cr.Total == nil {
		return "—"
	}
	return tenthsInt(*cr.Total)
}

// tenthsInt writes a mark kept in tenths: 755 → "75.5".
func tenthsInt(t int) string {
	s := strconv.Itoa(t / 10)
	if t%10 != 0 {
		s += "." + strconv.Itoa(t%10)
	}
	return s
}

func courseTone(cr *results.CourseResult) string {
	if cr == nil {
		return ""
	}
	switch cr.Outcome {
	case results.CourseFailed:
		return "x-delib__mark--failed"
	case results.CourseCompensated:
		return "x-delib__mark--comp"
	case results.CourseDeferred:
		return "x-delib__mark--deferred"
	}
	return ""
}

func resultGPA(g *float64) string {
	if g == nil {
		return "—"
	}
	return strconv.FormatFloat(*g, 'f', 2, 64)
}

func borderlineText(v web.View, s results.StudentResult) string {
	out := make([]string, 0, len(s.Borderline))
	for _, b := range s.Borderline {
		out = append(out, v.T("web.results.borderline."+b))
	}
	return strings.Join(out, " · ")
}

func personName(d results.View, id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return d.Names[*id]
}

// glance: the numbers of the deliberation at a glance.
func glance(d results.View) (students, courses, credits int) {
	students, courses = len(d.Students), len(d.Courses)
	for _, c := range d.Courses {
		credits += c.Credits
	}
	return
}
