package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/platform/apperr"
	"unisys/web"
	c "unisys/web/components"
)

// Setup → People & access (A-02, Paper P0-02): roles and what they can do, who holds them
// where, duty rules, and a preview of what someone can see. Roles and permissions are fixed
// by the platform for now (access.Policy); this area shows them and manages assignments.

// ---------- the shell every Setup page shares ----------

// shellFor builds the rail and the Setup context panel. active is the panel item's key.
func (h *handlers) shellFor(r *http.Request, v web.View, active string) c.ShellProps {
	ctx := r.Context()
	p := c.ShellProps{Brand: v.School, Title: v.T("web.shell.setup"), Tag: v.T("web.shell.admin"), Footnote: v.T("web.shell.setup_note")}
	if len([]rune(p.Brand)) > 3 {
		p.Brand = string([]rune(p.Brand)[:3])
	}
	modulesOn := 0
	if m, err := h.d.Me.Get(ctx); err == nil {
		p.Initials = initialsOf(m.GivenNames + " " + m.FamilyName)
		for _, code := range m.Modules {
			if mod, ok := module.Lookup(code); ok && !mod.Core {
				modulesOn++
			}
		}
	}
	campuses := ""
	active1 := campus.StatusActive
	if cs, err := h.d.Campuses.List(ctx, &active1); err == nil {
		campuses = strconv.Itoa(len(cs))
	}
	item := func(key, label string, icon c.IconName, href, count string) c.NavItem {
		return c.NavItem{Label: label, Icon: icon, Href: href, Count: count, Active: key == active}
	}
	p.Zones = []c.RailZone{
		{Label: v.T("web.shell.my_work"), Items: []c.RailItem{
			{Label: v.T("web.shell.home"), Icon: c.IconHome, Href: "/"}, {Label: v.T("web.shell.inbox"), Icon: c.IconInbox}}},
		{Label: v.T("web.shell.modules"), Items: []c.RailItem{
			{Label: v.T("web.shell.academics"), Icon: c.IconAcademics}, {Label: v.T("web.shell.students"), Icon: c.IconStudents},
			{Label: v.T("web.shell.money"), Icon: c.IconMoney}, {Label: v.T("web.shell.halls"), Icon: c.IconHalls},
			{Label: v.T("web.shell.staff"), Icon: c.IconStaff}, {Label: v.T("web.shell.reports"), Icon: c.IconReports}}},
		{Label: v.T("web.shell.admin_zone"), Items: []c.RailItem{
			{Label: v.T("web.shell.setup"), Icon: c.IconSetup, Href: "/admin/roles", Active: true}}},
	}
	p.Groups = []c.NavGroup{
		{Label: v.T("web.shell.institution"), Items: []c.NavItem{
			item("profile", v.T("web.shell.profile"), c.IconInstitution, "/setup", ""),
			item("campuses", v.T("web.shell.campuses"), c.IconPin, "/setup", campuses),
			item("modules", v.T("web.shell.modules_page"), c.IconGrid, "/setup", count(v.T("web.shell.n_on"), modulesOn)),
		}},
		{Label: v.T("web.shell.people"), Items: []c.NavItem{
			item("staff", v.T("web.shell.staff_accounts"), c.IconStudents, "", ""),
			item("roles", v.T("web.shell.roles"), c.IconShield, "/admin/roles", strconv.Itoa(len(roles.Catalogue))),
			item("scopes", v.T("web.shell.scopes"), c.IconTree, "/admin/scopes", ""),
		}},
		{Label: v.T("web.shell.system"), Items: []c.NavItem{
			item("integrations", v.T("web.shell.integrations"), c.IconLink, "", ""),
			item("audit", v.T("web.shell.audit"), c.IconClock, "", ""),
			item("import", v.T("web.shell.import"), c.IconDownload, "", ""),
		}},
	}
	p.SignOut = signOut(v)
	return p
}

