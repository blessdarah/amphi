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
	ScopeKey               string // institution, faculty, department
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
	t := tableOf(r.URL, "/admin/roles", "show", "scope")
	pv := rolesPage{Table: t, Q: t.Get("q"), Show: t.Get("show"), CanAssign: h.d.Roles.CanAssign(ctx)}
	all := make([]roleRow, 0, len(sums))
	for _, s := range sums {
		row := roleRow{Key: s.Key, Name: v.T("role.name." + s.Key), Desc: v.T("web.role.desc." + s.Key),
			Scope: v.T("web.access.scope." + string(s.Scope)), ScopeKey: string(s.Scope), Holders: s.Holders}
		if s.ChangedAt != nil {
			row.Changed = join(" · ", shortDate(v, *s.ChangedAt), shortName(s.ChangedBy))
		}
		all = append(all, row)
	}
	rows, opts := facets(t, all, func(x roleRow) bool { return matches(pv.Q, x.Name, x.Desc, x.Scope) },
		[]string{"show", "scope"}, func(x roleRow, k string) (string, string) {
			if k == "show" {
				if x.Holders > 0 {
					return "held", ""
				}
				return "vacant", ""
			}
			return x.ScopeKey, x.Scope
		})
	pv.Held, pv.Vacant = countOf(opts["show"], "held"), countOf(opts["show"], "vacant")
	pv.All = pv.Held + pv.Vacant
	scope := web.Filter{Key: "scope", Label: v.T("web.access.col.scope"), Options: opts["scope"]}
	pv.Rows = web.Slice(&pv.Table, rows)
	pv.FilterBar = pv.Table.Filters(v, v.T(plural(len(rows), "web.access.match_role", "web.access.match_roles")), len(rows), scope)
	pv.Pager = pv.Table.Pager(v, len(rows), len(pv.Rows))
	web.Render(w, r, http.StatusOK, v, rolesListPage(v, h.shellFor(r, v, "roles"), pv))
}

type rolesPage struct {
	Rows              []roleRow // this page of them
	Q, Show           string
	All, Held, Vacant int // the filter tabs, with the search and the other filters
	CanAssign         bool
	Table             web.Table
	FilterBar         c.FilterBarProps
	Pager             c.PagerProps
}

// tableOf is a list's table state with only the table's own query keys (and q, page, rows), so
// overlays (?assign=, ?revoke=, ?edit= …) and notices don't follow its filter and pager links.
func tableOf(u *url.URL, path string, keys ...string) web.Table {
	src, q := u.Query(), url.Values{}
	for _, k := range append(keys, "q", "page", "rows") {
		if vs, ok := src[k]; ok {
			q[k] = vs
		}
	}
	return web.TableOf(&url.URL{Path: path, RawQuery: q.Encode()})
}

// facets filters rows by the table's filters on keys: val gives a row's value and label for a
// key, found says whether the search matches it. A row is in when it is found and every
// applied filter matches. Each key's options are the values any row has (in order of first
// appearance), counting the rows the search and the other filters let through.
func facets[T any](t web.Table, rows []T, found func(T) bool, keys []string, val func(T, string) (string, string)) ([]T, map[string][]web.FilterValue) {
	opts, at := map[string][]web.FilterValue{}, map[string]int{}
	var in []T
	for _, row := range rows {
		ok := found(row)
		miss, misses := "", 0
		vals := make([][2]string, len(keys))
		for i, k := range keys {
			value, label := val(row, k)
			vals[i] = [2]string{value, label}
			if cur := t.Get(k); cur != "" && cur != value {
				miss, misses = k, misses+1
			}
		}
		if ok && misses == 0 {
			in = append(in, row)
		}
		for i, k := range keys {
			id := k + "\x00" + vals[i][0]
			j, seen := at[id]
			if !seen {
				j, at[id] = len(opts[k]), len(opts[k])
				opts[k] = append(opts[k], web.FilterValue{Value: vals[i][0], Label: vals[i][1]})
			}
			if ok && (misses == 0 || (misses == 1 && miss == k)) {
				opts[k][j].Count++
			}
		}
	}
	return in, opts
}

