package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/tenancy"
	"unisys/web"
	c "unisys/web/components"
)

// Academics → Structure → Faculties & departments (A-03, Paper P0-03): the faculties list,
// every department, the org chart, a faculty's page with its departments, and the drawers and
// dialogs that create, edit, move, archive and appoint. Anyone signed in browses the structure;
// what they can change follows the services' rights:
//   - the registrar manages units (the system administrator too while the school is onboarding);
//   - the Vice-Chancellor approves or refuses proposed faculties;
//   - heads: the system administrator appoints directly; the registrar proposes once live, and
//     the faculty's Dean (head of department) or the VC (Dean) confirms.
//
// Overlays open from the URL (?new=1, ?add=1, ?appoint=<unit> …), so they work without JavaScript
// and a failed form re-renders with the overlay open.

// ---------- what the caller may do ----------

type rights struct {
	Manage     bool // create, edit, archive units
	Approve    bool // approve or refuse proposed faculties
	Assign     bool // appoint heads directly (system administrator)
	Propose    bool // propose heads (registrar, once live)
	Onboarding bool // the school isn't live yet
	Me         uuid.UUID
}

// Appoint: the caller can name a head one way or the other.
func (r rights) Appoint() bool { return r.Assign || r.Propose }

func (h *handlers) rightsFor(ctx context.Context) rights {
	t, _ := tenancy.From(ctx)
	a, _ := actor.From(ctx)
	return rights{Manage: h.d.Units.CanManage(ctx), Approve: h.d.Units.CanApprove(ctx), Assign: h.d.Roles.CanAssign(ctx),
		Propose: h.d.Roles.CanProposeHeads(ctx), Onboarding: t.Status == tenancy.StatusOnboarding, Me: a.UserID}
}

// ---------- the page models ----------

type structurePage struct {
	R          rights
	S          orgunit.Structure
	Tab        string // faculties, departments, chart
	Show       string // faculties: active, proposed, archived, refused
	Q          string
	VacantOnly bool           // the org chart's "Show vacant only"
	Imported   int            // rows just imported (a success banner)
	Faculties  []orgunit.Node // this page of the Faculties tab
	Rows       []deptRow      // this page of the Departments tab
	Total      int            // rows matching the tab's search and filters
	Counts     map[string]int // faculties by status, and active departments (the view tabs)
	ShowCounts map[string]int // the Faculties tab's status tabs, with the search and filters
	Table      web.Table
	FilterBar  c.FilterBarProps
	Pager      c.PagerProps
	NotReady   []orgunit.Node
	VC         string
	Campuses   []c.Option
	New        *unitForm          // the New faculty drawer
	Bulk       *c.BulkProps       // the Proposed tab, for who may approve: approve or refuse many at once; or head appointments
	Heads      *headActs          // set when Bulk is for head appointments (the tick box is the appointment's)
	Report     *c.BulkReportProps // what a bulk action just did
}

type deptRow struct {
	D       orgunit.Node
	Faculty orgunit.Node
}

type facultyPage struct {
	R      rights
	F      orgunit.Node
	Show   string // active, archived
	Q      string
	Glance bool
	Depts  []orgunit.Node // this page of them
	Total  int            // departments matching the search and filters
	Vacant int            // of them, head posts to fill
	Counts map[string]int // departments by status (the Departments tab's count)
	// The departments table: its status tabs' counts (with the search and filters), state, chips, pager.
	ShowCounts map[string]int
	Table      web.Table
	FilterBar  c.FilterBarProps
	Pager      c.PagerProps
	Faculty    []orgunit.Node // every active faculty (moving a department)
	Campus     string         // the faculty's campus, by name
	ToMe       map[uuid.UUID]bool
	By         string // a proposed faculty's proposer, by name
	Note       string // what didn't work after creating a unit (?note=)
	Campuses   []c.Option

	// The tab showing (faculty_tabs.go): "" is Departments; only the active one is loaded.
	Tab      string
	Overview *overviewTab
	Staff    *staffTab
	Progs    *progTab
	History  *historyTab

	Add         *unitForm
	Edit        *unitForm
	EditDept    *unitForm
	Appoint     *appointForm
	Appointment *appointmentView
	Archive     *archiveView
	Move        *moveForm
	Refuse      *reasonForm

	Bulk   *c.BulkProps       // the departments' head appointments the caller may act on
	Heads  *headActs          // with Bulk
	Report *c.BulkReportProps // what a bulk action just did
}

// unitForm is a faculty or department being created or edited; with a head when appointing one.
type unitForm struct {
	ID, Version                 string
	NameEN, NameFR, Code, Type  string
	Established, Colour, Campus string
	Head                        *headPick
	Errs                        map[string]string
	Alert                       string
}

// headPick is the person picker shared by the drawers: search, results, the one picked.
type headPick struct {
	Q      string
	People []roles.Person
	Picked *roles.Person
	From   string
	Years  string // term length: 1 to 5, or "" open-ended
	Reason string
}

type appointForm struct {
	Unit   orgunit.Node
	Role   string // dean or hod
	Head   *headPick
	Direct bool   // the system administrator appoints; otherwise it's a proposal
	Who    string // who confirms a proposal
	Errs   map[string]string
	Alert  string
}

type appointmentView struct {
	A        roles.Appointment
	Unit     orgunit.Node
	By       string
	Who      string // who confirms
	Decide   bool   // the caller may confirm or decline
	Withdraw bool
	Errs     map[string]string
	Alert    string
	Reason   string
}

type archiveView struct {
	Unit     orgunit.Node
	Faculty  bool
	Blockers []blocker
	Errs     map[string]string
	Alert    string
	Reason   string
}

type blocker struct {
	Label string
	N     int
}

type moveForm struct {
	Dept  orgunit.Node
	To    string
	Errs  map[string]string
	Alert string
}

type reasonForm struct {
	Reason string
	Errs   map[string]string
	Alert  string
}

// ---------- the list: faculties, departments, org chart ----------

func (h *handlers) structureList(w http.ResponseWriter, r *http.Request) {
	h.renderStructure(w, r, http.StatusOK, nil)
}