// initialsOf is two letters for an avatar: the first letters of the first two words that
// aren't small joining words ("Director of Academic Affairs" → DA, "Head of Department" → HD).
func initialsOf(name string) string {
	small := map[string]bool{"of": true, "and": true, "the": true, "de": true, "des": true, "du": true, "la": true, "le": true,
		"et": true, "d'": true, "l'": true, "chargé": true}
	var out []rune
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '-' || r == ',' }) {
		if small[strings.ToLower(w)] {
			continue
		}
		if r := []rune(w); len(r) > 0 && len(out) < 2 {
			out = append(out, r[0])
		}
	}
	if len(out) == 1 { // one word: its first letter and the next consonant (Dean → DN, Bursar → BR)
		for _, r := range []rune(strings.ToLower(strings.TrimSpace(name)))[1:] {
			if strings.ContainsRune("bcdfghjklmnpqrstvwxz", r) {
				out = append(out, r)
				break
			}
		}
	}
	return strings.ToUpper(string(out))
}

// ---------- roles ----------

// roleRow is one line of the roles table.
type roleRow struct {
	Key, Name, Desc, Scope string
	Holders                int
	Changed                string
}

func scopeTone(s roles.Scope) string {
	switch s {
	case roles.ScopeFaculty:
		return "lilac"
	case roles.ScopeDepartment:
		return "teal"
	}
	return "blue"
}

func (h *handlers) rolesList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.access.title")
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	sums, err := h.d.Roles.Summaries(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	q, f := strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("show")
	var rows []roleRow
	held := 0
	for _, s := range sums {
		if s.Holders > 0 {
			held++
		}
		row := roleRow{Key: s.Key, Name: v.T("role.name." + s.Key), Desc: v.T("web.role.desc." + s.Key),
			Scope: v.T("web.access.scope." + string(s.Scope)), Holders: s.Holders}
		if s.ChangedAt != nil {
			row.Changed = join(" · ", shortDate(v, *s.ChangedAt), shortName(s.ChangedBy))
		}
		switch {
		case f == "held" && s.Holders == 0, f == "vacant" && s.Holders > 0:
			continue
		case q != "" && !matches(q, row.Name, row.Desc, row.Scope):
			continue
		}
		rows = append(rows, row)
	}
	pv := rolesPage{Rows: rows, Q: q, Show: f, All: len(sums), Held: held, Vacant: len(sums) - held,
		CanAssign: h.d.Roles.CanAssign(ctx)}
	web.Render(w, r, http.StatusOK, v, rolesListPage(v, h.shellFor(r, v, "roles"), pv))
}

type rolesPage struct {
	Rows              []roleRow
	Q, Show           string
	All, Held, Vacant int
	CanAssign         bool
}