// ordered puts options in the given order of values; others follow as they were.
func ordered(opts []web.FilterValue, order ...string) []web.FilterValue {
	out := make([]web.FilterValue, 0, len(opts))
	for _, o := range order {
		for _, x := range opts {
			if x.Value == o {
				out = append(out, x)
			}
		}
	}
	for _, x := range opts {
		if !slices.Contains(order, x.Value) {
			out = append(out, x)
		}
	}
	return out
}

// countOf is how many rows an option counts.
func countOf(opts []web.FilterValue, value string) int {
	for _, o := range opts {
		if o.Value == value {
			return o.Count
		}
	}
	return 0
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
	Holders   []roles.Holder // this page of the People or History tab
	Total     int            // assignments matching the search and filters
	Revoke    *roles.Holder  // the assignment being ended (dialog open)
	RevokeErr string
	CanAssign bool
	Table     web.Table
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Bulk      *c.BulkProps       // the People and History tabs, for who may assign: end many at once
	Report    *c.BulkReportProps // what a bulk action just did
	Me        uuid.UUID          // the caller (their own assignments get no tick box)
}

// maxHolders is how many assignments a list loads: every one a school has, in practice.
const maxHolders = 5000

// holderFilters narrows assignments by the table's search (person, role, unit, who granted it)
// and filters: state, unit, and with withRole the role.
func holderFilters(v web.View, t web.Table, hs []roles.Holder, withRole bool) ([]roles.Holder, c.FilterBarProps) {
	keys := []string{"state", "unit"}
	if withRole {
		keys = append(keys, "role")
	}
	q, now := t.Get("q"), nowFor()
	rows, opts := facets(t, hs, func(x roles.Holder) bool {
		return matches(q, x.Name(), v.T("role.name."+x.Role), where(v, x), x.UnitCode, x.GrantedByName, x.RevokedByName)
	}, keys, func(x roles.Holder, k string) (string, string) {
		switch k {
		case "state":
			st := string(x.StateAt(now))
			return st, v.T("web.access.state." + st)
		case "role":
			return x.Role, v.T("role.name." + x.Role)
		}
		if x.ScopeID == nil {
			return "institution", where(v, x)
		}
		return x.ScopeID.String(), where(v, x)
	})
	fs := []web.Filter{
		{Key: "state", Label: v.T("web.access.col.state"), Options: ordered(opts["state"], "active", "scheduled", "expired", "revoked")},
		{Key: "unit", Label: v.T("web.access.col.where"), Options: sortedByLabel(opts["unit"])},
	}
	if withRole {
		fs = append(fs, web.Filter{Key: "role", Label: v.T("web.access.col.role"), Options: sortedByLabel(opts["role"])})
	}
	match := v.T(plural(len(rows), "web.access.match_assignment", "web.access.match_assignments"))
	return rows, t.Filters(v, match, len(rows), fs...)
}

