package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/audit"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/programme"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Course bank (US-M03, Paper P1-06): every course the school teaches, owned by a
// department and reused by any programme. The list (status tabs, search, department and credit
// filters), the New course drawer, a course's page (key facts, where it is used, its history)
// with Edit, Retire and Delete. The HOD manages their department's courses and the Registrar
// every department's (course.manage); everyone signed in reads the bank. The rules are
// course.Service's: the page only offers what it would allow.
//
// Overlays open from the URL (?new=1, ?edit=1, ?retire=1, ?delete=1), so they work without
// JavaScript.

// ---------- the list ----------

type coursesPage struct {
	Rows   []courseRow
	Counts map[string]int // all, active, retired
	Show   string         // all, active, retired
	Total  int            // rows after filters

	T         web.Table
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps

	Manage bool // the caller manages at least one department's courses
	New    *courseForm
	Flash  string
}

type courseRow struct {
	C    course.Course
	Dept dept
}

func (h *handlers) coursesList(w http.ResponseWriter, r *http.Request) {
	h.renderCourses(w, r, http.StatusOK, nil)
}

func (h *handlers) renderCourses(w http.ResponseWriter, r *http.Request, status int, nf *courseForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.courses.title")
	all, err := h.allCourses(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	ds, byID := h.depts(ctx, v)
	p := coursesPage{Counts: map[string]int{}, T: web.TableOf(r.URL)}
	p.T.Path = "/admin/courses"
	for _, k := range []string{"new", "done"} {
		p.T.Query.Del(k)
	}
	if r.Method != http.MethodGet {
		p.T.Query, p.T.Page = url.Values{}, 1
	}
	p.Show = p.T.Get("status")
	if p.Show != "active" && p.Show != "retired" {
		p.Show = "all"
	}
	search := strings.ToLower(p.T.Get("q"))
	searchCode := course.NormaliseCode(search)

	// facets: department and credits, counted over the rows the tab and search leave
	deptCounts, creditCounts := map[string]int{}, map[string]int{}
	var rows []courseRow
	for _, x := range all {
		p.Counts["all"]++
		p.Counts[string(x.Status)]++
		if p.Show != "all" && string(x.Status) != p.Show {
			continue
		}
		if search != "" && !strings.HasPrefix(strings.ToLower(x.Code), strings.ToLower(searchCode)) &&
			!strings.Contains(strings.ToLower(x.TitleEN+" "+x.TitleFR), search) {
			continue
		}
		d, cr := x.DepartmentID.String(), strconv.Itoa(x.Credits)
		deptCounts[d]++
		creditCounts[cr]++
		if f := p.T.Get("dept"); f != "" && f != d {
			continue
		}
		if f := p.T.Get("credits"); f != "" && f != cr {
			continue
		}
		rows = append(rows, courseRow{C: x, Dept: byID[x.DepartmentID]})
	}
	deptFilter := web.Filter{Key: "dept", Label: v.T("web.courses.col.department")}
	for _, d := range ds {
		if n := deptCounts[d.ID.String()]; n > 0 || p.T.Get("dept") == d.ID.String() {
			deptFilter.Options = append(deptFilter.Options, web.FilterValue{Value: d.ID.String(), Label: d.Name, Count: n})
		}
	}
	creditFilter := web.Filter{Key: "credits", Label: v.T("web.courses.col.credits")}
	credits := sortedKeys(creditCounts)
	slices.SortFunc(credits, func(a, b string) int { x, _ := strconv.Atoi(a); y, _ := strconv.Atoi(b); return x - y })
	for _, cr := range credits {
		creditFilter.Options = append(creditFilter.Options, web.FilterValue{Value: cr, Label: cr, Count: creditCounts[cr]})
	}
	p.Total = len(rows)
	p.Rows = web.Slice(&p.T, rows)
	p.Pager = p.T.Pager(v, len(rows), len(p.Rows))
	p.FilterBar = p.T.Filters(v, v.T(plural(len(rows), "web.courses.match_one", "web.courses.match")), len(rows), deptFilter, creditFilter)
	p.Search = c.SearchProps{Action: p.T.Path, Value: p.T.Get("q"), Placeholder: v.T("web.courses.search"), Hidden: p.T.Keep("q")}
	for _, s := range []string{"all", "active", "retired"} {
		val := s
		if s == "all" {
			val = ""
		}
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.courses.tab." + s), Href: p.T.Href("status", val),
			Count: web.Number(v, p.Counts[s]), Active: p.Show == s})
	}

	may := func(id uuid.UUID) bool { return h.d.Courses.CanManage(ctx, id) }
	opts := deptChoices(ds, may)
	p.Manage = len(opts) > 0
	switch {
	case !p.Manage:
	case nf != nil:
		p.New = nf
	case r.URL.Query().Get("new") == "1":
		p.New = newCourseForm()
		if len(opts) == 1 {
			p.New.Dept = opts[0].Value
		}
	}
	if p.New != nil {
		p.New.Depts = opts
	}
	if r.URL.Query().Get("done") == "deleted" {
		p.Flash = v.T("web.courses.deleted")
	}
	web.Render(w, r, status, v, coursesView(v, h.academicsShell(r, v, "courses"), p))
}