func matches(q string, fields ...string) bool {
	q = strings.ToLower(q)
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// shortDate is "3 Nov" in the page's language, with the year when it isn't this one.
func shortDate(v web.View, t time.Time) string {
	months := strings.Split(v.T("web.months_short"), ",")
	m := t.Format("Jan")
	if len(months) == 12 {
		m = months[t.Month()-1]
	}
	out := strconv.Itoa(t.Day()) + " " + m
	if t.Year() != time.Now().Year() {
		out += " " + strconv.Itoa(t.Year())
	}
	return out
}

// shortName is "E. Fon" for "Ebai Fon".
func shortName(full string) string {
	f := strings.Fields(full)
	if len(f) < 2 {
		return full
	}
	return string([]rune(f[0])[:1]) + ". " + f[len(f)-1]
}

// ---------- one role ----------

type matrixCell struct {
	Mark  c.MatrixMark
	Label string
}

type matrixRow struct {
	Area  access.Area
	Cells []matrixCell
	Duty  int // duty rules on this area
}

// matrixFor shows what role can do: every area × verb, from access.Policy.
func matrixFor(v web.View, role string) []matrixRow {
	out := make([]matrixRow, 0, len(access.Matrix))
	for _, a := range access.Matrix {
		row := matrixRow{Area: a}
		for _, d := range access.Duties {
			if d.Area == a.Key {
				row.Duty++
			}
		}
		for _, verb := range access.Verbs {
			cell, ok := a.Cells[verb]
			verbName := v.T("web.access.verb." + string(verb))
			switch {
			case !ok || !cell.Applies():
				row.Cells = append(row.Cells, matrixCell{Mark: c.MarkNA, Label: verbName + ": " + v.T("web.access.mark.na")})
			default:
				if scope, ok := cell.Grant(access.Role(role)); ok {
					label := verbName + ": " + v.T("web.access.mark.allowed")
					if scope != access.ScopeInstitution {
						label += " · " + v.T("web.access.scope."+string(scope))
					}
					row.Cells = append(row.Cells, matrixCell{Mark: c.MarkAllowed, Label: label})
				} else {
					row.Cells = append(row.Cells, matrixCell{Mark: c.MarkNotAllowed, Label: verbName + ": " + v.T("web.access.mark.not")})
				}
			}
		}
		out = append(out, row)
	}
	return out
}

type rolePage struct {
	Role      roles.Role
	Name      string
	Summary   roles.Summary
	Tab       string
	Matrix    []matrixRow
	Holders   []roles.Holder
	Revoke    *roles.Holder // the assignment being ended (dialog open)
	RevokeErr string
	CanAssign bool
}

func (h *handlers) roleDetail(w http.ResponseWriter, r *http.Request) {
	h.renderRole(w, r, http.StatusOK, "")
}

func (h *handlers) renderRole(w http.ResponseWriter, r *http.Request, status int, revokeErr string) {
	ctx := r.Context()
	key := r.PathValue("key")
	role, ok := roles.Lookup(key)
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := web.NewView(r, "web.access.title")
	v.Title = v.T("role.name." + key)
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	pv := rolePage{Role: role, Name: v.T("role.name." + key), Tab: r.URL.Query().Get("tab"), CanAssign: h.d.Roles.CanAssign(ctx), RevokeErr: revokeErr}
	if pv.Tab == "" {
		pv.Tab = "permissions"
	}
	sums, err := h.d.Roles.Summaries(ctx)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	for _, s := range sums {
		if s.Key == key {
			pv.Summary = s
		}
	}
	switch pv.Tab {
	case "people":
		pv.Holders, err = h.d.Roles.Holders(ctx, roles.Filter{Role: key, State: "current"}, 200)
	case "history":
		pv.Holders, err = h.d.Roles.Holders(ctx, roles.Filter{Role: key}, 200)
	default:
		pv.Tab, pv.Matrix = "permissions", matrixFor(v, key)
	}
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if id, err := uuid.Parse(r.URL.Query().Get("revoke")); err == nil {
		for i := range pv.Holders {
			if pv.Holders[i].ID == id {
				pv.Revoke = &pv.Holders[i]
			}
		}
	}
	web.Render(w, r, status, v, roleDetailPage(v, h.shellFor(r, v, "roles"), pv))
}

// revoke ends an assignment early, with a reason (role.assign; never your own, never the last
// holder of a critical role).
func (h *handlers) revoke(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	version, _ := strconv.Atoi(r.PostFormValue("version"))
	back := web.SafePath(r.PostFormValue("back"), "/admin/roles")
	if _, err := h.d.Roles.Revoke(ctx, id, version, r.PostFormValue("reason")); err != nil {
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		// Show the dialog again with the reason it was refused.
		u, _ := url.Parse(back)
		r2 := r.Clone(ctx)
		r2.URL = u
		if key := strings.TrimPrefix(u.Path, "/admin/roles/"); key != u.Path {
			r2.SetPathValue("key", key)
			w.Header().Set("HX-Replace-Url", back)
			h.renderRole(w, r2, http.StatusUnprocessableEntity, h.errText(r, err))
			return
		}
		h.problem(w, r, err)
		return
	}
	redirect(w, r, stripQuery(back, "revoke"))
}

func stripQuery(path, key string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	q.Del(key)
	u.RawQuery = q.Encode()
	return u.String()
}

func (h *handlers) errText(r *http.Request, err error) string {
	v := web.NewView(r, "")
	return message(v.Locale, err)
}

// ---------- duty rules and history ----------

type dutyRow struct {
	access.Duty
	AreaName string
}

func (h *handlers) duties(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.access.duties.title")
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	rows := make([]dutyRow, 0, len(access.Duties))
	for _, d := range access.Duties {
		rows = append(rows, dutyRow{Duty: d, AreaName: v.T("web.access.area." + d.Area)})
	}
	web.Render(w, r, http.StatusOK, v, dutiesPage(v, h.shellFor(r, v, "roles"), rows, h.d.Roles.CanAssign(ctx)))
}

func (h *handlers) roleHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.access.history.title")
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	hs, err := h.d.Roles.Holders(ctx, roles.Filter{Roles: roles.Keys()}, 100)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	web.Render(w, r, http.StatusOK, v, historyPage(v, h.shellFor(r, v, "roles"), hs, h.d.Roles.CanAssign(ctx)))
}

