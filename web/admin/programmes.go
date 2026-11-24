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

	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/programme"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Programmes (US-M02, Admin Flows A-07, Paper P1-07): what can be studied, each
// owned by a department, with its curriculum versions. The list (status tabs, search, faculty,
// department and cycle filters, which curriculum is in force and what is in approval), the New
// programme drawer, and a programme's page: Overview (key facts, Edit, the Dean's Activate,
// Close and Retire, Delete a draft), Curriculum (curriculum.go), Approvals and History. The HOD
// and the faculty's Vice-Dean for programmes manage (programme.manage), the Dean approves
// (programme.approve); everyone signed in reads. The rules are programme.Service's.

// ---------- the list ----------

type programmesPage struct {
	Rows   []progListRow
	Counts map[string]int

	Show      string
	T         web.Table
	Tabs      []c.Tab
	Search    c.SearchProps
	FilterBar c.FilterBarProps
	Pager     c.PagerProps

	Waiting    []curriculum.View // versions whose current stage the caller decides
	InApproval int               // versions waiting on any approver
	NoCurr     int               // active programmes without an approved curriculum

	Manage bool
	New    *progForm
	Flash  string
}

type progListRow struct {
	P       programme.Programme
	Dept    dept
	InForce *curriculum.View // the approved version in force (or approved for a later intake)
	Open    *curriculum.View // a newer version still being built or approved
}

func (h *handlers) programmesList(w http.ResponseWriter, r *http.Request) {
	h.renderProgrammes(w, r, http.StatusOK, nil)
}

