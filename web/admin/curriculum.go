package admin

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/programme"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
)

// A programme's Curriculum and Approvals tabs (Admin Flows A-07, Paper P1-07): its versions,
// the one shown level by level and semester by semester with the credit counter and the
// submission checks, and the builder (Add courses drawer, elective groups, remove) while it is
// a draft or returned. Submit sends it to the Vice-Dean; each stage's approver sees what
// changed against the version in force and approves (forwards) or returns it with comments.
// Every change saves the whole contents through curriculum.Service.SetContents, with the
// version the page read, so two people editing at once can't overwrite each other.
//
// Overlays open from the URL: ?add=<level>-<semester> (Add courses; &cq= searches),
// ?group=<level>-<semester>, ?newv=1, ?details=1, ?submit=1, ?decide=approve|return, ?deletev=1.

type currTab struct {
	Shown    *curriculum.View // the version shown, with its contents; nil: none yet
	Report   curriculum.Report
	Levels   []levelBlock
	Changes  *curriculum.Comparison // against the version it would replace
	Titles   map[uuid.UUID]course.Course
	View     string // all, changes
	Manage   bool   // builds and submits this programme's versions
	Edit     bool   // Manage, and the shown version is editable
	Decide   bool   // the shown version waits on the caller's stage
	Problems []problemLine

	O *currOverlay
}

// currOverlay is the dialog or drawer open on the tab, with what was typed when a post failed.
type currOverlay struct {
	Kind     string // add, group, newv, details, submit, decide, deletev
	Level    int
	Semester int
	// Add courses
	Query   string
	Found   []course.Course
	More    int
	Kind2   string // core, elective
	Group   string
	Option  string
	Picked  []string
	Groups  []c.Option
	Options []c.Option
	// New elective group
	Code, NameEN, NameFR, Min string
	// New version, details
	Year, Copy string
	Years      []c.Option
	Copies     []c.Option
	Notes      string
	// Decide
	Verb, Comment, Reference string

	Errs  map[string]string
	Alert string
}

type levelBlock struct {
	Level     int
	Courses   int
	Credits   string // the level's credits per path: "60" or "CSE 60 · AI 58"
	OK        bool
	Semesters []semBlock
}

type semBlock struct {
	Level, Semester int
	Entries         []entryRow
	Groups          []curriculum.Group
	Credits         []curriculum.SemesterCredits
	Problem         bool
	Core, Elective  int
}

type entryRow struct {
	E     curriculum.Entry
	Title string
	Bad   bool // not active in the course bank any more
}

type problemLine struct {
	Text string
	Href string // the semester it is in
}

// loadCurriculum fills the Curriculum or Approvals tab for the version asked for (?cv=), else
// the newest open one, else the one in force, else the newest.
func (h *handlers) loadCurriculum(ctx context.Context, v web.View, r *http.Request, p *programmePage, o *currOverlay) *currTab {
	q := r.URL.Query()
	t := &currTab{Manage: h.d.Curricula.CanManage(ctx, p.P.DepartmentID), View: q.Get("view"), O: o}
	if t.View != "changes" {
		t.View = "all"
	}
	var pick uuid.UUID
	if id, err := uuid.Parse(q.Get("cv")); err == nil {
		pick = id
	} else {
		for _, x := range p.Versions {
			if x.Status != curriculum.StatusApproved {
				pick = x.ID
				break
			}
		}
		if pick == uuid.Nil && p.InForce != nil {
			pick = p.InForce.ID
		}
		if pick == uuid.Nil && len(p.Versions) > 0 {
			pick = p.Versions[0].ID
		}
	}
	if pick != uuid.Nil {
		if x, err := h.d.Curricula.Get(ctx, pick); err == nil && x.ProgrammeID == p.P.ID {
			t.Shown = &x
		}
	}
	if t.O == nil {
		t.O = h.overlayFromURL(q, t, p)
	}
	if t.O != nil && t.O.Kind == "newv" {
		h.fillNewVersion(t.O, p)
	}
	if t.Shown == nil {
		return t
	}
	x := *t.Shown
	t.Edit = t.Manage && x.Status.Editable()
	t.Decide = h.d.Curricula.CanDecide(ctx, x.Version)
	if rep, err := h.d.Curricula.Check(ctx, x.ID); err == nil {
		t.Report = rep
	}
	if cmp, err := h.d.Curricula.Compare(ctx, x.ID, nil); err == nil {
		t.Changes = &cmp
	}
	all, _ := h.allCourses(ctx)
	t.Titles = make(map[uuid.UUID]course.Course, len(all))
	for _, cr := range all {
		t.Titles[cr.ID] = cr
	}
	t.Levels = buildLevels(v, p.P, x.Version, t.Report, t.Titles)
	t.Problems = problemLines(v, p, t.Report)
	if t.O != nil && t.O.Kind == "add" {
		fillAdd(v, t.O, x.Version, p.P, all)
	}
	return t
}