// coursesHref is the list with the table's state, plus extra query ("new=1").
func coursesHref(p coursesPage, extra string) string {
	u := p.T.Href()
	if extra == "" {
		return u
	}
	if strings.Contains(u, "?") {
		return u + "&" + extra
	}
	return u + "?" + extra
}

// ---------- the form (New course, Edit) ----------

type courseForm struct {
	Code, Dept                   string
	TitleEN, TitleFR             string
	Credits                      string
	Lecture, Tutorial, Practical string
	CA, Exam                     string
	Language                     string
	Description, Outcomes        string
	Version                      int
	Depts                        []c.Option
	Errs                         map[string]string
	Alert                        string
}

func newCourseForm() *courseForm {
	return &courseForm{Credits: "6", Lecture: "0", Tutorial: "0", Practical: "0", CA: "30", Exam: "70",
		Language: string(course.LanguageBilingual), Errs: map[string]string{}}
}

func courseFormOf(x course.Course) *courseForm {
	return &courseForm{Code: x.Code, Dept: x.DepartmentID.String(), TitleEN: x.TitleEN, TitleFR: x.TitleFR,
		Credits: strconv.Itoa(x.Credits), Lecture: strconv.Itoa(x.Hours.Lecture), Tutorial: strconv.Itoa(x.Hours.Tutorial),
		Practical: strconv.Itoa(x.Hours.Practical), CA: strconv.Itoa(x.Weighting.CA), Exam: strconv.Itoa(x.Weighting.Exam),
		Language: string(x.Language), Description: x.Description, Outcomes: strings.Join(x.LearningOutcomes, "\n"),
		Version: x.Version, Errs: map[string]string{}}
}

// readCourseForm reads the posted fields. Numbers that aren't numbers are errors on their field.
func readCourseForm(v web.View, r *http.Request) (*courseForm, course.Details) {
	f := &courseForm{Code: strings.TrimSpace(r.PostFormValue("code")), Dept: r.PostFormValue("dept"),
		TitleEN: r.PostFormValue("title_en"), TitleFR: r.PostFormValue("title_fr"),
		Credits: strings.TrimSpace(r.PostFormValue("credits")), Lecture: strings.TrimSpace(r.PostFormValue("lecture")),
		Tutorial: strings.TrimSpace(r.PostFormValue("tutorial")), Practical: strings.TrimSpace(r.PostFormValue("practical")),
		CA: strings.TrimSpace(r.PostFormValue("ca")), Exam: strings.TrimSpace(r.PostFormValue("exam")),
		Language: r.PostFormValue("language"), Description: r.PostFormValue("description"), Outcomes: r.PostFormValue("outcomes"),
		Errs: map[string]string{}}
	f.Version, _ = strconv.Atoi(r.PostFormValue("version"))
	num := func(key, raw string) int {
		if raw == "" {
			return 0
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			f.Errs[key] = v.T("web.courses.invalid." + key)
		}
		return n
	}
	d := course.Details{TitleEN: f.TitleEN, TitleFR: f.TitleFR, Credits: num("credits", f.Credits),
		Hours:     course.Hours{Lecture: num("hours", f.Lecture), Tutorial: num("hours", f.Tutorial), Practical: num("hours", f.Practical)},
		Weighting: course.Weighting{CA: num("weighting", f.CA), Exam: num("weighting", f.Exam)},
		Language:  course.Language(f.Language), Description: f.Description}
	for _, line := range strings.Split(f.Outcomes, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			d.LearningOutcomes = append(d.LearningOutcomes, line)
		}
	}
	return f, d
}