func (h *handlers) renderStructure(w http.ResponseWriter, r *http.Request, status int, form *unitForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.structure.title")
	q := r.URL.Query()
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if q.Get("show") == "notready" { // the old address of "Not ready" (now a filter)
		q.Del("show")
		q.Set("setup", "notready")
		r.URL.RawQuery = q.Encode()
	}
	p := structurePage{R: h.rightsFor(ctx), S: s, Tab: q.Get("tab"), VacantOnly: q.Get("vacant") == "1", Counts: map[string]int{}}
	p.Imported, _ = strconv.Atoi(q.Get("imported"))
	if p.Tab != "departments" && p.Tab != "chart" {
		p.Tab = "faculties"
	}
	var depts []deptRow
	for _, f := range s.Faculties {
		p.Counts[string(f.Status)]++
		if f.Status == orgunit.StatusActive && !f.Ready() {
			p.NotReady = append(p.NotReady, f)
		}
		for _, d := range f.Departments {
			if d.Status == orgunit.StatusActive {
				p.Counts["departments"]++
				depts = append(depts, deptRow{D: d, Faculty: f})
			}
		}
	}
	switch p.Tab {
	case "faculties":
		p.facultiesTable(v, tableOf(r.URL, "/admin/structure", "show", "setup", "dean", "type"))
	case "departments":
		p.departmentsTable(v, tableOf(r.URL, "/admin/structure", "tab", "faculty", "head"), depts)
	}
	if p.Tab != "chart" && p.Bulk == nil {
		acts := h.headActsFor(ctx, p.R, s)
		var rows []orgunit.Node
		form := "faculties-bulk"
		if p.Tab == "faculties" {
			rows = p.Faculties
		} else {
			form = "departments-bulk"
			for _, x := range p.Rows {
				rows = append(rows, x.D)
			}
		}
		if p.Bulk = headBulk(v, p.Table, form, "/admin/structure/bulk", acts, rows); p.Bulk != nil {
			p.Heads = &acts
		}
	}
	if p.Tab == "chart" {
		p.VC = h.holderName(ctx, "vice_chancellor")
	}
	p.Campuses = campusOptions(ctx, h, v)
	p.Report = web.BulkReportOf(r)
	if form != nil {
		p.New = form
	} else if q.Get("new") == "1" && p.R.Manage {
		p.New = h.unitFormFrom(ctx, q, "")
	}
	web.Render(w, r, status, v, structurePageView(v, h.academicsShell(r, v, "structure"), p))
}

// facultiesTable filters and pages the Faculties tab: status (the filter tabs, Active by
// default), setup, Dean, type (when the school has both faculties and schools), and the search.
func (p *structurePage) facultiesTable(v web.View, t web.Table) {
	ft := withDefault(t, "show", string(orgunit.StatusActive))
	p.Table, p.Q, p.Show = t, t.Get("q"), ft.Get("show")
	rows, opts := facets(ft, p.S.Faculties, func(f orgunit.Node) bool { return matches(p.Q, f.Code, f.NameEN, f.NameFR) },
		[]string{"show", "setup", "dean", "type"}, func(f orgunit.Node, k string) (string, string) {
			switch k {
			case "show":
				return string(f.Status), ""
			case "setup":
				if f.Status != orgunit.StatusActive {
					return "", ""
				}
				if f.Ready() {
					return "ready", v.T("web.structure.state.ready")
				}
				return "notready", v.T("web.structure.filter.notready")
			case "dean":
				return headState(v, f)
			}
			return string(f.Type), v.T("web.access.kind." + string(f.Type))
		})
	p.ShowCounts = map[string]int{}
	for _, o := range opts["show"] {
		p.ShowCounts[o.Value] = o.Count
	}
	fs := []web.Filter{
		{Key: "setup", Label: v.T("web.structure.col.setup"), Options: ordered(nonEmpty(opts["setup"]), "ready", "notready")},
		{Key: "dean", Label: v.T("web.structure.col.dean"), Options: ordered(nonEmpty(opts["dean"]), "filled", "pending", "vacant")},
	}
	if types := nonEmpty(opts["type"]); len(types) > 1 || t.Get("type") != "" {
		fs = append(fs, web.Filter{Key: "type", Label: v.T("web.access.col.type"), Options: types})
	}
	p.Total = len(rows)
	p.Faculties = web.Slice(&p.Table, rows)
	p.FilterBar = p.Table.Filters(v, v.T(plural(len(rows), "web.structure.match_faculty", "web.structure.match_faculties")), len(rows), fs...)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Faculties))
	if p.Show == string(orgunit.StatusProposed) && p.R.Approve && len(p.Faculties) > 0 {
		p.Bulk = &c.BulkProps{Form: "faculties-bulk", Action: "/admin/structure/bulk", Hidden: p.Table.Bulk(v),
			Selected: v.T("web.table.selected"), ClearLabel: v.T("web.table.clear_selection"),
			Actions: []c.BulkAction{
				{Label: v.T("web.structure.approve"), Value: "approve"},
				{Label: v.T("web.structure.refuse"), Value: "refuse", Danger: true, Confirm: v.T("web.structure.bulk.refuse_body"),
					Reason: v.T("web.table.reason"), Submit: v.T("web.structure.bulk.refuse_submit")},
			}}
	}
}

// departmentsTable filters and pages the Departments tab (active departments): by faculty,
// head of department, and the search.
func (p *structurePage) departmentsTable(v web.View, t web.Table, all []deptRow) {
	p.Table, p.Q = t, t.Get("q")
	rows, opts := facets(t, all, func(x deptRow) bool {
		return matches(p.Q, x.D.Code, x.D.NameEN, x.D.NameFR, x.Faculty.Code, x.Faculty.NameEN, x.Faculty.NameFR)
	}, []string{"faculty", "head"}, func(x deptRow, k string) (string, string) {
		if k == "faculty" {
			return x.Faculty.ID.String(), x.Faculty.Code + " · " + x.Faculty.Name(v.Locale)
		}
		return headState(v, x.D)
	})
	fs := []web.Filter{
		{Key: "faculty", Label: v.T("web.structure.col.faculty"), Options: opts["faculty"]},
		{Key: "head", Label: v.T("web.structure.col.hod"), Options: ordered(nonEmpty(opts["head"]), "filled", "pending", "vacant")},
	}
	p.Total = len(rows)
	p.Rows = web.Slice(&p.Table, rows)
	p.FilterBar = p.Table.Filters(v, v.T(plural(len(rows), "web.structure.match_department", "web.structure.match_departments")), len(rows), fs...)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Rows))
}