// overlayFromURL opens what the query asks for, when the caller may use it.
func (h *handlers) overlayFromURL(q map[string][]string, t *currTab, p *programmePage) *currOverlay {
	get := func(k string) string {
		if vs := q[k]; len(vs) > 0 {
			return strings.TrimSpace(vs[0])
		}
		return ""
	}
	at := func(s string) (int, int, bool) {
		l, sem, ok := strings.Cut(s, "-")
		a, err1 := strconv.Atoi(l)
		b, err2 := strconv.Atoi(sem)
		return a, b, ok && err1 == nil && err2 == nil && a >= 1 && a <= p.P.Levels && b >= 1 && b <= curriculum.SemestersPerLevel
	}
	editable := t.Manage && t.Shown != nil && t.Shown.Status.Editable()
	switch {
	case get("add") != "" && editable:
		if l, s, ok := at(get("add")); ok {
			return &currOverlay{Kind: "add", Level: l, Semester: s, Query: get("cq"), Kind2: "core", Errs: map[string]string{}}
		}
	case get("group") != "" && editable:
		if l, s, ok := at(get("group")); ok {
			return &currOverlay{Kind: "group", Level: l, Semester: s, Min: "3", Errs: map[string]string{}}
		}
	case get("newv") == "1" && t.Manage && (p.P.Status == programme.StatusDraft || p.P.Status == programme.StatusActive):
		return &currOverlay{Kind: "newv", Errs: map[string]string{}}
	case get("details") == "1" && editable:
		return &currOverlay{Kind: "details", Year: strconv.Itoa(t.Shown.FromYear), Notes: t.Shown.Notes, Errs: map[string]string{}}
	case get("submit") == "1" && editable:
		return &currOverlay{Kind: "submit", Errs: map[string]string{}}
	case get("deletev") == "1" && editable:
		return &currOverlay{Kind: "deletev", Errs: map[string]string{}}
	case (get("decide") == "approve" || get("decide") == "return") && t.Shown != nil:
		return &currOverlay{Kind: "decide", Verb: get("decide"), Errs: map[string]string{}}
	}
	return nil
}

// fillNewVersion offers the next intake years and the versions to copy from.
func (h *handlers) fillNewVersion(o *currOverlay, p *programmePage) {
	taken := map[int]bool{}
	for _, x := range p.Versions {
		taken[x.FromYear] = true
	}
	start := time.Now().Year()
	for y := start - 1; y <= start+4; y++ {
		if !taken[y] {
			o.Years = append(o.Years, c.Option{Value: strconv.Itoa(y), Label: yearLabel(y)})
		}
	}
	if o.Year == "" && len(o.Years) > 0 {
		o.Year = o.Years[min(1, len(o.Years)-1)].Value
	}
	o.Copies = []c.Option{{Value: "", Label: "—"}}
	for _, x := range p.Versions {
		o.Copies = append(o.Copies, c.Option{Value: x.ID.String(), Label: versionLabel(x.Version)})
	}
	if o.Copy == "" && len(p.Versions) > 0 {
		o.Copy = p.Versions[0].ID.String()
		if p.InForce != nil {
			o.Copy = p.InForce.ID.String()
		}
	}
}