// courseError puts a refusal on its field when it names one, else in the alert.
func courseError(v web.View, err error, f *courseForm) {
	var e *apperr.Error
	if errors.As(err, &e) {
		switch e.Code {
		case "course.invalid_code", "course.code_taken":
			f.Errs["code"] = v.T(string(e.Code))
			return
		case "course.unknown_department":
			f.Errs["dept"] = v.T(string(e.Code))
			return
		}
		if field, _ := e.Params["field"].(string); field != "" {
			key := field
			switch field {
			case "titleEn", "titleFr":
				key = "title"
			case "learningOutcomes":
				key = "outcomes"
			}
			if s := v.T("web.courses.invalid." + key); s != "web.courses.invalid."+key {
				f.Errs[key] = s
				return
			}
		}
	}
	f.Alert = message(v.Locale, err)
}

// createCourse adds a course from the New course drawer, then opens it.
func (h *handlers) createCourse(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.courses.title")
	f, d := readCourseForm(v, r)
	dep, derr := uuid.Parse(f.Dept)
	if derr != nil {
		f.Errs["dept"] = v.T("web.courses.invalid.dept")
	}
	if len(f.Errs) == 0 {
		x, err := h.d.Courses.Create(r.Context(), dep, f.Code, d)
		if err == nil {
			redirect(w, r, "/admin/courses/"+x.ID.String()+"?done=created")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		courseError(v, err, f)
	}
	w.Header().Set("HX-Replace-Url", "/admin/courses?new=1")
	h.renderCourses(w, r, http.StatusUnprocessableEntity, f)
}

// ---------- one course ----------

type coursePage struct {
	C       course.Course
	Dept    dept
	Tab     string // overview, programmes, history
	Manage  bool
	Used    []usedIn // newest version of each programme that has it
	InUse   bool     // in an approved version: can't be deleted, credits and weighting are fixed
	History *historyTab
	Flash   string

	Edit   *courseForm
	Retire *retireForm
	Delete bool
	Alert  string
}

// usedIn is one programme a course is in, from the programme's newest version that has it.
type usedIn struct {
	Programme programme.Programme
	Version   curriculum.Placement
	Places    []curriculum.Placement // every place in that version (another option, a second level)
}

type retireForm struct {
	Reason string
	Error  string
}

func (h *handlers) courseRecord(w http.ResponseWriter, r *http.Request) {
	h.renderCourse(w, r, http.StatusOK, nil, nil, "")
}

func pathID(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	return id, err == nil
}

func (h *handlers) renderCourse(w http.ResponseWriter, r *http.Request, status int, ef *courseForm, rf *retireForm, alert string) {
	ctx := r.Context()
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.courses.title")
	x, err := h.d.Courses.Get(ctx, id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
			return
		}
		h.problem(w, r, err)
		return
	}
	q := r.URL.Query()
	_, byID := h.depts(ctx, v)
	p := coursePage{C: x, Dept: byID[x.DepartmentID], Tab: q.Get("tab"), Alert: alert,
		Manage: h.d.Courses.CanManage(ctx, x.DepartmentID)}
	if p.Tab != "programmes" && p.Tab != "history" {
		p.Tab = "overview"
	}
	p.Used, p.InUse = h.usedIn(ctx, x.ID)
	if p.Tab == "history" {
		p.History = h.courseHistory(ctx, v, q, x)
	}
	switch q.Get("done") {
	case "created":
		p.Flash = v.T("web.courses.created")
	case "saved":
		p.Flash = v.T("web.courses.saved")
	case "retired":
		p.Flash = v.T("web.courses.retired")
	}
	if p.Manage && x.Status == course.StatusActive {
		switch {
		case ef != nil:
			p.Edit = ef
		case q.Get("edit") == "1":
			p.Edit = courseFormOf(x)
		case rf != nil:
			p.Retire = rf
		case q.Get("retire") == "1":
			p.Retire = &retireForm{}
		case q.Get("delete") == "1" && !p.InUse:
			p.Delete = true
		}
	}
	web.Render(w, r, status, v, courseView(v, h.academicsShell(r, v, "courses"), p))
}

// usedIn lists the programmes whose curricula have the course, each by its newest version
// that has it, and whether any approved version has it.
func (h *handlers) usedIn(ctx context.Context, id uuid.UUID) ([]usedIn, bool) {
	places, err := h.d.Curricula.Placements(ctx, id)
	if err != nil {
		return nil, false
	}
	inUse := false
	var out []usedIn
	for _, pl := range places {
		inUse = inUse || pl.Status == curriculum.StatusApproved
		if n := len(out); n > 0 && out[n-1].Programme.ID == pl.ProgrammeID {
			if out[n-1].Version.VersionID == pl.VersionID {
				out[n-1].Places = append(out[n-1].Places, pl)
			}
			continue
		}
		pr, err := h.d.Programmes.Get(ctx, pl.ProgrammeID)
		if err != nil {
			continue
		}
		out = append(out, usedIn{Programme: pr, Version: pl, Places: []curriculum.Placement{pl}})
	}
	return out, inUse
}