// deptTable filters and pages a faculty's departments: status (the filter tabs, Active by
// default), head of department, and the search.
func (p *facultyPage) deptTable(v web.View, t web.Table) {
	ft := withDefault(t, "show", p.Show)
	p.Table = t
	rows, opts := facets(ft, p.F.Departments, func(d orgunit.Node) bool { return matches(p.Q, d.Code, d.NameEN, d.NameFR) },
		[]string{"show", "head"}, func(d orgunit.Node, k string) (string, string) {
			if k == "show" {
				return string(d.Status), ""
			}
			return headState(v, d)
		})
	p.ShowCounts = map[string]int{}
	for _, o := range opts["show"] {
		p.ShowCounts[o.Value] = o.Count
	}
	head := web.Filter{Key: "head", Label: v.T("web.structure.col.hod"), Options: ordered(nonEmpty(opts["head"]), "filled", "pending", "vacant")}
	p.Total, p.Vacant = len(rows), vacantPosts(rows)
	p.Depts = web.Slice(&p.Table, rows)
	p.FilterBar = p.Table.Filters(v, v.T(plural(len(rows), "web.structure.match_department", "web.structure.match_departments")), len(rows), head)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Depts))
}

// headState is a unit's head post for the filters: filled, pending (waiting for confirmation)
// or vacant; "" for a unit that isn't active.
func headState(v web.View, n orgunit.Node) (string, string) {
	switch {
	case n.Status != orgunit.StatusActive:
		return "", ""
	case n.Head != nil:
		return "filled", v.T("web.structure.head.filled")
	case n.Pending != nil:
		return "pending", v.T("web.structure.head.pending")
	}
	return "vacant", v.T("web.structure.vacant")
}

// nonEmpty drops the option for rows a filter doesn't apply to.
func nonEmpty(opts []web.FilterValue) []web.FilterValue {
	out := make([]web.FilterValue, 0, len(opts))
	for _, o := range opts {
		if o.Value != "" {
			out = append(out, o)
		}
	}
	return out
}

// withDefault is t with key set to val when the query doesn't say: the filter a tab row applies
// without a parameter (Active). Links still come from t, so the default stays out of the URL.
func withDefault(t web.Table, key, val string) web.Table {
	if t.Get(key) != "" {
		return t
	}
	q := url.Values{}
	for k, vs := range t.Query {
		q[k] = vs
	}
	q.Set(key, val)
	t.Query = q
	return t
}

// holderName is who holds an institution-wide role today ("" when nobody, or not allowed to see).
func (h *handlers) holderName(ctx context.Context, role string) string {
	hs, err := h.d.Roles.Holders(ctx, roles.Filter{Role: role, State: "active"}, 1)
	if err != nil || len(hs) == 0 {
		return ""
	}
	return hs[0].Name()
}

// unitFormFrom reads a drawer's fields from the query (re-rendering after a person search) or a
// posted form. role is "dean" or "hod" when the drawer can appoint a head, "" otherwise.
func (h *handlers) unitFormFrom(ctx context.Context, vals url.Values, role string) *unitForm {
	f := &unitForm{
		ID:          vals.Get("id"),
		Version:     vals.Get("version"),
		NameEN:      vals.Get("nameEn"),
		NameFR:      vals.Get("nameFr"),
		Code:        strings.ToUpper(strings.TrimSpace(vals.Get("code"))),
		Type:        vals.Get("type"),
		Established: vals.Get("established"),
		Colour:      vals.Get("colour"),
		Campus:      vals.Get("campus"),
		Errs:        map[string]string{},
	}
	if f.Type == "" {
		f.Type = string(orgunit.TypeFaculty)
	}
	f.Head = h.headPickFrom(ctx, vals)
	return f
}

func (h *handlers) headPickFrom(ctx context.Context, vals url.Values) *headPick {
	p := &headPick{
		Q:      strings.TrimSpace(vals.Get("who")),
		From:   vals.Get("from"),
		Years:  vals.Get("years"),
		Reason: vals.Get("reason"),
	}
	if p.From == "" {
		p.From = time.Now().Format(time.DateOnly)
	}
	if !vals.Has("years") {
		p.Years = "3"
	}
	if id, err := uuid.Parse(vals.Get("head")); err == nil {
		p.Picked = h.person(ctx, id)
	}
	if p.Q != "" && p.Picked == nil {
		p.People, _, _ = h.d.Roles.People(ctx, p.Q, nil, 8)
	}
	return p
}

// term turns a picked head's start and length into dates; field names the bad one.
func (p *headPick) term() (*time.Time, *time.Time, string) {
	from, _, bad := dates(p.From, "")
	if bad != "" {
		return nil, nil, "from"
	}
	if from == nil {
		now := time.Now()
		from = &now
	}
	n, err := strconv.Atoi(p.Years)
	if err != nil || n < 1 || n > 5 {
		return from, nil, ""
	}
	to := from.AddDate(n, 0, 0)
	return from, &to, ""
}