// buildLevels lays the version out level by level, two semesters each, with the counter.
func buildLevels(v web.View, pr programme.Programme, x curriculum.Version, rep curriculum.Report, titles map[uuid.UUID]course.Course) []levelBlock {
	bad := map[uuid.UUID]bool{}
	troubled := map[[2]int]bool{}
	for _, pb := range rep.Problems {
		if pb.Code == curriculum.ProblemCourseNotActive {
			bad[pb.CourseID] = true
		}
		if pb.Level > 0 && pb.Semester > 0 {
			troubled[[2]int{pb.Level, pb.Semester}] = true
		}
	}
	out := make([]levelBlock, 0, pr.Levels)
	for l := 1; l <= pr.Levels; l++ {
		lb := levelBlock{Level: l, OK: true}
		perPath := map[string]int{}
		for s := 1; s <= curriculum.SemestersPerLevel; s++ {
			sb := semBlock{Level: l, Semester: s, Problem: troubled[[2]int{l, s}]}
			for _, e := range x.Entries {
				if e.Level == l && e.Semester == s {
					t := e.CourseCode
					if cr, ok := titles[e.CourseID]; ok {
						t = courseTitle(v, cr)
					}
					sb.Entries = append(sb.Entries, entryRow{E: e, Title: t, Bad: bad[e.CourseID]})
					if e.Kind == curriculum.KindCore {
						sb.Core += e.Credits
					} else {
						sb.Elective += e.Credits
					}
				}
			}
			slices.SortStableFunc(sb.Entries, func(a, b entryRow) int {
				if a.E.Kind != b.E.Kind {
					return strings.Compare(string(a.E.Kind), string(b.E.Kind)) // core before elective
				}
				return strings.Compare(a.E.CourseCode, b.E.CourseCode)
			})
			for _, g := range x.Groups {
				if g.Level == l && g.Semester == s {
					sb.Groups = append(sb.Groups, g)
				}
			}
			for _, sc := range rep.Semesters {
				if sc.Level == l && sc.Semester == s {
					sb.Credits = append(sb.Credits, sc)
					perPath[sc.Option] += sc.Credits
				}
			}
			lb.Courses += len(sb.Entries)
			lb.OK = lb.OK && !sb.Problem
			lb.Semesters = append(lb.Semesters, sb)
		}
		var parts []string
		for _, k := range sortedKeys(perPath) {
			if k == "" {
				parts = append(parts, strconv.Itoa(perPath[k]))
			} else {
				parts = append(parts, k+" "+strconv.Itoa(perPath[k]))
			}
		}
		lb.Credits = strings.Join(parts, " · ")
		out = append(out, lb)
	}
	return out
}

// target is a semester's credits: the programme total spread evenly, as the design's counter
// shows it ("27 / 30 cr").
func target(pr programme.Programme) int {
	if pr.Levels == 0 {
		return 0
	}
	return pr.TotalCredits / (pr.Levels * curriculum.SemestersPerLevel)
}

// problemLines words the checks that stop submission, each with where to fix it.
func problemLines(v web.View, p *programmePage, rep curriculum.Report) []problemLine {
	out := make([]problemLine, 0, len(rep.Problems))
	for _, pb := range rep.Problems {
		path := pb.Option
		if path == "" {
			path = v.T("web.curr.every_student")
		}
		text := strconvReplace(v.T("web.curr.problem."+pb.Code),
			"{level}", progLevelLabel(v, pb.Level), "{semester}", strconv.Itoa(pb.Semester), "{option}", path,
			"{credits}", strconv.Itoa(pb.Credits), "{limit}", strconv.Itoa(pb.Limit), "{course}", spacedCode(pb.CourseCode),
			"{group}", pb.Group)
		href := ""
		if pb.Level > 0 {
			href = "#l" + strconv.Itoa(pb.Level)
			if pb.Semester > 0 {
				href += "s" + strconv.Itoa(pb.Semester)
			}
		}
		out = append(out, problemLine{Text: text, Href: href})
	}
	return out
}