// ---------- scopes: who holds which role where, and assigning one ----------

// scopeNode is a unit of the org tree with the roles held over it.
type scopeNode struct {
	ID       uuid.UUID
	Name     string
	Kind     string // institution, faculty, school, department
	Code     string
	Holders  []roles.Holder
	Vacant   []string // leadership roles nobody holds here (dean, hod)
	Children []scopeNode
}

// leadership roles shown by default on the tree.
var leadership = []string{"system_admin", "vice_chancellor", "registrar", "dean", "hod"}

type scopesPage struct {
	Tree      scopeNode
	All       bool
	Q         string
	CanAssign bool
	Assign    *assignForm
	Faculties int
	Depts     int
	Vacancies int
}

// assignForm is the Assign-a-role drawer.
type assignForm struct {
	User     *roles.Person
	Q        string
	People   []roles.Person
	Role     string
	Unit     string
	From, To string
	Acting   bool
	Reason   string
	Units    []c.Option // units of the role's kind
	Errs     map[string]string
	Alert    string
}

func (h *handlers) scopes(w http.ResponseWriter, r *http.Request) {
	h.renderScopes(w, r, http.StatusOK, nil)
}

func (h *handlers) renderScopes(w http.ResponseWriter, r *http.Request, status int, form *assignForm) {
	ctx := r.Context()
	v := web.NewView(r, "web.access.scopes.title")
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	q := r.URL.Query()
	pv := scopesPage{All: q.Get("view") == "all", Q: strings.TrimSpace(q.Get("q")), CanAssign: h.d.Roles.CanAssign(ctx)}
	tree, facs, deps, err := h.tree(ctx, v, pv.All)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	pv.Tree, pv.Faculties, pv.Depts = tree, facs, deps
	for _, f := range tree.Children {
		pv.Vacancies += len(f.Vacant)
		for _, d := range f.Children {
			pv.Vacancies += len(d.Vacant)
		}
	}
	if pv.Q != "" {
		pv.Tree = filterTree(pv.Tree, pv.Q)
	}
	if form == nil && q.Get("assign") == "1" && pv.CanAssign {
		form = &assignForm{Role: q.Get("role"), Unit: q.Get("unit"), Q: q.Get("who"), From: time.Now().Format(time.DateOnly)}
		if id, err := uuid.Parse(q.Get("user")); err == nil {
			form.User = h.person(ctx, id)
		}
	}
	if form != nil {
		h.fillAssign(ctx, v, form, tree)
		pv.Assign = form
	}
	web.Render(w, r, status, v, scopesPageView(v, h.shellFor(r, v, "scopes"), pv))
}