func (h *handlers) renderProgrammes(w http.ResponseWriter, r *http.Request, status int, nf *progForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.progs.title")
	all, err := h.allProgrammes(ctx, programme.Filter{})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	versions, err := h.allVersions(ctx, curriculum.Filter{})
	if err != nil {
		h.problem(w, r, err)
		return
	}
	ds, byID := h.depts(ctx, v)
	p := programmesPage{Counts: map[string]int{}, T: web.TableOf(r.URL)}
	p.T.Path = "/admin/programmes"
	for _, k := range []string{"new", "done"} {
		p.T.Query.Del(k)
	}
	if r.Method != http.MethodGet {
		p.T.Query, p.T.Page = url.Values{}, 1
	}
	p.Show = p.T.Get("status")
	switch programme.Status(p.Show) {
	case programme.StatusActive, programme.StatusDraft, programme.StatusClosed, programme.StatusRetired:
	default:
		p.Show = "all"
	}

	// per programme: the version in force and the newest one still open
	inForce, open := map[uuid.UUID]*curriculum.View{}, map[uuid.UUID]*curriculum.View{}
	for i := range versions {
		x := &versions[i]
		if x.Status.InReview() {
			p.InApproval++
			if h.d.Curricula.CanDecide(ctx, x.Version) {
				p.Waiting = append(p.Waiting, *x)
			}
		}
		switch {
		case x.Status == curriculum.StatusApproved && x.Phase != curriculum.PhaseSuperseded:
			if cur := inForce[x.ProgrammeID]; cur == nil || cur.Phase == curriculum.PhaseApproved && x.Phase == curriculum.PhaseActive {
				inForce[x.ProgrammeID] = x
			}
		case x.Status != curriculum.StatusApproved:
			if cur := open[x.ProgrammeID]; cur == nil || x.Number > cur.Number {
				open[x.ProgrammeID] = x
			}
		}
	}

	search := strings.ToLower(p.T.Get("q"))
	facCounts, deptCounts, cycleCounts := map[string]int{}, map[string]int{}, map[string]int{}
	var rows []progListRow
	for _, pr := range all {
		p.Counts["all"]++
		p.Counts[string(pr.Status)]++
		if pr.Status == programme.StatusActive && inForce[pr.ID] == nil {
			p.NoCurr++
		}
		if p.Show != "all" && string(pr.Status) != p.Show {
			continue
		}
		if search != "" && !strings.HasPrefix(strings.ToLower(pr.Code), search) &&
			!strings.Contains(strings.ToLower(pr.NameEN+" "+pr.NameFR), search) {
			continue
		}
		d := byID[pr.DepartmentID]
		fac, dep, cyc := d.FacultyID.String(), d.ID.String(), string(pr.Cycle)
		facCounts[fac]++
		deptCounts[dep]++
		cycleCounts[cyc]++
		if f := p.T.Get("faculty"); f != "" && f != fac {
			continue
		}
		if f := p.T.Get("dept"); f != "" && f != dep {
			continue
		}
		if f := p.T.Get("cycle"); f != "" && f != cyc {
			continue
		}
		rows = append(rows, progListRow{P: pr, Dept: d, InForce: inForce[pr.ID], Open: open[pr.ID]})
	}
	facFilter := web.Filter{Key: "faculty", Label: v.T("web.progs.col.faculty")}
	deptFilter := web.Filter{Key: "dept", Label: v.T("web.progs.col.department")}
	seenFac := map[uuid.UUID]bool{}
	for _, d := range ds {
		if n := facCounts[d.FacultyID.String()]; !seenFac[d.FacultyID] && (n > 0 || p.T.Get("faculty") == d.FacultyID.String()) {
			seenFac[d.FacultyID] = true
			facFilter.Options = append(facFilter.Options, web.FilterValue{Value: d.FacultyID.String(), Label: d.Faculty, Count: n})
		}
		if n := deptCounts[d.ID.String()]; n > 0 || p.T.Get("dept") == d.ID.String() {
			deptFilter.Options = append(deptFilter.Options, web.FilterValue{Value: d.ID.String(), Label: d.Name, Count: n})
		}
	}
	cycleFilter := web.Filter{Key: "cycle", Label: v.T("web.progs.col.cycle")}
	for _, cy := range []programme.Cycle{programme.CycleLicence, programme.CycleMaster, programme.CycleDoctorat} {
		if n := cycleCounts[string(cy)]; n > 0 || p.T.Get("cycle") == string(cy) {
			cycleFilter.Options = append(cycleFilter.Options, web.FilterValue{Value: string(cy), Label: v.T("web.structure.progs.cycle." + string(cy)), Count: n})
		}
	}
	p.Rows = web.Slice(&p.T, rows)
	p.Pager = p.T.Pager(v, len(rows), len(p.Rows))
	p.FilterBar = p.T.Filters(v, v.T(plural(len(rows), "web.progs.match_one", "web.progs.match")), len(rows), facFilter, deptFilter, cycleFilter)
	p.Search = c.SearchProps{Action: p.T.Path, Value: p.T.Get("q"), Placeholder: v.T("web.progs.search"), Hidden: p.T.Keep("q")}
	for _, s := range []string{"all", "active", "draft", "closed", "retired"} {
		val := s
		if s == "all" {
			val = ""
		}
		p.Tabs = append(p.Tabs, c.Tab{Label: v.T("web.progs.tab." + s), Href: p.T.Href("status", val),
			Count: web.Number(v, p.Counts[s]), Active: p.Show == s})
	}

	opts := deptChoices(ds, func(id uuid.UUID) bool { return h.d.Programmes.CanManage(ctx, id) })
	p.Manage = len(opts) > 0
	switch {
	case !p.Manage:
	case nf != nil:
		p.New = nf
	case r.URL.Query().Get("new") == "1":
		p.New = newProgForm()
		if len(opts) == 1 {
			p.New.Dept = opts[0].Value
		}
	}
	if p.New != nil {
		p.New.Depts = opts
	}
	if r.URL.Query().Get("done") == "deleted" {
		p.Flash = v.T("web.progs.deleted")
	}
	web.Render(w, r, status, v, programmesView(v, h.academicsShell(r, v, "programmes"), p))
}

func programmesHref(p programmesPage, extra string) string {
	u := p.T.Href()
	if extra == "" {
		return u
	}
	if strings.Contains(u, "?") {
		return u + "&" + extra
	}
	return u + "?" + extra
}

// ---------- the form (New programme, Edit) ----------

type progForm struct {
	Code, Dept      string
	NameEN, NameFR  string
	QualEN, QualFR  string
	Cycle, Mode     string
	Levels, Credits string
	MinSem, MaxSem  string
	Version         int
	Structural      bool // cycle, levels, credits and limits can change (a draft)
	Depts           []c.Option
	Errs            map[string]string
	Alert           string
}

func newProgForm() *progForm {
	return &progForm{Cycle: string(programme.CycleLicence), Mode: string(programme.ModeFullTime), Levels: "3", Credits: "180",
		Structural: true, Errs: map[string]string{}}
}