func (h *handlers) courseHistory(ctx context.Context, v web.View, q url.Values, x course.Course) *historyTab {
	t := &historyTab{CanRead: h.d.Courses.CanManage(ctx, x.DepartmentID)}
	if !t.CanRead {
		return t
	}
	before := parseCursor(q.Get("before"))
	t.Newer = before != nil
	es, err := h.d.Courses.History(ctx, x.ID, before, unitHistoryPage+1)
	if err != nil {
		t.Failed = true
		return t
	}
	if len(es) > unitHistoryPage {
		es = es[:unitHistoryPage]
		t.Older = "/admin/courses/" + x.ID.String() + "?tab=history&before=" + formatCursor(es[len(es)-1].Next())
	}
	t.Rows = academicHistoryRows(v, es)
	return t
}

// academicHistoryRows is History's lines for courses, programmes and curriculum versions.
func academicHistoryRows(v web.View, es []audit.Entry) []historyRow {
	out := make([]historyRow, 0, len(es))
	for _, e := range es {
		row := historyRow{E: e, By: e.ActorName}
		if e.ActorKind != "user" || row.By == "" {
			row.By = v.T("web.structure.history.system")
		}
		key := "web.academics.history." + strings.ReplaceAll(string(e.Action), ".", "_")
		if row.Text = v.T(key); row.Text == key {
			row.Text = string(e.Action)
		}
		var rec struct{ Number, FromYear int }
		if len(e.After) > 0 {
			_ = json.Unmarshal(e.After, &rec)
		}
		if rec.Number > 0 {
			row.Text = strconvReplace(row.Text, "{version}", "v"+strconv.Itoa(rec.Number)+" · "+yearLabel(rec.FromYear))
		}
		out = append(out, row)
	}
	return out
}

func (h *handlers) courseShown(r *http.Request) string { return "/admin/courses/" + r.PathValue("id") }

// editCourse saves the Edit drawer.
func (h *handlers) editCourse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.courses.title")
	f, d := readCourseForm(v, r)
	if len(f.Errs) == 0 {
		lo := d.LearningOutcomes
		if lo == nil {
			lo = []string{}
		}
		ch := course.Changes{TitleEN: &d.TitleEN, TitleFR: &d.TitleFR, Credits: &d.Credits, Hours: &d.Hours,
			Weighting: &d.Weighting, Language: &d.Language, Description: &d.Description, LearningOutcomes: &lo}
		_, err := h.d.Courses.Update(r.Context(), id, f.Version, ch)
		if err == nil {
			redirect(w, r, h.courseShown(r)+"?done=saved")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		courseError(v, err, f)
	}
	w.Header().Set("HX-Replace-Url", h.courseShown(r)+"?edit=1")
	h.renderCourse(w, r, http.StatusUnprocessableEntity, f, nil, "")
}

// retireCourse takes a course out of use, with the reason for the record.
func (h *handlers) retireCourse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.courses.title")
	f := &retireForm{Reason: strings.TrimSpace(r.PostFormValue("reason"))}
	if f.Reason == "" {
		f.Error = v.T("web.courses.retire.reason_required")
	} else {
		_, err := h.d.Courses.Retire(r.Context(), id, formVersion(r), f.Reason)
		if err == nil {
			redirect(w, r, h.courseShown(r)+"?done=retired")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		f.Error = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", h.courseShown(r)+"?retire=1")
	h.renderCourse(w, r, http.StatusUnprocessableEntity, nil, f, "")
}

// deleteCourse removes a course no approved curriculum uses, then goes back to the list.
func (h *handlers) deleteCourse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	if err := h.d.Courses.Delete(r.Context(), id, formVersion(r)); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		v := web.NewView(r, "web.courses.title")
		w.Header().Set("HX-Replace-Url", h.courseShown(r))
		h.renderCourse(w, r, http.StatusConflict, nil, nil, message(v.Locale, err))
		return
	}
	redirect(w, r, "/admin/courses?done=deleted")
}

// placeText is "Level 300 · Semester 1 · Core", with the option when it has one.
func placeText(v web.View, pl curriculum.Placement) string {
	s := progLevelLabel(v, pl.Level) + " · " + strings.ReplaceAll(v.T("web.curr.semester"), "{n}", strconv.Itoa(pl.Semester)) +
		" · " + v.T("web.curr.kind."+string(pl.Kind))
	if pl.Option != "" {
		s += " · " + pl.Option
	}
	return s
}