// createFaculty is the New faculty drawer. While onboarding it can also appoint the Dean.
func (h *handlers) createFaculty(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	v := web.NewView(r, "web.structure.title")
	f := h.unitFormFrom(ctx, r.PostForm, "dean")
	if searching(r) { // the person search, posted with the rest of the drawer
		w.Header().Set("HX-Replace-Url", "/admin/structure?new=1")
		h.renderStructure(w, r, http.StatusOK, f)
		return
	}
	d, bad := details(f)
	if bad != "" {
		f.Errs[bad] = v.T("web.structure.invalid." + bad)
		h.failStructure(w, r, f, "/admin/structure?new=1")
		return
	}
	u, err := h.d.Units.CreateFaculty(ctx, orgunit.Type(f.Type), f.Code, f.NameEN, f.NameFR, d)
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, f.Errs, &f.Alert)
		h.failStructure(w, r, f, "/admin/structure?new=1")
		return
	}
	to := "/admin/structure/" + u.ID.String()
	if note := h.afterCreate(ctx, v, u, f, "dean"); note != "" {
		to += "?note=" + url.QueryEscape(note)
	}
	redirect(w, r, to)
}

// searching: the drawer was posted to look for a person, with Find, or with Enter while a name
// is typed and nobody is picked yet (Enter otherwise saves).
func searching(r *http.Request) bool {
	return r.PostFormValue("do") == "search" ||
		(strings.TrimSpace(r.PostFormValue("who")) != "" && r.PostFormValue("head") == "")
}

// afterCreate puts a new unit on its campus and appoints its head; it returns what didn't work
// (the unit is created either way).
func (h *handlers) afterCreate(ctx context.Context, v web.View, u orgunit.Unit, f *unitForm, role string) string {
	var notes []string
	if id, err := uuid.Parse(f.Campus); err == nil {
		if _, err := h.d.Campuses.SetUnitCampuses(ctx, u.ID, []uuid.UUID{id}); err != nil {
			notes = append(notes, v.T("web.structure.note.campus")+" "+message(v.Locale, err))
		}
	}
	if f.Head.Picked != nil && u.Status == orgunit.StatusActive {
		if err := h.appointHead(ctx, u.ID, role, f.Head); err != nil {
			notes = append(notes, v.T("web.structure.note.head")+" "+message(v.Locale, err))
		}
	}
	return strings.Join(notes, " ")
}

// appointHead names a head: directly for the system administrator, as a proposal otherwise.
func (h *handlers) appointHead(ctx context.Context, unit uuid.UUID, role string, p *headPick) error {
	from, to, _ := p.term()
	if h.d.Roles.CanAssign(ctx) {
		_, err := h.d.Roles.Assign(ctx, p.Picked.UserID, role, &unit, from, to, false, p.Reason)
		return err
	}
	_, err := h.d.Roles.ProposeHead(ctx, unit, role, p.Picked.UserID, from, to, p.Reason)
	return err
}

func (h *handlers) failStructure(w http.ResponseWriter, r *http.Request, f *unitForm, back string) {
	w.Header().Set("HX-Replace-Url", back)
	h.renderStructure(w, r, http.StatusUnprocessableEntity, f)
}

// formError puts a service error on its field, or in the overlay's alert.
func (h *handlers) formError(v web.View, err error, errs map[string]string, alert *string) {
	if fe := fieldErrors(v.Locale, err); fe != nil {
		for k, m := range fe {
			errs[k] = m
		}
		return
	}
	switch code := errCode(err); code {
	case "orgunit.code_taken", "orgunit.invalid_code":
		errs["code"] = message(v.Locale, err)
	default:
		*alert = message(v.Locale, err)
	}
}

// details reads the founding date and colour; bad names a field that isn't valid.
func details(f *unitForm) (orgunit.Details, string) {
	d := orgunit.Details{Colour: f.Colour}
	if f.Established != "" {
		t, err := time.Parse(time.DateOnly, f.Established)
		if err != nil {
			return d, "established"
		}
		d.Established = &t
	}
	return d, ""
}

// ---------- one faculty ----------

func (h *handlers) facultyView(w http.ResponseWriter, r *http.Request) {
	h.renderFaculty(w, r, http.StatusOK, nil)
}

// overlay is a form posted back with errors: it replaces the one the URL would open.
type overlay struct {
	add, edit, editDept *unitForm
	appoint             *appointForm
	appointment         *appointmentView
	archive             *archiveView
	move                *moveForm
	refuse              *reasonForm
}

func (h *handlers) renderFaculty(w http.ResponseWriter, r *http.Request, status int, o *overlay) {
	ctx := r.Context()
	v := web.NewView(r, "web.structure.title")
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	f, ok := s.Find(id)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	q := r.URL.Query()
	p := facultyPage{
		R:      h.rightsFor(ctx),
		F:      f,
		Show:   q.Get("show"),
		Q:      strings.TrimSpace(q.Get("q")),
		Glance: q.Get("glance") == "1",
		Counts: map[string]int{}, ToMe: map[uuid.UUID]bool{},
	}
	if p.Show != "archived" {
		p.Show = "active"
	}
	p.Note, p.Campuses = q.Get("note"), campusOptions(ctx, h, v)
	for _, d := range f.Departments {
		p.Counts[string(d.Status)]++
	}
	p.deptTable(v, tableOf(r.URL, facultyHref(p, ""), "show", "head", "glance"))
	acts := h.headActsFor(ctx, p.R, s)
	if p.Bulk = headBulk(v, p.Table, "depts-bulk", "/admin/structure/"+f.ID.String()+"/bulk", acts, p.Depts); p.Bulk != nil {
		p.Heads = &acts
	}
	p.Report = web.BulkReportOf(r)
	for _, x := range s.Faculties {
		if x.Status == orgunit.StatusActive && x.ID != f.ID {
			p.Faculty = append(p.Faculty, x)
		}
	}
	if cs, err := h.d.Campuses.UnitCampuses(ctx, f.ID); err == nil && len(cs) > 0 {
		p.Campus = cs[0].Name(v.Locale)
	}
	if f.ProposedBy != nil {
		if pp := h.person(ctx, *f.ProposedBy); pp != nil {
			p.By = pp.GivenNames + " " + pp.FamilyName
		}
	}
	if mine, err := h.d.Roles.Appointments(ctx, roles.AppointmentFilter{ToDecide: true}, 100); err == nil {
		for _, a := range mine {
			p.ToMe[a.ID] = true
		}
	}
	if o == nil {
		o = &overlay{}
	}
	h.loadTab(ctx, v, q, &p)
	h.openOverlays(ctx, v, q, &p, o)
	web.Render(w, r, status, v, facultyPageView(v, h.academicsShell(r, v, "structure"), p))
}