func progFormOf(x programme.Programme) *progForm {
	f := &progForm{Code: x.Code, Dept: x.DepartmentID.String(), NameEN: x.NameEN, NameFR: x.NameFR, QualEN: x.QualEN,
		QualFR: x.QualFR, Cycle: string(x.Cycle), Mode: string(x.Mode), Levels: strconv.Itoa(x.Levels),
		Credits: strconv.Itoa(x.TotalCredits), Version: x.Version, Structural: x.Status == programme.StatusDraft,
		Errs: map[string]string{}}
	if x.MinSemesterCredits != nil {
		f.MinSem = strconv.Itoa(*x.MinSemesterCredits)
	}
	if x.MaxSemesterCredits != nil {
		f.MaxSem = strconv.Itoa(*x.MaxSemesterCredits)
	}
	return f
}

func readProgForm(v web.View, r *http.Request) (*progForm, programme.Details) {
	f := &progForm{Code: strings.TrimSpace(r.PostFormValue("code")), Dept: r.PostFormValue("dept"),
		NameEN: r.PostFormValue("name_en"), NameFR: r.PostFormValue("name_fr"), QualEN: r.PostFormValue("qual_en"),
		QualFR: r.PostFormValue("qual_fr"), Cycle: r.PostFormValue("cycle"), Mode: r.PostFormValue("mode"),
		Levels: strings.TrimSpace(r.PostFormValue("levels")), Credits: strings.TrimSpace(r.PostFormValue("credits")),
		MinSem: strings.TrimSpace(r.PostFormValue("min_sem")), MaxSem: strings.TrimSpace(r.PostFormValue("max_sem")),
		Structural: r.PostFormValue("structural") != "", Errs: map[string]string{}}
	f.Version, _ = strconv.Atoi(r.PostFormValue("version"))
	num := func(key, raw string) int {
		n, err := strconv.Atoi(raw)
		if err != nil {
			f.Errs[key] = v.T("web.progs.invalid." + key)
		}
		return n
	}
	opt := func(raw string) *int {
		if raw == "" {
			return nil
		}
		n := num("limits", raw)
		return &n
	}
	d := programme.Details{NameEN: f.NameEN, NameFR: f.NameFR, QualEN: f.QualEN, QualFR: f.QualFR,
		Cycle: programme.Cycle(f.Cycle), Mode: programme.Mode(f.Mode), MinSemesterCredits: opt(f.MinSem), MaxSemesterCredits: opt(f.MaxSem)}
	if f.Structural {
		d.Levels, d.TotalCredits = num("levels", f.Levels), num("credits", f.Credits)
	}
	return f, d
}

// progError puts a refusal on its field when it names one, else in the alert.
func progError(v web.View, err error, f *progForm) {
	var e *apperr.Error
	if errors.As(err, &e) {
		switch e.Code {
		case "programme.invalid_code", "programme.code_taken":
			f.Errs["code"] = v.T(string(e.Code))
			return
		case "programme.unknown_department":
			f.Errs["dept"] = v.T(string(e.Code))
			return
		}
		field, _ := e.Params["field"].(string)
		key := map[string]string{"nameEn": "name", "nameFr": "name", "qualificationEn": "qual", "qualificationFr": "qual",
			"cycle": "cycle", "mode": "mode", "levels": "levels", "totalCredits": "credits",
			"minSemesterCredits": "limits", "maxSemesterCredits": "limits"}[field]
		if key != "" {
			f.Errs[key] = v.T("web.progs.invalid." + key)
			return
		}
	}
	f.Alert = message(v.Locale, err)
}