// fillAdd lists the active courses the Add courses drawer offers: not yet in this place, matching
// the search, at most 40 at once. With no search, the department's own courses come first.
func fillAdd(v web.View, o *currOverlay, x curriculum.Version, pr programme.Programme, all []course.Course) {
	o.Groups = []c.Option{}
	for _, g := range x.Groups {
		if g.Level == o.Level && g.Semester == o.Semester {
			label := g.Code + " · " + strconvReplace(v.T("web.curr.group.min"), "{n}", strconv.Itoa(g.MinCredits))
			o.Groups = append(o.Groups, c.Option{Value: g.Code, Label: label})
		}
	}
	o.Options = []c.Option{{Value: "", Label: v.T("web.curr.every_student")}}
	for _, op := range pr.Options {
		if op.FromLevel <= o.Level {
			o.Options = append(o.Options, c.Option{Value: op.Code, Label: op.Code + " · " + firstOf(map[bool]string{true: op.NameFR, false: op.NameEN}[v.Locale == "fr"], op.NameEN)})
		}
	}
	in := map[uuid.UUID]bool{}
	for _, e := range x.Entries {
		if e.Option == o.Option {
			in[e.CourseID] = true
		}
	}
	q := strings.ToLower(o.Query)
	qc := course.NormaliseCode(q)
	var hits []course.Course
	for _, cr := range all {
		if cr.Status != course.StatusActive || in[cr.ID] {
			continue
		}
		if q != "" && !strings.HasPrefix(strings.ToLower(cr.Code), strings.ToLower(qc)) &&
			!strings.Contains(strings.ToLower(cr.TitleEN+" "+cr.TitleFR), q) {
			continue
		}
		hits = append(hits, cr)
	}
	if q == "" {
		slices.SortStableFunc(hits, func(a, b course.Course) int {
			ao, bo := a.DepartmentID == pr.DepartmentID, b.DepartmentID == pr.DepartmentID
			switch {
			case ao && !bo:
				return -1
			case bo && !ao:
				return 1
			}
			return 0
		})
	}
	if len(hits) > 40 {
		o.More = len(hits) - 40
		hits = hits[:40]
	}
	o.Found = hits
}

// ---------- actions ----------

// curriculumBack is the programme's Curriculum tab on this version.
func curriculumBack(x curriculum.Version, extra string) string {
	u := "/admin/programmes/" + x.ProgrammeID.String() + "?tab=curriculum&cv=" + x.ID.String()
	if extra != "" {
		u += "&" + extra
	}
	return u
}

// withVersion loads the version a curriculum action is about.
func (h *handlers) withVersion(w http.ResponseWriter, r *http.Request) (curriculum.View, bool) {
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return curriculum.View{}, false
	}
	x, err := h.d.Curricula.Get(r.Context(), id)
	if err != nil {
		if isMissing(err) {
			web.NotFound(w, r)
		} else {
			h.problem(w, r, err)
		}
		return curriculum.View{}, false
	}
	return x, true
}

// failCurriculum shows the programme's tab again with the overlay and what went wrong.
func (h *handlers) failCurriculum(w http.ResponseWriter, r *http.Request, x curriculum.Version, o *currOverlay, query string) {
	u := curriculumBack(x, query)
	w.Header().Set("HX-Replace-Url", u)
	r2 := r.Clone(r.Context())
	r2.SetPathValue("id", x.ProgrammeID.String())
	r2.URL.RawQuery = strings.SplitN(u, "?", 2)[1]
	h.renderProgramme(w, r2, http.StatusUnprocessableEntity, programmeOverlay{Curr: o})
}