// openOverlays opens what the URL asks for, unless a posted form already supplies it.
func (h *handlers) openOverlays(ctx context.Context, v web.View, q url.Values, p *facultyPage, o *overlay) {
	f := p.F
	switch {
	case o.add != nil:
		p.Add = o.add
	case q.Get("add") == "1" && p.R.Manage && f.Status == orgunit.StatusActive:
		p.Add = h.unitFormFrom(ctx, q, "hod")
	}
	switch {
	case o.edit != nil:
		p.Edit = o.edit
	case q.Get("edit") == "1" && p.R.Manage:
		p.Edit = editForm(f.Unit, p.Campus)
		if cs, err := h.d.Campuses.UnitCampuses(ctx, f.ID); err == nil && len(cs) > 0 {
			p.Edit.Campus = cs[0].ID.String()
		}
	}
	if o.editDept != nil {
		p.EditDept = o.editDept
	} else if d, ok := findDept(f, q.Get("editdept")); ok && p.R.Manage {
		p.EditDept = editForm(d.Unit, "")
	}
	if o.appoint != nil {
		p.Appoint = o.appoint
	} else if id := q.Get("appoint"); id != "" && p.R.Appoint() {
		p.Appoint = h.appointFormFor(ctx, v, f, id, q)
	}
	if o.appointment != nil {
		p.Appointment = o.appointment
	} else if id, err := uuid.Parse(q.Get("appointment")); err == nil {
		p.Appointment = h.appointmentFor(ctx, v, f, id, p)
	}
	if o.archive != nil {
		p.Archive = o.archive
	} else if q.Get("archive") == "1" && p.R.Manage && f.Status == orgunit.StatusActive {
		p.Archive = archiveFor(v, f, true)
	} else if d, ok := findDept(f, q.Get("archivedept")); ok && p.R.Manage && d.Status == orgunit.StatusActive {
		p.Archive = archiveFor(v, d, false)
	}
	if o.move != nil {
		p.Move = o.move
	} else if d, ok := findDept(f, q.Get("move")); ok && p.R.Manage && p.R.Onboarding && d.Status == orgunit.StatusActive {
		p.Move = &moveForm{Dept: d, Errs: map[string]string{}}
	}
	if o.refuse != nil {
		p.Refuse = o.refuse
	} else if q.Get("refuse") == "1" && p.R.Approve && f.Status == orgunit.StatusProposed {
		p.Refuse = &reasonForm{Errs: map[string]string{}}
	}
}

func findDept(f orgunit.Node, id string) (orgunit.Node, bool) {
	for _, d := range f.Departments {
		if d.ID.String() == id {
			return d, true
		}
	}
	return orgunit.Node{}, false
}

func editForm(u orgunit.Unit, campus string) *unitForm {
	f := &unitForm{ID: u.ID.String(), Version: strconv.Itoa(u.Version), NameEN: u.NameEN, NameFR: u.NameFR, Code: u.Code,
		Type: string(u.Type), Colour: u.Colour, Campus: campus, Errs: map[string]string{}}
	if u.Established != nil {
		f.Established = u.Established.Format(time.DateOnly)
	}
	return f
}

func archiveFor(v web.View, n orgunit.Node, faculty bool) *archiveView {
	a := &archiveView{Unit: n, Faculty: faculty, Errs: map[string]string{}}
	add := func(key string, count int) {
		if count > 0 {
			a.Blockers = append(a.Blockers, blocker{Label: v.T("web.structure.archive.blocker." + key), N: count})
		}
	}
	if faculty {
		add("departments", n.ActiveDepartments())
		add("students", n.Students)
	} else {
		add("programmes", n.Programmes)
		add("courses", n.Courses)
	}
	return a
}

// appointFormFor opens the appoint drawer for the faculty itself (Dean) or one of its departments.
func (h *handlers) appointFormFor(ctx context.Context, v web.View, f orgunit.Node, id string, q url.Values) *appointForm {
	unit, role := f, "dean"
	if id != f.ID.String() {
		d, ok := findDept(f, id)
		if !ok {
			return nil
		}
		unit, role = d, "hod"
	}
	if unit.Status != orgunit.StatusActive || unit.Head != nil || unit.Pending != nil {
		return nil
	}
	a := &appointForm{Unit: unit, Role: role, Head: h.headPickFrom(ctx, q), Direct: h.d.Roles.CanAssign(ctx), Errs: map[string]string{}}
	a.Who = confirmer(v, f, role)
	return a
}

// confirmer is who confirms a proposed head: the faculty's Dean for a head of department, else the VC.
func confirmer(v web.View, f orgunit.Node, role string) string {
	if role == "hod" && f.Head != nil {
		return f.Head.Name
	}
	return v.T("web.structure.the_vc")
}

func (h *handlers) appointmentFor(ctx context.Context, v web.View, f orgunit.Node, id uuid.UUID, p *facultyPage) *appointmentView {
	var unit orgunit.Node
	var found *roles.Appointment
	for _, n := range append([]orgunit.Node{f}, f.Departments...) {
		if n.Pending != nil && n.Pending.AppointmentID != nil && *n.Pending.AppointmentID == id {
			unit = n
			list, err := h.d.Roles.Appointments(ctx, roles.AppointmentFilter{UnitID: &n.ID}, 20)
			if err != nil {
				list, _ = h.d.Roles.Appointments(ctx, roles.AppointmentFilter{ToDecide: true}, 100)
			}
			for i := range list {
				if list[i].ID == id {
					found = &list[i]
				}
			}
		}
	}
	if found == nil {
		return nil
	}
	a := &appointmentView{A: *found, Unit: unit, Decide: p.ToMe[id], Withdraw: p.R.Propose, Errs: map[string]string{}}
	if pp := h.person(ctx, found.ProposedBy); pp != nil {
		a.By = pp.GivenNames + " " + pp.FamilyName
	}
	a.Who = confirmer(v, f, found.Role)
	return a
}