// tree builds institution → faculties and schools → departments with their current holders.
func (h *handlers) tree(ctx context.Context, v web.View, all bool) (scopeNode, int, int, error) {
	active := orgunit.StatusActive
	facs, err := h.d.Units.ListFaculties(ctx, orgunit.Filter{Status: &active}, 500)
	if err != nil {
		return scopeNode{}, 0, 0, err
	}
	deps, err := h.d.Units.ListDepartments(ctx, orgunit.Filter{Status: &active}, 1000)
	if err != nil {
		return scopeNode{}, 0, 0, err
	}
	hs, err := h.d.Roles.Holders(ctx, roles.Filter{State: "current", Roles: roles.Keys()}, 2000)
	if err != nil {
		return scopeNode{}, 0, 0, err
	}
	byUnit := map[uuid.UUID][]roles.Holder{}
	var top []roles.Holder
	for _, x := range hs {
		if !all && !slices.Contains(leadership, x.Role) {
			continue
		}
		if x.ScopeID == nil {
			top = append(top, x)
		} else {
			byUnit[*x.ScopeID] = append(byUnit[*x.ScopeID], x)
		}
	}
	hasRole := func(list []roles.Holder, role string) bool {
		return slices.ContainsFunc(list, func(x roles.Holder) bool { return x.Role == role })
	}
	t, _ := tenantName(ctx, h, v)
	root := scopeNode{Name: t, Kind: "institution", Holders: top}
	for _, f := range facs.Items {
		fn := scopeNode{ID: f.ID, Name: unitName(v, f), Kind: string(f.Type), Code: f.Code, Holders: byUnit[f.ID]}
		if !hasRole(fn.Holders, "dean") {
			fn.Vacant = append(fn.Vacant, "dean")
		}
		for _, d := range deps.Items {
			if d.ParentID != nil && *d.ParentID == f.ID {
				dn := scopeNode{ID: d.ID, Name: unitName(v, d), Kind: "department", Code: d.Code, Holders: byUnit[d.ID]}
				if !hasRole(dn.Holders, "hod") {
					dn.Vacant = append(dn.Vacant, "hod")
				}
				fn.Children = append(fn.Children, dn)
			}
		}
		root.Children = append(root.Children, fn)
	}
	return root, len(facs.Items), len(deps.Items), nil
}

func tenantName(ctx context.Context, h *handlers, v web.View) (string, error) {
	p, err := h.d.Institution.Get(ctx)
	if err != nil {
		return v.School, err
	}
	return p.Profile.Name(v.Locale), nil
}

func unitName(v web.View, u orgunit.Unit) string {
	if v.Locale == "fr" {
		return u.NameFR
	}
	return u.NameEN
}

// filterTree keeps units whose name or code, or a holder's name, matches q (with their parents).
func filterTree(n scopeNode, q string) scopeNode {
	out := n
	out.Children = nil
	for _, ch := range n.Children {
		f := filterTree(ch, q)
		if len(f.Children) > 0 || nodeMatches(ch, q) {
			if nodeMatches(ch, q) {
				f.Children = ch.Children
			}
			out.Children = append(out.Children, f)
		}
	}
	return out
}

func nodeMatches(n scopeNode, q string) bool {
	if matches(q, n.Name, n.Code) {
		return true
	}
	for _, x := range n.Holders {
		if matches(q, x.Name()) {
			return true
		}
	}
	return false
}

func (h *handlers) person(ctx context.Context, id uuid.UUID) *roles.Person {
	p, err := h.d.Roles.Person(ctx, id)
	if err != nil {
		return nil
	}
	return &p
}