// saveContents writes changed contents; it reports whether the page was answered.
func (h *handlers) saveContents(w http.ResponseWriter, r *http.Request, x curriculum.View, groups []curriculum.Group, entries []curriculum.Entry,
	o *currOverlay, query, done string) {
	_, err := h.d.Curricula.SetContents(r.Context(), x.ID, formVersion(r), groups, entries)
	if err == nil {
		redirect(w, r, curriculumBack(x.Version, "done="+done))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	v := web.NewView(r, "web.progs.title")
	if o == nil {
		o = &currOverlay{Errs: map[string]string{}}
	}
	o.Alert = message(v.Locale, err)
	if errCode(err) == string(apperr.CodeConflict) {
		o.Alert = v.T("web.curr.changed")
	}
	h.failCurriculum(w, r, x.Version, o, query)
}

// addCourses puts the ticked courses in a level and semester, as core or in an elective group.
func (h *handlers) addCourses(w http.ResponseWriter, r *http.Request) {
	x, ok := h.withVersion(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	v := web.NewView(r, "web.progs.title")
	level, _ := strconv.Atoi(r.PostFormValue("level"))
	sem, _ := strconv.Atoi(r.PostFormValue("semester"))
	o := &currOverlay{Kind: "add", Level: level, Semester: sem, Kind2: r.PostFormValue("kind"), Group: r.PostFormValue("group"),
		Option: r.PostFormValue("option"), Picked: r.PostForm["course"], Query: r.PostFormValue("cq"), Errs: map[string]string{}}
	query := "add=" + strconv.Itoa(level) + "-" + strconv.Itoa(sem)
	if len(o.Picked) == 0 {
		o.Errs["course"] = v.T("web.curr.add.pick")
	}
	if o.Kind2 == "elective" && o.Group == "" {
		o.Errs["group"] = v.T("web.curr.add.pick_group")
	}
	if len(o.Errs) > 0 {
		h.failCurriculum(w, r, x.Version, o, query)
		return
	}
	entries := slices.Clone(x.Entries)
	for _, raw := range o.Picked {
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		e := curriculum.Entry{CourseID: id, Level: level, Semester: sem, Option: o.Option, Kind: curriculum.Kind(o.Kind2)}
		if e.Kind == curriculum.KindElective {
			e.Group = o.Group
		}
		entries = append(entries, e)
	}
	h.saveContents(w, r, x, x.Groups, entries, o, query, "added")
}

// removeCourse takes one course (for one option) out of the version.
func (h *handlers) removeCourse(w http.ResponseWriter, r *http.Request) {
	x, ok := h.withVersion(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PostFormValue("course"))
	if err != nil {
		http.Error(w, "bad course", http.StatusBadRequest)
		return
	}
	opt := r.PostFormValue("option")
	entries := slices.DeleteFunc(slices.Clone(x.Entries), func(e curriculum.Entry) bool { return e.CourseID == id && e.Option == opt })
	h.saveContents(w, r, x, x.Groups, entries, nil, "", "removed")
}

// addGroup adds an elective group to a level and semester.
func (h *handlers) addGroup(w http.ResponseWriter, r *http.Request) {
	x, ok := h.withVersion(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.progs.title")
	level, _ := strconv.Atoi(r.PostFormValue("level"))
	sem, _ := strconv.Atoi(r.PostFormValue("semester"))
	o := &currOverlay{Kind: "group", Level: level, Semester: sem, Code: strings.ToUpper(strings.TrimSpace(r.PostFormValue("code"))),
		NameEN: r.PostFormValue("name_en"), NameFR: r.PostFormValue("name_fr"), Min: strings.TrimSpace(r.PostFormValue("min")),
		Option: r.PostFormValue("option"), Errs: map[string]string{}}
	query := "group=" + strconv.Itoa(level) + "-" + strconv.Itoa(sem)
	n, err := strconv.Atoi(o.Min)
	if err != nil {
		o.Errs["min"] = v.T("web.curr.group.invalid_min")
		h.failCurriculum(w, r, x.Version, o, query)
		return
	}
	groups := append(slices.Clone(x.Groups), curriculum.Group{Code: o.Code, Level: level, Semester: sem, Option: o.Option,
		NameEN: o.NameEN, NameFR: o.NameFR, MinCredits: n})
	h.saveContents(w, r, x, groups, x.Entries, o, query, "group_added")
}

// removeGroup drops an elective group and the courses in it.
func (h *handlers) removeGroup(w http.ResponseWriter, r *http.Request) {
	x, ok := h.withVersion(w, r)
	if !ok {
		return
	}
	code := r.PostFormValue("code")
	groups := slices.DeleteFunc(slices.Clone(x.Groups), func(g curriculum.Group) bool { return g.Code == code })
	entries := slices.DeleteFunc(slices.Clone(x.Entries), func(e curriculum.Entry) bool { return e.Group == code })
	h.saveContents(w, r, x, groups, entries, nil, "", "group_removed")
}

// newVersion starts a version for an intake year, blank or copied.
func (h *handlers) newVersion(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.progs.title")
	o := &currOverlay{Kind: "newv", Year: r.PostFormValue("year"), Copy: r.PostFormValue("copy"), Notes: r.PostFormValue("notes"), Errs: map[string]string{}}
	year, err := strconv.Atoi(o.Year)
	if err != nil {
		o.Errs["year"] = v.T("web.curr.new.invalid_year")
	} else {
		var from *uuid.UUID
		if id, err := uuid.Parse(o.Copy); err == nil {
			from = &id
		}
		x, err := h.d.Curricula.Create(r.Context(), pid, year, o.Notes, from)
		if err == nil {
			redirect(w, r, curriculumBack(x.Version, "done=created"))
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		o.Alert = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", h.programmeShown(r)+"?tab=curriculum&newv=1")
	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = "tab=curriculum&newv=1"
	h.renderProgramme(w, r2, http.StatusUnprocessableEntity, programmeOverlay{Curr: o})
}

// versionDetails changes the intake year and notes of an editable version.
func (h *handlers) versionDetails(w http.ResponseWriter, r *http.Request) {
	x, ok := h.withVersion(w, r)
	if !ok {
		return
	}
	v := web.NewView(r, "web.progs.title")
	o := &currOverlay{Kind: "details", Year: r.PostFormValue("year"), Notes: r.PostFormValue("notes"), Errs: map[string]string{}}
	year, err := strconv.Atoi(o.Year)
	if err != nil {
		o.Errs["year"] = v.T("web.curr.new.invalid_year")
		h.failCurriculum(w, r, x.Version, o, "details=1")
		return
	}
	if _, err := h.d.Curricula.Update(r.Context(), x.ID, formVersion(r), &year, &o.Notes); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		o.Alert = message(v.Locale, err)
		h.failCurriculum(w, r, x.Version, o, "details=1")
		return
	}
	redirect(w, r, curriculumBack(x.Version, "done=saved"))
}

// versionAction submits, approves, returns or deletes a version.
func (h *handlers) versionAction(w http.ResponseWriter, r *http.Request) {
	x, ok := h.withVersion(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.progs.title")
	verb, version := r.PathValue("verb"), formVersion(r)
	comment, reference := strings.TrimSpace(r.PostFormValue("comment")), strings.TrimSpace(r.PostFormValue("reference"))
	var err error
	query := ""
	switch verb {
	case "submit":
		_, err = h.d.Curricula.Submit(ctx, x.ID, version)
		query = "submit=1"
	case "approve", "return":
		query = "decide=" + verb
		if verb == "return" && comment == "" {
			o := &currOverlay{Kind: "decide", Verb: verb, Reference: reference, Errs: map[string]string{"comment": v.T("web.curr.decide.comment_required")}}
			h.failCurriculum(w, r, x.Version, o, query)
			return
		}
		if verb == "approve" {
			_, err = h.d.Curricula.Approve(ctx, x.ID, version, comment, reference)
		} else {
			_, err = h.d.Curricula.Return(ctx, x.ID, version, comment, reference)
		}
	case "delete":
		if err = h.d.Curricula.Delete(ctx, x.ID, version); err == nil {
			redirect(w, r, "/admin/programmes/"+x.ProgrammeID.String()+"?tab=curriculum&done=version_deleted")
			return
		}
		query = "deletev=1"
	default:
		web.NotFound(w, r)
		return
	}
	if err == nil {
		redirect(w, r, curriculumBack(x.Version, "done="+verb))
		return
	}
	if denied(err) && errCode(err) != "curriculum.own_submission" && errCode(err) != "curriculum.already_decided" {
		h.problem(w, r, err)
		return
	}
	o := &currOverlay{Kind: strings.SplitN(query, "=", 2)[0], Verb: verb, Comment: comment, Reference: reference,
		Errs: map[string]string{}, Alert: message(v.Locale, err)}
	if o.Kind == "" {
		o.Kind = "submit"
	}
	h.failCurriculum(w, r, x.Version, o, query)
}

// ---------- labels ----------

// stageName is who decides a stage: "Vice-Dean for programmes".
func stageName(v web.View, s curriculum.Stage) string { return v.T("web.curr.stage." + string(s)) }

// chain is the approval route of a version: each stage with how it went in this round.
type chainStep struct {
	Stage curriculum.Stage
	Done  *curriculum.Decision // decided in this round
	Now   bool                 // waiting on it
}

func approvalChain(x curriculum.Version) []chainStep {
	var round []curriculum.Decision
	for i := len(x.Decisions) - 1; i >= 0; i-- {
		if x.Decisions[i].Outcome == curriculum.OutcomeSubmitted {
			round = x.Decisions[i:]
			break
		}
	}
	steps := []chainStep{{Stage: curriculum.StageDepartment}, {Stage: curriculum.StageViceDean}, {Stage: curriculum.StageDean}, {Stage: curriculum.StageSenate}}
	for i := range steps {
		for j := range round {
			if round[j].Stage == steps[i].Stage {
				d := round[j]
				steps[i].Done = &d
			}
		}
		steps[i].Now = curriculum.StageOf(x.Status) == steps[i].Stage
	}
	return steps
}

func decisionText(v web.View, d curriculum.Decision) string {
	return v.T("web.curr.outcome." + string(d.Outcome))
}

func decisionWhen(v web.View, t time.Time) string { return shortDate(v, t) }