// ---------- faculty actions ----------

func (h *handlers) facultyID(r *http.Request) (uuid.UUID, int, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, 0, false
	}
	_ = r.ParseForm()
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	return id, version, true
}

func (h *handlers) facultyURL(id uuid.UUID, query string) string {
	if query == "" {
		return "/admin/structure/" + id.String()
	}
	return "/admin/structure/" + id.String() + "?" + query
}

// editFaculty saves the Edit drawer: names, founding date, colour and campus.
func (h *handlers) editFaculty(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, version, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	f := h.unitFormFrom(ctx, r.PostForm, "")
	f.ID, f.Version = id.String(), strconv.Itoa(version)
	ch, bad := changes(f)
	if bad != "" {
		f.Errs[bad] = v.T("web.structure.invalid." + bad)
		h.failFaculty(w, r, &overlay{edit: f}, h.facultyURL(id, "edit=1"))
		return
	}
	if _, err := h.d.Units.EditFaculty(ctx, id, version, ch); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, f.Errs, &f.Alert)
		h.failFaculty(w, r, &overlay{edit: f}, h.facultyURL(id, "edit=1"))
		return
	}
	campuses := []uuid.UUID{}
	if c, err := uuid.Parse(f.Campus); err == nil {
		campuses = append(campuses, c)
	}
	if _, err := h.d.Campuses.SetUnitCampuses(ctx, id, campuses); err != nil {
		redirect(w, r, h.facultyURL(id, "note="+url.QueryEscape(v.T("web.structure.note.campus")+" "+message(v.Locale, err))))
		return
	}
	redirect(w, r, h.facultyURL(id, ""))
}

func changes(f *unitForm) (orgunit.Changes, string) {
	ch := orgunit.Changes{NameEN: &f.NameEN, NameFR: &f.NameFR, Colour: &f.Colour}
	t := time.Time{}
	if f.Established != "" {
		var err error
		if t, err = time.Parse(time.DateOnly, f.Established); err != nil {
			return ch, "established"
		}
	}
	ch.Established = &t
	return ch, ""
}

func (h *handlers) approveFaculty(w http.ResponseWriter, r *http.Request) {
	id, version, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if _, err := h.d.Units.ApproveFaculty(r.Context(), id, version); err != nil {
		h.problem(w, r, err)
		return
	}
	redirect(w, r, h.facultyURL(id, ""))
}

func (h *handlers) refuseFaculty(w http.ResponseWriter, r *http.Request) {
	id, version, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	f := &reasonForm{Reason: strings.TrimSpace(r.PostFormValue("reason")), Errs: map[string]string{}}
	if f.Reason == "" {
		f.Errs["reason"] = v.T("web.structure.refuse.reason_required")
		h.failFaculty(w, r, &overlay{refuse: f}, h.facultyURL(id, "refuse=1"))
		return
	}
	if _, err := h.d.Units.RefuseFaculty(r.Context(), id, version, f.Reason); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, f.Errs, &f.Alert)
		h.failFaculty(w, r, &overlay{refuse: f}, h.facultyURL(id, "refuse=1"))
		return
	}
	redirect(w, r, "/admin/structure?show=refused")
}

// bulkFaculties approves or refuses the proposed faculties ticked on the Proposed tab, each
// with its own service call (the same rules, audit and version check as one at a time). The
// answer is the tab again, with what was done and what couldn't be, by faculty. From the
// faculties and departments tabs it also confirms, declines or withdraws the heads waiting
// (runHeads).
func (h *handlers) bulkFaculties(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.structure.title")
	b := web.BulkOf(r, "/admin/structure")
	if b.Do != "approve" && b.Do != "refuse" && !isHeadAction(b.Do) {
		http.Redirect(w, r, b.Back, http.StatusSeeOther)
		return
	}
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if isHeadAction(b.Do) { // the Dean or head of department waiting on the faculties or departments tab
		h.renderStructure(w, web.Replay(w, r, b, h.runHeads(ctx, v, b, allUnits(s))), http.StatusOK, nil)
		return
	}
	names := map[uuid.UUID]string{}
	for _, f := range s.Faculties {
		names[f.ID] = f.Code + " · " + f.Name(v.Locale)
	}
	var run web.BulkRun
	for _, it := range b.Items {
		name, ok := names[it.ID]
		if !ok {
			continue // not a faculty: ignored
		}
		switch {
		case b.Do == "approve":
			_, err = h.d.Units.ApproveFaculty(ctx, it.ID, it.Version)
		case b.Reason == "":
			err = errReasonRequired
		default:
			_, err = h.d.Units.RefuseFaculty(ctx, it.ID, it.Version, b.Reason)
		}
		run.Add(name, bulkWhy(v, err))
	}
	report := run.Report(v, v.T(plural(run.OK, "web.structure.bulk.approved_one", "web.structure.bulk.approved")),
		v.T(plural(len(run.Failed), "web.structure.bulk.failed_one", "web.structure.bulk.failed")))
	if b.Do == "refuse" {
		report = run.Report(v, v.T(plural(run.OK, "web.structure.bulk.refused_one", "web.structure.bulk.refused")),
			v.T(plural(len(run.Failed), "web.structure.bulk.failed_one", "web.structure.bulk.failed")))
	}
	h.renderStructure(w, web.Replay(w, r, b, report), http.StatusOK, nil)
}

// archiveFaculty and archiveDepartment ask for the code typed out, then archive.
func (h *handlers) archiveFaculty(w http.ResponseWriter, r *http.Request) {
	h.archiveUnit(w, r, true)
}

func (h *handlers) archiveDepartment(w http.ResponseWriter, r *http.Request) {
	h.archiveUnit(w, r, false)
}