// fillAssign completes the drawer: people matching the search, and every unit a role can be
// over (the service refuses a unit of the wrong kind with role.wrong_scope).
func (h *handlers) fillAssign(ctx context.Context, v web.View, f *assignForm, tree scopeNode) {
	if f.User == nil && f.Q != "" {
		ps, _, err := h.d.Roles.People(ctx, f.Q, nil, 8)
		if err == nil {
			f.People = ps
		}
	}
	f.Units = []c.Option{{Value: "", Label: v.T("web.access.scope.institution")}}
	for _, fac := range tree.Children {
		f.Units = append(f.Units, c.Option{Value: fac.ID.String(), Label: fac.Name})
		for _, d := range fac.Children {
			f.Units = append(f.Units, c.Option{Value: d.ID.String(), Label: fac.Name + " › " + d.Name})
		}
	}
}

// assign grants a role from the drawer (role.assign).
func (h *handlers) assign(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = r.ParseForm()
	f := &assignForm{Role: r.PostFormValue("role"), Unit: r.PostFormValue("unit"), From: r.PostFormValue("from"),
		To: r.PostFormValue("to"), Acting: r.PostFormValue("acting") == "on", Reason: strings.TrimSpace(r.PostFormValue("reason"))}
	v := web.NewView(r, "web.access.scopes.title")
	errs := map[string]string{}
	user, err := uuid.Parse(r.PostFormValue("user"))
	if err != nil {
		errs["user"] = v.T("web.access.assign.pick_person")
	} else {
		f.User = h.person(ctx, user)
	}
	if _, ok := roles.Lookup(f.Role); !ok {
		errs["role"] = v.T("web.access.assign.pick_role")
	}
	var scope *uuid.UUID
	if id, err := uuid.Parse(f.Unit); err == nil {
		scope = &id
	}
	from, to, derr := dates(f.From, f.To)
	if derr != "" {
		errs[derr] = v.T("web.access.assign.bad_date")
	}
	if len(errs) == 0 {
		_, err = h.d.Roles.Assign(ctx, user, f.Role, scope, from, to, f.Acting, f.Reason)
		if err == nil {
			redirect(w, r, "/admin/scopes")
			return
		}
		if denied(err) {
			h.problem(w, r, err)
			return
		}
		if fe := fieldErrors(v.Locale, err); fe != nil {
			errs = fe
		} else {
			f.Alert = message(v.Locale, err)
		}
	}
	f.Errs = errs
	w.Header().Set("HX-Replace-Url", "/admin/scopes?assign=1") // not the POST address, so a reload works
	h.renderScopes(w, r, http.StatusUnprocessableEntity, f)
}

// dates reads the drawer's yyyy-mm-dd fields as the start of that day; "" for none. The name
// of the field that can't be read comes back.
func dates(from, to string) (*time.Time, *time.Time, string) {
	parse := func(s string) (*time.Time, bool) {
		if strings.TrimSpace(s) == "" {
			return nil, true
		}
		t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
		if err != nil {
			return nil, false
		}
		return &t, true
	}
	f, ok := parse(from)
	if !ok {
		return nil, nil, "from"
	}
	if f != nil && f.Before(time.Now()) { // today: starts now
		now := time.Now()
		f = &now
	}
	t, ok := parse(to)
	if !ok {
		return nil, nil, "to"
	}
	return f, t, ""
}

// ---------- preview: what someone can do ----------

type previewArea struct {
	Area     access.Area
	Cells    []matrixCell
	Hidden   string // why it is hidden: module_off, no_permission
	Narrowed string // where it is narrowed to, e.g. "Department · Computer Science"
}

type previewPage struct {
	Q      string
	People []roles.Person
	Person *roles.Person
	Held   []roles.Holder
	Areas  []previewArea
}