// createProgramme adds a programme from the New programme drawer, then opens it.
func (h *handlers) createProgramme(w http.ResponseWriter, r *http.Request) {
	v := web.NewView(r, "web.progs.title")
	f, d := readProgForm(v, r)
	f.Structural = true
	d.Levels, _ = strconv.Atoi(f.Levels)
	d.TotalCredits, _ = strconv.Atoi(f.Credits)
	if _, err := strconv.Atoi(f.Levels); err != nil {
		f.Errs["levels"] = v.T("web.progs.invalid.levels")
	}
	if _, err := strconv.Atoi(f.Credits); err != nil {
		f.Errs["credits"] = v.T("web.progs.invalid.credits")
	}
	dep, derr := uuid.Parse(f.Dept)
	if derr != nil {
		f.Errs["dept"] = v.T("web.progs.invalid.dept")
	}
	if len(f.Errs) == 0 {
		x, err := h.d.Programmes.Create(r.Context(), dep, f.Code, d)
		if err == nil {
			redirect(w, r, "/admin/programmes/"+x.ID.String()+"?done=created")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		progError(v, err, f)
	}
	w.Header().Set("HX-Replace-Url", "/admin/programmes?new=1")
	h.renderProgrammes(w, r, http.StatusUnprocessableEntity, f)
}

// ---------- one programme ----------

type programmePage struct {
	P       programme.Programme
	Dept    dept
	Contrib []dept
	Tab     string // overview, curriculum, approvals, history
	Manage  bool   // programme.manage on its department
	Approve bool   // programme.approve on its department

	Versions []curriculum.View // newest first, without contents
	InForce  *curriculum.View
	Curr     *currTab
	History  *historyTab
	Flash    string
	Alert    string

	Edit *progForm
	Do   string // activate, close, retire, delete: the confirm dialog
	Why  *retireForm
}

func (h *handlers) programmeRecord(w http.ResponseWriter, r *http.Request) {
	h.renderProgramme(w, r, http.StatusOK, programmeOverlay{})
}

// programmeOverlay is what a failed post puts back on the page.
type programmeOverlay struct {
	Edit  *progForm
	Do    string
	Why   *retireForm
	Curr  *currOverlay
	Alert string
}

func (h *handlers) renderProgramme(w http.ResponseWriter, r *http.Request, status int, o programmeOverlay) {
	ctx := r.Context()
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.progs.title")
	x, err := h.d.Programmes.Get(ctx, id)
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
	p := programmePage{P: x, Dept: byID[x.DepartmentID], Tab: q.Get("tab"), Alert: o.Alert,
		Manage: h.d.Programmes.CanManage(ctx, x.DepartmentID), Approve: h.d.Programmes.CanApprove(ctx, x.DepartmentID)}
	for _, cid := range x.Contributors {
		if d, ok := byID[cid]; ok {
			p.Contrib = append(p.Contrib, d)
		}
	}
	switch p.Tab {
	case "curriculum", "approvals", "history":
	default:
		p.Tab = "overview"
	}
	if p.Versions, err = h.allVersions(ctx, curriculum.Filter{ProgrammeID: &x.ID}); err != nil {
		h.problem(w, r, err)
		return
	}
	for i := range p.Versions {
		if p.Versions[i].Phase == curriculum.PhaseActive {
			p.InForce = &p.Versions[i]
		}
	}
	switch p.Tab {
	case "curriculum", "approvals":
		p.Curr = h.loadCurriculum(ctx, v, r, &p, o.Curr)
	case "history":
		p.History = h.programmeHistory(ctx, v, q, p)
	}
	switch done := q.Get("done"); {
	case done != "" && p.Tab == "curriculum":
		if key := "web.curr.done." + done; v.T(key) != key {
			p.Flash = v.T(key)
		}
	case done == "created":
		p.Flash = v.T("web.progs.created")
	case done == "saved":
		p.Flash = v.T("web.progs.saved")
	case done == "activate", done == "close", done == "retire":
		p.Flash = v.T("web.progs.done." + done)
	}
	switch {
	case o.Edit != nil:
		p.Edit = o.Edit
	case o.Do != "":
		p.Do, p.Why = o.Do, o.Why
	case q.Get("edit") == "1" && p.Manage && x.Status != programme.StatusRetired:
		p.Edit = progFormOf(x)
	case slices.Contains(p.allowedVerbs(), q.Get("do")):
		p.Do, p.Why = q.Get("do"), &retireForm{}
	}
	web.Render(w, r, status, v, programmeView(v, h.academicsShell(r, v, "programmes"), p))
}

// allowedVerbs are the status changes the caller may make now.
func (p programmePage) allowedVerbs() []string {
	var out []string
	s := p.P.Status
	if p.Approve && (s == programme.StatusDraft || s == programme.StatusClosed) {
		out = append(out, "activate")
	}
	if p.Approve && s == programme.StatusActive {
		out = append(out, "close")
	}
	if p.Approve && (s == programme.StatusActive || s == programme.StatusClosed) {
		out = append(out, "retire")
	}
	if p.Manage && s == programme.StatusDraft {
		out = append(out, "delete")
	}
	return out
}

func (h *handlers) programmeHistory(ctx context.Context, v web.View, q url.Values, p programmePage) *historyTab {
	t := &historyTab{CanRead: h.d.Curricula.CanReadHistory(ctx, p.P.DepartmentID)}
	if !t.CanRead {
		return t
	}
	ids := make([]uuid.UUID, 0, len(p.Versions))
	for _, x := range p.Versions {
		ids = append(ids, x.ID)
	}
	before := parseCursor(q.Get("before"))
	t.Newer = before != nil
	es, err := h.d.Curricula.History(ctx, p.P.ID, p.P.DepartmentID, ids, before, unitHistoryPage+1)
	if err != nil {
		t.Failed = true
		return t
	}
	if len(es) > unitHistoryPage {
		es = es[:unitHistoryPage]
		t.Older = "/admin/programmes/" + p.P.ID.String() + "?tab=history&before=" + formatCursor(es[len(es)-1].Next())
	}
	t.Rows = academicHistoryRows(v, es)
	return t
}

func (h *handlers) programmeShown(r *http.Request) string {
	return "/admin/programmes/" + r.PathValue("id")
}

// editProgramme saves the Edit drawer. Cycle, levels, credits and limits change only on a draft.
func (h *handlers) editProgramme(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.progs.title")
	f, d := readProgForm(v, r)
	if len(f.Errs) == 0 {
		ch := programme.Changes{NameEN: &d.NameEN, NameFR: &d.NameFR, QualEN: &d.QualEN, QualFR: &d.QualFR, Mode: &d.Mode}
		if f.Structural {
			ch.Cycle, ch.Levels, ch.TotalCredits = &d.Cycle, &d.Levels, &d.TotalCredits
			ch.MinSemesterCredits, ch.MaxSemesterCredits = &d.MinSemesterCredits, &d.MaxSemesterCredits
		}
		_, err := h.d.Programmes.Update(r.Context(), id, f.Version, ch)
		if err == nil {
			redirect(w, r, h.programmeShown(r)+"?done=saved")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		progError(v, err, f)
	}
	w.Header().Set("HX-Replace-Url", h.programmeShown(r)+"?edit=1")
	h.renderProgramme(w, r, http.StatusUnprocessableEntity, programmeOverlay{Edit: f})
}

// programmeVerb activates, closes, retires or deletes a programme.
func (h *handlers) programmeVerb(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		web.NotFound(w, r)
		return
	}
	ctx := r.Context()
	v := web.NewView(r, "web.progs.title")
	verb, version := r.PathValue("verb"), formVersion(r)
	why := &retireForm{Reason: strings.TrimSpace(r.PostFormValue("reason"))}
	var err error
	switch verb {
	case "activate":
		_, err = h.d.Programmes.Activate(ctx, id, version)
	case "close", "retire":
		if why.Reason == "" {
			why.Error = v.T("web.progs.reason_required")
			break
		}
		if verb == "close" {
			_, err = h.d.Programmes.Close(ctx, id, version, why.Reason)
		} else {
			_, err = h.d.Programmes.Retire(ctx, id, version, why.Reason)
		}
	case "delete":
		if err = h.d.Programmes.Delete(ctx, id, version); err == nil {
			redirect(w, r, "/admin/programmes?done=deleted")
			return
		}
	default:
		web.NotFound(w, r)
		return
	}
	if err == nil && why.Error == "" {
		redirect(w, r, h.programmeShown(r)+"?done="+verb)
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	if err != nil {
		why.Error = message(v.Locale, err)
	}
	w.Header().Set("HX-Replace-Url", h.programmeShown(r)+"?do="+verb)
	h.renderProgramme(w, r, http.StatusUnprocessableEntity, programmeOverlay{Do: verb, Why: why})
}

// durationText is "3 years · 6 semesters".
func durationText(v web.View, levels int) string {
	return strconvReplace(v.T(plural(levels, "web.progs.duration_one", "web.progs.duration")), "{n}", strconv.Itoa(levels),
		"{s}", strconv.Itoa(levels*curriculum.SemestersPerLevel))
}

// limitsText is the semester credit limits, or that the academic rules set them.
func limitsText(v web.View, x programme.Programme) string {
	lo, hi := "—", "—"
	if x.MinSemesterCredits != nil {
		lo = strconv.Itoa(*x.MinSemesterCredits)
	}
	if x.MaxSemesterCredits != nil {
		hi = strconv.Itoa(*x.MaxSemesterCredits)
	}
	if lo == "—" && hi == "—" {
		return v.T("web.progs.limits_default")
	}
	return strconvReplace(v.T("web.progs.limits_text"), "{min}", lo, "{max}", hi)
}

// progInitials is the programme's badge: the code's last part (BSC-CSC → CSC).
func progInitials(code string) string {
	parts := strings.Split(code, "-")
	s := parts[len(parts)-1]
	if len(s) > 4 {
		s = s[:4]
	}
	return s
}