func (h *handlers) archiveUnit(w http.ResponseWriter, r *http.Request, faculty bool) {
	ctx := r.Context()
	id, version, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	fac, unit, ok := locate(s, id)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	a := archiveFor(v, unit, faculty)
	a.Reason = strings.TrimSpace(r.PostFormValue("reason"))
	back := h.facultyURL(fac.ID, "archive=1")
	if !faculty {
		back = h.facultyURL(fac.ID, "archivedept="+id.String())
	}
	if !strings.EqualFold(strings.TrimSpace(r.PostFormValue("confirm")), unit.Code) {
		a.Errs["confirm"] = strconvReplace(v.T("web.structure.archive.confirm_wrong"), "{code}", unit.Code)
		h.failFacultyID(w, r, fac.ID, &overlay{archive: a}, back)
		return
	}
	if faculty {
		_, err = h.d.Units.ArchiveFaculty(ctx, id, version, a.Reason)
	} else {
		_, err = h.d.Units.ArchiveDepartment(ctx, id, version, a.Reason)
	}
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, a.Errs, &a.Alert)
		h.failFacultyID(w, r, fac.ID, &overlay{archive: a}, back)
		return
	}
	if faculty {
		redirect(w, r, "/admin/structure?show=archived")
		return
	}
	redirect(w, r, h.facultyURL(fac.ID, ""))
}

// locate finds a unit (a faculty, or a department with its faculty).
func locate(s orgunit.Structure, id uuid.UUID) (faculty, unit orgunit.Node, ok bool) {
	for _, f := range s.Faculties {
		if f.ID == id {
			return f, f, true
		}
		for _, d := range f.Departments {
			if d.ID == id {
				return f, d, true
			}
		}
	}
	return orgunit.Node{}, orgunit.Node{}, false
}

func (h *handlers) failFaculty(w http.ResponseWriter, r *http.Request, o *overlay, back string) {
	w.Header().Set("HX-Replace-Url", back)
	h.renderFaculty(w, r, http.StatusUnprocessableEntity, o)
}

// failFacultyID re-renders a faculty page from a department's or appointment's address.
func (h *handlers) failFacultyID(w http.ResponseWriter, r *http.Request, faculty uuid.UUID, o *overlay, back string) {
	r.SetPathValue("id", faculty.String())
	h.failFaculty(w, r, o, back)
}

// ---------- departments ----------

// addDepartment is the Add department drawer, with an optional head of department.
func (h *handlers) addDepartment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	f := h.unitFormFrom(ctx, r.PostForm, "hod")
	back := h.facultyURL(id, "add=1")
	if searching(r) {
		w.Header().Set("HX-Replace-Url", back)
		h.renderFaculty(w, r, http.StatusOK, &overlay{add: f})
		return
	}
	d, bad := details(f)
	if bad == "" && f.Head.Picked != nil {
		if _, _, bad = f.Head.term(); bad != "" {
			bad = "from"
		}
	}
	if bad != "" {
		f.Errs[bad] = v.T("web.structure.invalid." + bad)
		h.failFaculty(w, r, &overlay{add: f}, back)
		return
	}
	u, err := h.d.Units.CreateDepartment(ctx, id, f.Code, f.NameEN, f.NameFR, d)
	if err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, f.Errs, &f.Alert)
		h.failFaculty(w, r, &overlay{add: f}, back)
		return
	}
	query := ""
	if note := h.afterCreate(ctx, v, u, f, "hod"); note != "" {
		query = "note=" + url.QueryEscape(note)
	}
	redirect(w, r, h.facultyURL(id, query))
}

// editDepartment saves the department's Edit drawer.
func (h *handlers) editDepartment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, version, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	fac, unit, ok := locate(s, id)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	f := h.unitFormFrom(ctx, r.PostForm, "")
	f.ID, f.Version, f.Code = id.String(), strconv.Itoa(version), unit.Code
	back := h.facultyURL(fac.ID, "editdept="+id.String())
	ch, bad := changes(f)
	if bad != "" {
		f.Errs[bad] = v.T("web.structure.invalid." + bad)
		h.failFacultyID(w, r, fac.ID, &overlay{editDept: f}, back)
		return
	}
	if _, err := h.d.Units.EditDepartment(ctx, id, version, ch); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, f.Errs, &f.Alert)
		h.failFacultyID(w, r, fac.ID, &overlay{editDept: f}, back)
		return
	}
	redirect(w, r, h.facultyURL(fac.ID, ""))
}

// moveDepartment puts a department under another faculty (onboarding only).
func (h *handlers) moveDepartment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, version, ok := h.facultyID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.structure.title")
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	fac, unit, ok := locate(s, id)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	m := &moveForm{Dept: unit, To: r.PostFormValue("faculty"), Errs: map[string]string{}}
	to, err := uuid.Parse(m.To)
	if err != nil {
		m.Errs["faculty"] = v.T("web.structure.move.pick")
		h.failFacultyID(w, r, fac.ID, &overlay{move: m}, h.facultyURL(fac.ID, "move="+id.String()))
		return
	}
	if _, err := h.d.Units.MoveDepartment(ctx, id, version, to); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, m.Errs, &m.Alert)
		h.failFacultyID(w, r, fac.ID, &overlay{move: m}, h.facultyURL(fac.ID, "move="+id.String()))
		return
	}
	redirect(w, r, h.facultyURL(to, ""))
}

// ---------- heads ----------