func (h *handlers) preview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := web.NewView(r, "web.access.preview.title")
	if !h.d.Roles.CanRead(ctx) {
		h.locked(w, r, v)
		return
	}
	q := r.URL.Query()
	pv := previewPage{Q: strings.TrimSpace(q.Get("q"))}
	if id, err := uuid.Parse(q.Get("user")); err == nil {
		pv.Person = h.person(ctx, id)
	}
	if pv.Person == nil && pv.Q != "" {
		pv.People, _, _ = h.d.Roles.People(ctx, pv.Q, nil, 10)
	}
	if pv.Person != nil {
		held, err := h.d.Roles.Holders(ctx, roles.Filter{UserID: &pv.Person.UserID, State: "active", Roles: roles.Keys()}, 50)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		pv.Held = held
		settings, err := h.d.Modules.List(ctx)
		if err != nil {
			h.problem(w, r, err)
			return
		}
		pv.Areas = previewAreas(v, held, settings)
	}
	web.Render(w, r, http.StatusOK, v, previewPageView(v, h.shellFor(r, v, "roles"), pv))
}

// previewAreas works out, for one person's roles, what each area lets them do and why an area
// is hidden: its module is off, or no role of theirs gives any permission there.
func previewAreas(v web.View, held []roles.Holder, settings []module.Setting) []previewArea {
	on := map[string]bool{}
	for _, s := range settings {
		on[s.Code] = s.On()
	}
	out := make([]previewArea, 0, len(access.Matrix))
	for _, a := range access.Matrix {
		pa := previewArea{Area: a}
		any := false
		var narrow []string
		for _, verb := range access.Verbs {
			cell, ok := a.Cells[verb]
			mark := c.MarkNA
			if ok && cell.Applies() {
				mark = c.MarkNotAllowed
				widest := access.ScopeType("")
				for _, x := range held {
					if s, ok := cell.Grant(access.Role(x.Role)); ok {
						mark = c.MarkAllowed
						if widest == "" || s == access.ScopeInstitution {
							widest = s
						}
						if s != access.ScopeInstitution && x.UnitCode != "" && !cell.Everyone {
							narrow = appendOnce(narrow, x.UnitName(v.Locale))
						}
					}
				}
				if mark == c.MarkAllowed {
					any = true
				}
			}
			pa.Cells = append(pa.Cells, matrixCell{Mark: mark, Label: v.T("web.access.verb."+string(verb)) + ": " + v.T("web.access.mark."+string(mark))})
		}
		switch {
		case !on[a.Module]:
			pa.Hidden = "module_off"
		case !any || len(held) == 0:
			pa.Hidden = "no_permission"
		}
		pa.Narrowed = strings.Join(narrow, ", ")
		out = append(out, pa)
	}
	return out
}

func appendOnce(list []string, s string) []string {
	if s == "" || slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// locked is the page for someone who can't see roles (Paper P0-02 · States B).
func (h *handlers) locked(w http.ResponseWriter, r *http.Request, v web.View) {
	web.Render(w, r, http.StatusForbidden, v, lockedPage(v))
}

func nowFor() time.Time { return time.Now() }

// roleHint says how far the chosen role reaches.
func roleHint(v web.View, key string) string {
	if r, ok := roles.Lookup(key); ok {
		return v.T("web.access.assign.reaches." + string(r.Scope))
	}
	return v.T("web.access.assign.role_hint")
}

func roleOptions(v web.View) []c.Option {
	out := []c.Option{{Value: "", Label: v.T("web.access.assign.pick_role")}}
	for _, r := range roles.Catalogue {
		out = append(out, c.Option{Value: r.Key, Label: v.T("role.name." + r.Key)})
	}
	return out
}

// assignURL reopens the drawer keeping the role and unit, with user picked (or cleared).
func assignURL(f *assignForm, user string) string {
	q := url.Values{"assign": {"1"}}
	for k, val := range map[string]string{"role": f.Role, "unit": f.Unit, "user": user} {
		if val != "" {
			q.Set(k, val)
		}
	}
	return "/admin/scopes?" + q.Encode()
}

// denied is a refusal for lack of rights (403): shown as a page, not as a form error. A 403 for
// a rule of the action itself (role.self: your own roles) stays on the form.
func denied(err error) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Status == http.StatusForbidden && e.Code != "role.self"
}