func sortedByLabel(opts []web.FilterValue) []web.FilterValue {
	slices.SortStableFunc(opts, func(a, b web.FilterValue) int { return strings.Compare(a.Label, b.Label) })
	return opts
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
	var all []roles.Holder
	switch pv.Tab {
	case "people":
		all, err = h.d.Roles.Holders(ctx, roles.Filter{Role: key, State: "current"}, maxHolders)
	case "history":
		all, err = h.d.Roles.Holders(ctx, roles.Filter{Role: key}, maxHolders)
	default:
		pv.Tab, pv.Matrix = "permissions", matrixFor(v, key)
	}
	if err != nil {
		h.problem(w, r, err)
		return
	}
	if id, err := uuid.Parse(r.URL.Query().Get("revoke")); err == nil {
		for i := range all {
			if all[i].ID == id {
				pv.Revoke = &all[i]
			}
		}
	}
	if pv.Tab != "permissions" {
		pv.Table = tableOf(r.URL, "/admin/roles/"+key, "tab", "state", "unit")
		var rows []roles.Holder
		rows, pv.FilterBar = holderFilters(v, pv.Table, all, false)
		pv.Total, pv.Holders = len(rows), web.Slice(&pv.Table, rows)
		pv.Pager = pv.Table.Pager(v, len(rows), len(pv.Holders))
		pv.Me = callerID(ctx)
		pv.Bulk = endBulk(v, pv.Table, "holders-bulk", "/admin/roles/"+key+"/bulk", pv.CanAssign, pv.Me, pv.Holders)
	}
	pv.Report = web.BulkReportOf(r)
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
	hs, err := h.d.Roles.Holders(ctx, roles.Filter{Roles: roles.Keys()}, maxHolders)
	if err != nil {
		h.problem(w, r, err)
		return
	}
	p := historyView{Table: tableOf(r.URL, "/admin/roles/history", "state", "unit", "role"), CanAssign: h.d.Roles.CanAssign(ctx)}
	var rows []roles.Holder
	rows, p.FilterBar = holderFilters(v, p.Table, hs, true)
	p.Total, p.Rows = len(rows), web.Slice(&p.Table, rows)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Rows))
	p.Me, p.Report = callerID(ctx), web.BulkReportOf(r)
	p.Bulk = endBulk(v, p.Table, "history-bulk", "/admin/roles/history/bulk", p.CanAssign, p.Me, p.Rows)
	web.Render(w, r, http.StatusOK, v, historyPage(v, h.shellFor(r, v, "roles"), p))
}

// historyView is the change history of every role: a page of the assignments, newest first.
type historyView struct {
	Rows      []roles.Holder
	Total     int
	CanAssign bool
	Table     web.Table
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
	Bulk      *c.BulkProps       // for who may assign: end the current ones many at once
	Report    *c.BulkReportProps // what a bulk action just did
	Me        uuid.UUID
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
	Table     web.Table
	FilterBar c.FilterBarProps
	Pager     c.PagerProps
}

// vacantOnly keeps the faculties with a post nobody holds, and under them the departments
// with one.
func vacantOnly(n scopeNode) scopeNode {
	out := n
	out.Children = nil
	for _, f := range n.Children {
		g := f
		g.Children = nil
		for _, d := range f.Children {
			if len(d.Vacant) > 0 {
				g.Children = append(g.Children, d)
			}
		}
		if len(f.Vacant) > 0 || len(g.Children) > 0 {
			out.Children = append(out.Children, g)
		}
	}
	return out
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
	t := tableOf(r.URL, "/admin/scopes", "view", "posts")
	pv := scopesPage{All: t.Get("view") == "all", Q: t.Get("q"), CanAssign: h.d.Roles.CanAssign(ctx), Table: t}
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
	// The table's rows are the faculties and schools, each with its departments under it.
	shown := pv.Tree
	if pv.Q != "" {
		shown = filterTree(shown, pv.Q)
	}
	vacant := vacantOnly(shown)
	if t.Get("posts") == "vacant" {
		shown = vacant
	}
	posts := web.Filter{Key: "posts", Label: v.T("web.access.scopes.posts"),
		Options: []web.FilterValue{{Value: "vacant", Label: v.T("web.access.scopes.vacant_posts"), Count: len(vacant.Children)}}}
	n := len(shown.Children)
	pv.Tree = shown
	pv.Tree.Children = web.Slice(&pv.Table, shown.Children)
	pv.FilterBar = pv.Table.Filters(v, v.T(plural(n, "web.access.scopes.match_one", "web.access.scopes.match")), n, posts)
	pv.Pager = pv.Table.Pager(v, n, len(pv.Tree.Children))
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