// appoint is the Appoint drawer: a Dean for the faculty or a head for one of its departments.
func (h *handlers) appoint(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	v := web.NewView(r, "web.structure.title")
	unitID, err := uuid.Parse(r.PostFormValue("unit"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	fac, unit, ok := locate(s, unitID)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	role := "hod"
	if unit.IsFaculty() {
		role = "dean"
	}
	a := &appointForm{Unit: unit, Role: role, Head: h.headPickFrom(ctx, r.PostForm), Direct: h.d.Roles.CanAssign(ctx),
		Who: confirmer(v, fac, role), Errs: map[string]string{}}
	back := h.facultyURL(fac.ID, "appoint="+unitID.String())
	if searching(r) {
		w.Header().Set("HX-Replace-Url", back)
		r.SetPathValue("id", fac.ID.String())
		h.renderFaculty(w, r, http.StatusOK, &overlay{appoint: a})
		return
	}
	if a.Head.Picked == nil {
		a.Errs["head"] = v.T("web.structure.appoint.pick")
		h.failFacultyID(w, r, fac.ID, &overlay{appoint: a}, back)
		return
	}
	if _, _, bad := a.Head.term(); bad != "" {
		a.Errs["from"] = v.T("web.structure.invalid.from")
		h.failFacultyID(w, r, fac.ID, &overlay{appoint: a}, back)
		return
	}
	if err := h.appointHead(ctx, unitID, role, a.Head); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		h.formError(v, err, a.Errs, &a.Alert)
		h.failFacultyID(w, r, fac.ID, &overlay{appoint: a}, back)
		return
	}
	redirect(w, r, h.facultyURL(fac.ID, ""))
}

// decideAppointment confirms, declines or withdraws a proposed head.
func (h *handlers) decideAppointment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	v := web.NewView(r, "web.structure.title")
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	faculty, err := uuid.Parse(r.PostFormValue("faculty"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	reason := strings.TrimSpace(r.PostFormValue("reason"))
	switch r.PathValue("verb") {
	case "confirm":
		_, err = h.d.Roles.ConfirmHead(ctx, id, version)
	case "decline":
		_, err = h.d.Roles.DeclineHead(ctx, id, version, reason)
	case "withdraw":
		_, err = h.d.Roles.WithdrawHead(ctx, id, version)
	default:
		http.NotFound(w, r)
		return
	}
	if err == nil {
		redirect(w, r, h.facultyURL(faculty, ""))
		return
	}
	if denied(err) {
		h.problem(w, r, err)
		return
	}
	r.SetPathValue("id", faculty.String())
	q := r.URL.Query()
	q.Set("appointment", id.String())
	r.URL.RawQuery = q.Encode()
	view := &appointmentView{Errs: map[string]string{}, Reason: reason}
	h.formError(v, err, view.Errs, &view.Alert)
	w.Header().Set("HX-Replace-Url", h.facultyURL(faculty, "appointment="+id.String()))
	h.renderFacultyWithAppointment(w, r, view)
}

// renderFacultyWithAppointment re-opens the appointment dialog with the error on it.
func (h *handlers) renderFacultyWithAppointment(w http.ResponseWriter, r *http.Request, failed *appointmentView) {
	ctx := r.Context()
	v := web.NewView(r, "web.structure.title")
	id, _ := uuid.Parse(r.PathValue("id"))
	s, err := h.d.Units.Structure(ctx, true)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	f, ok := s.Find(id)
	if !ok {
		h.notFound(w, r, v)
		return
	}
	apID, _ := uuid.Parse(r.URL.Query().Get("appointment"))
	p := &facultyPage{R: h.rightsFor(ctx), ToMe: map[uuid.UUID]bool{}}
	if mine, err := h.d.Roles.Appointments(ctx, roles.AppointmentFilter{ToDecide: true}, 100); err == nil {
		for _, a := range mine {
			p.ToMe[a.ID] = true
		}
	}
	a := h.appointmentFor(ctx, v, f, apID, p)
	if a == nil { // decided meanwhile: show the page
		h.renderFaculty(w, r, http.StatusUnprocessableEntity, nil)
		return
	}
	a.Errs, a.Alert, a.Reason = failed.Errs, failed.Alert, failed.Reason
	h.renderFaculty(w, r, http.StatusUnprocessableEntity, &overlay{appointment: a})
}

// ---------- shared ----------

func (h *handlers) notFound(w http.ResponseWriter, r *http.Request, _ web.View) { web.NotFound(w, r) }

// unitTone is a unit's colour on avatars and tags.
func unitTone(u orgunit.Unit) string { return u.Colour }

// setupState is a faculty's readiness: Ready, k of n posts filled, Proposed, Archived.
func setupState(v web.View, n orgunit.Node) (string, c.Tone) {
	switch n.Status {
	case orgunit.StatusProposed:
		return v.T("web.structure.state.proposed"), c.Info
	case orgunit.StatusArchived:
		return v.T("web.structure.state.archived"), c.Neutral
	}
	if n.Ready() {
		return v.T("web.structure.state.ready"), c.Success
	}
	posts := 1 + n.ActiveDepartments()
	return strconvReplace(v.T("web.structure.state.k_of_n"), "{k}", strconv.Itoa(posts-n.Vacant()), "{n}", strconv.Itoa(posts)), c.Warning
}

// notReadyLine is the banner's sentence for one faculty.
func notReadyLine(v web.View, n orgunit.Node) string {
	if n.Head == nil {
		return strconvReplace(v.T("web.structure.banner.no_dean"), "{name}", n.Name(v.Locale))
	}
	return strconvReplace(v.T("web.structure.banner.no_hod"), "{name}", n.Name(v.Locale), "{n}", strconv.Itoa(n.Vacant()))
}

func year(t *time.Time) string {
	if t == nil {
		return ""
	}
	return strconv.Itoa(t.Year())
}

func campusOptions(ctx context.Context, h *handlers, v web.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.structure.form.no_campus")}}
	active := campus.StatusActive
	cs, err := h.d.Campuses.List(ctx, &active)
	if err != nil {
		return out
	}
	for _, x := range cs {
		out = append(out, c.Option{Value: x.ID.String(), Label: x.Name(v.Locale)})
	}
	return out
}

func yearsOptions(v web.View) []c.Option {
	out := []c.Option{}
	for _, n := range []int{1, 2, 3, 4, 5} {
		out = append(out, c.Option{Value: strconv.Itoa(n), Label: count(v.T(plural(n, "web.structure.form.year", "web.structure.form.years")), n)})
	}
	return append(out, c.Option{Value: "0", Label: v.T("web.structure.form.open_term")})
}

func facultyOptions(v web.View, fs []orgunit.Node) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.structure.move.choose")}}
	for _, f := range fs {
		out = append(out, c.Option{Value: f.ID.String(), Label: f.Code + " · " + f.Name(v.Locale)})
	}
	return out
}

// errCode is an error's catalogue code, or "".
func errCode(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}
