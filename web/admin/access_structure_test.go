package admin

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/web"
	c "unisys/web/components"
)

func testTable(t *testing.T, raw, path string, keys ...string) web.Table {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return tableOf(u, path, keys...)
}

func noKeys(t *testing.T, html string) {
	t.Helper()
	for _, k := range []string{"web.access.", "web.structure.", "web.table."} {
		if i := strings.Index(html, k); i >= 0 {
			t.Fatalf("untranslated key near %q", html[i:min(i+60, len(html))])
		}
	}
}

// tableOf keeps only the table's keys: an open overlay doesn't follow the filter links.
func TestTableOfKeepsTableKeys(t *testing.T) {
	tb := testTable(t, "/admin/scopes/assign?assign=1&role=dean&view=all&q=sci&page=2", "/admin/scopes", "view", "posts")
	if got := tb.Href("posts", "vacant"); got != "/admin/scopes?posts=vacant&q=sci&view=all" {
		t.Fatal(got)
	}
	if keep := tb.Keep("q"); len(keep) != 1 || keep["view"] != "all" {
		t.Fatal(keep)
	}
}

// facets: a filter's counts are the rows the search and the other filters let through.
func TestFacets(t *testing.T) {
	type row struct{ name, colour, size string }
	rows := []row{{"a", "red", "s"}, {"b", "red", "l"}, {"c", "blue", "l"}, {"d", "blue", "l"}, {"e", "green", "s"}}
	tb := testTable(t, "/x?colour=blue&q=", "/x", "colour", "size")
	in, opts := facets(tb, rows, func(r row) bool { return r.name != "d" }, []string{"colour", "size"}, func(r row, k string) (string, string) {
		if k == "colour" {
			return r.colour, strings.ToUpper(r.colour)
		}
		return r.size, r.size
	})
	if len(in) != 1 || in[0].name != "c" {
		t.Fatalf("%+v", in)
	}
	// colour counts ignore the colour filter (d isn't found); size counts are the blue rows only.
	if fmt.Sprint(opts["colour"]) != "[{red RED 2} {blue BLUE 1} {green GREEN 1}]" || fmt.Sprint(opts["size"]) != "[{s s 0} {l l 1}]" {
		t.Fatalf("%v", opts)
	}
	if got := ordered(opts["colour"], "green", "blue"); got[0].Value != "green" || got[2].Value != "red" {
		t.Fatalf("%v", got)
	}
}

func testFaculties(n int) []orgunit.Node {
	var out []orgunit.Node
	for i := range n {
		f := orgunit.Node{Unit: orgunit.Unit{ID: uuid.New(), Type: orgunit.TypeFaculty, Code: fmt.Sprintf("F%02d", i),
			NameEN: fmt.Sprintf("Faculty %02d", i), NameFR: fmt.Sprintf("Faculté %02d", i), Status: orgunit.StatusActive}}
		if i%2 == 0 {
			f.Head = &orgunit.Head{Name: "Ama Dean"}
		}
		if i == 1 {
			f.Type = orgunit.TypeSchool
		}
		if i >= n-2 {
			f.Status = orgunit.StatusProposed
		}
		f.Departments = []orgunit.Node{{Unit: orgunit.Unit{ID: uuid.New(), Type: orgunit.TypeDepartment, Code: fmt.Sprintf("D%02d", i),
			NameEN: fmt.Sprintf("Department %02d", i), NameFR: fmt.Sprintf("Département %02d", i), Status: orgunit.StatusActive}}}
		out = append(out, f)
	}
	return out
}

func TestStructureTables(t *testing.T) {
	v := testView(t, "en")
	s := orgunit.Structure{Faculties: testFaculties(32)}

	// Faculties: 30 active (25 on the first page), Dean filter, type filter (there is a school).
	p := structurePage{S: s, Tab: "faculties", Counts: map[string]int{}}
	p.facultiesTable(v, testTable(t, "/admin/structure/faculties?new=1", "/admin/structure", "show", "setup", "dean", "type"))
	if p.Total != 30 || len(p.Faculties) != 25 || p.ShowCounts["active"] != 30 || p.ShowCounts["proposed"] != 2 {
		t.Fatalf("%d %d %v", p.Total, len(p.Faculties), p.ShowCounts)
	}
	html := renderPage(t, v, structurePageView(v, c.ShellProps{}, p))
	noKeys(t, html)
	want(t, html, `class="c-filterbar"`, "30 faculties match", `href="/admin/structure?dean=vacant"`, `href="/admin/structure?type=school"`,
		`href="/admin/structure?setup=notready"`, "1–25 of 30", `href="/admin/structure?page=2"`, `href="/admin/structure?show=proposed"`)

	// A filter is a chip; the status tabs keep it and go back to page 1.
	p = structurePage{S: s, Tab: "faculties", Counts: map[string]int{}}
	p.facultiesTable(v, testTable(t, "/admin/structure?dean=vacant&q=faculty&page=2", "/admin/structure", "show", "setup", "dean", "type"))
	if p.Total != 15 || len(p.Faculties) != 15 || p.Table.Page != 1 || p.ShowCounts["proposed"] != 0 {
		t.Fatalf("%d %d %d %v", p.Total, len(p.Faculties), p.Table.Page, p.ShowCounts)
	}
	html = renderPage(t, v, structurePageView(v, c.ShellProps{}, p))
	want(t, html, "Dean is", "Vacant", `href="/admin/structure?q=faculty"`, `href="/admin/structure?dean=vacant&amp;q=faculty&amp;show=proposed"`,
		`<input type="hidden" name="dean" value="vacant">`, "15 faculties match")

	// Departments: by faculty and head.
	var depts []deptRow
	for _, f := range s.Faculties {
		depts = append(depts, deptRow{D: f.Departments[0], Faculty: f})
	}
	p = structurePage{S: s, Tab: "departments", Counts: map[string]int{}}
	p.departmentsTable(v, testTable(t, "/admin/structure?tab=departments&faculty="+s.Faculties[3].ID.String(), "/admin/structure", "tab", "faculty", "head"), depts)
	if p.Total != 1 || p.Rows[0].D.Code != "D03" {
		t.Fatalf("%+v", p.Rows)
	}
	html = renderPage(t, v, structurePageView(v, c.ShellProps{}, p))
	noKeys(t, html)
	want(t, html, "Faculty is", "F03 · Faculty 03", `href="/admin/structure?tab=departments"`, "Head of department", "1 department matches",
		`<input type="hidden" name="tab" value="departments">`)

	// A faculty's departments: an overlay's keys stay out of the table's links.
	f := s.Faculties[0]
	f.Departments = append(f.Departments, orgunit.Node{Unit: orgunit.Unit{ID: uuid.New(), Code: "OLD", NameEN: "Old", Status: orgunit.StatusArchived}})
	fp := facultyPage{F: f, Show: "active", Counts: map[string]int{}}
	fp.deptTable(v, testTable(t, "/admin/structure/x?edit=1&glance=1", facultyHref(fp, ""), "show", "head", "glance"))
	if fp.Total != 1 || fp.Vacant != 1 || fp.ShowCounts["archived"] != 1 {
		t.Fatalf("%d %d %v", fp.Total, fp.Vacant, fp.ShowCounts)
	}
	html = renderPage(t, v, facultyPageView(v, c.ShellProps{}, fp))
	noKeys(t, html)
	want(t, html, `href="`+facultyHref(fp, "glance=1&amp;show=archived")+`"`, `href="`+facultyHref(fp, "glance=1&amp;head=vacant")+`"`, "1 department matches", `class="c-pager"`)
}

func TestRolesTables(t *testing.T) {
	v := testView(t, "en")
	unit := uuid.New()
	var hs []roles.Holder
	for i := range 30 {
		x := roles.Holder{GivenNames: "Person", FamilyName: fmt.Sprintf("%02d", i), UnitCode: "SC", UnitNameEN: "Science"}
		x.ID, x.Role, x.ScopeID = uuid.New(), "dean", &unit
		x.ValidFrom = nowFor().AddDate(0, 0, -1)
		if i >= 25 {
			x.ValidFrom = nowFor().AddDate(0, 1, 0)
		}
		hs = append(hs, x)
	}
	role, _ := roles.Lookup("dean")
	p := rolePage{Role: role, Name: "Dean", Tab: "people", CanAssign: true}
	p.Table = testTable(t, "/admin/roles/dean?tab=people&revoke=x", "/admin/roles/dean", "tab", "state", "unit")
	rows, fb := holderFilters(v, p.Table, hs, false)
	p.FilterBar, p.Total, p.Holders = fb, len(rows), web.Slice(&p.Table, rows)
	p.Pager = p.Table.Pager(v, len(rows), len(p.Holders))
	html := renderPage(t, v, roleDetailPage(v, c.ShellProps{}, p))
	noKeys(t, html)
	want(t, html, "30 assignments match", "1–25 of 30", `href="/admin/roles/dean?page=2&amp;tab=people"`,
		`href="/admin/roles/dean?state=scheduled&amp;tab=people"`, `href="/admin/roles/dean?tab=people&amp;unit=`+unit.String()+`"`)

	p.Table = testTable(t, "/admin/roles/dean?tab=people&state=scheduled", "/admin/roles/dean", "tab", "state", "unit")
	rows, p.FilterBar = holderFilters(v, p.Table, hs, false)
	if len(rows) != 5 || len(p.FilterBar.Chips) != 1 || p.FilterBar.Chips[0].Remove != "/admin/roles/dean?tab=people" {
		t.Fatalf("%d %+v", len(rows), p.FilterBar.Chips)
	}

	// The history of every role filters by role too.
	ht := testTable(t, "/admin/roles/history?q=person+07", "/admin/roles/history", "state", "unit", "role")
	rows, fb = holderFilters(v, ht, hs, true)
	if len(rows) != 1 || len(fb.Add) != 3 {
		t.Fatalf("%d %+v", len(rows), fb.Add)
	}
}

func TestScopesVacantOnly(t *testing.T) {
	root := scopeNode{Name: "U", Kind: "institution", Children: []scopeNode{
		{Name: "A", Kind: "faculty", Vacant: []string{"dean"}, Children: []scopeNode{{Name: "A1"}}},
		{Name: "B", Kind: "faculty", Children: []scopeNode{{Name: "B1", Kind: "department", Vacant: []string{"hod"}}, {Name: "B2"}}},
		{Name: "C", Children: []scopeNode{{Name: "C1"}}},
	}}
	got := vacantOnly(root)
	if len(got.Children) != 2 || len(got.Children[0].Children) != 0 || len(got.Children[1].Children) != 1 || got.Children[1].Children[0].Name != "B1" {
		t.Fatalf("%+v", got)
	}
	v := testView(t, "fr")
	p := scopesPage{Tree: got, Table: testTable(t, "/admin/scopes?posts=vacant", "/admin/scopes", "view", "posts")}
	p.FilterBar = p.Table.Filters(v, "2", 2, web.Filter{Key: "posts", Label: v.T("web.access.scopes.posts"),
		Options: []web.FilterValue{{Value: "vacant", Label: v.T("web.access.scopes.vacant_posts")}}})
	p.Pager = p.Table.Pager(v, 2, 2)
	html := renderPage(t, v, scopesPageView(v, c.ShellProps{}, p))
	noKeys(t, html)
	want(t, html, "Postes de direction :", `href="/admin/scopes"`, `href="/admin/scopes?posts=vacant&amp;view=all"`, "1–2 sur 2")
}

// Heads waiting in bulk: rows whose head the caller may decide or withdraw get a tick box with
// the appointment's id and version; others none; a caller with nothing to act on gets no bar.
func TestStructureHeadsBulk(t *testing.T) {
	v := testView(t, "en")
	fs := testFaculties(6)
	mine, theirs := uuid.New(), uuid.New()
	fs[1].Pending = &orgunit.Head{Name: "Kofi Proposed", AppointmentID: &mine}
	fs[3].Pending = &orgunit.Head{Name: "Esi Other", AppointmentID: &theirs}
	s := orgunit.Structure{Faculties: fs}
	acts := headActs{Decide: map[uuid.UUID]roles.Appointment{mine: {ID: mine, Version: 3}}, Withdraw: map[uuid.UUID]roles.Appointment{}}

	p := structurePage{S: s, Tab: "faculties", Counts: map[string]int{}}
	p.facultiesTable(v, testTable(t, "/admin/structure?dean=pending", "/admin/structure", "show", "setup", "dean", "type"))
	if len(p.Faculties) != 2 {
		t.Fatalf("pending: %d", len(p.Faculties))
	}
	p.Bulk = headBulk(v, p.Table, "faculties-bulk", "/admin/structure/bulk", acts, p.Faculties)
	if p.Bulk == nil || len(p.Bulk.Actions) != 2 {
		t.Fatalf("bar: %+v", p.Bulk)
	}
	p.Heads = &acts
	html := renderPage(t, v, structurePageView(v, c.ShellProps{}, p))
	noKeys(t, html)
	want(t, html, `id="faculties-bulk"`, `value="`+mine.String()+`:3" form="faculties-bulk"`, `aria-label="Select Kofi Proposed · Faculty 01"`,
		`name="back" value="/admin/structure?dean=pending"`, `value="confirm"`, "Decline selected")
	if strings.Contains(html, theirs.String()+":") || strings.Contains(html, fs[1].ID.String()+":") {
		t.Fatal("a tick box for a row the caller can't act on, or the unit's id")
	}

	// who may propose withdraws; someone with neither gets no bar
	w := headActs{Decide: map[uuid.UUID]roles.Appointment{}, Withdraw: map[uuid.UUID]roles.Appointment{theirs: {ID: theirs, Version: 1}}}
	if b := headBulk(v, p.Table, "f", "/x", w, p.Faculties); b == nil || len(b.Actions) != 1 || b.Actions[0].Value != "withdraw" || b.Actions[0].Confirm == "" {
		t.Fatalf("withdraw bar: %+v", b)
	}
	if b := headBulk(v, p.Table, "f", "/x", headActs{}, p.Faculties); b != nil {
		t.Fatal("a bar for nobody")
	}

	// a faculty's departments
	d := uuid.New()
	f := fs[0]
	f.Departments[0].Pending = &orgunit.Head{Name: "Abena Hod", AppointmentID: &d}
	da := headActs{Decide: map[uuid.UUID]roles.Appointment{d: {ID: d, Version: 2}}}
	fp := facultyPage{F: f, Show: "active", Counts: map[string]int{}}
	fp.deptTable(v, testTable(t, "/admin/structure/x?head=pending", facultyHref(fp, ""), "show", "head", "glance"))
	fp.Bulk, fp.Heads = headBulk(v, fp.Table, "depts-bulk", "/admin/structure/"+f.ID.String()+"/bulk", da, fp.Depts), &da
	html = renderPage(t, v, facultyPageView(v, c.ShellProps{}, fp))
	noKeys(t, html)
	want(t, html, `action="/admin/structure/`+f.ID.String()+`/bulk"`, `value="`+d.String()+`:2" form="depts-bulk"`)
}

// Ending roles in bulk: who may assign gets tick boxes on current rows that aren't theirs.
func TestRolesEndBulk(t *testing.T) {
	v := testView(t, "en")
	me, unit := uuid.New(), uuid.New()
	var hs []roles.Holder
	for i := range 3 {
		x := roles.Holder{GivenNames: "Person", FamilyName: fmt.Sprintf("%02d", i), UnitCode: "SC", UnitNameEN: "Science"}
		x.ID, x.Role, x.ScopeID, x.Version, x.UserID = uuid.New(), "dean", &unit, 1, uuid.New()
		x.ValidFrom = nowFor().AddDate(0, 0, -2)
		hs = append(hs, x)
	}
	hs[1].UserID = me
	ended := nowFor().AddDate(0, 0, -1)
	hs[2].RevokedAt, hs[2].ValidTo = &ended, &ended
	role, _ := roles.Lookup("dean")
	p := rolePage{Role: role, Name: "Dean", Tab: "people", CanAssign: true, Me: me, Holders: hs}
	p.Table = testTable(t, "/admin/roles/dean?tab=people", "/admin/roles/dean", "tab", "state", "unit")
	p.Bulk = endBulk(v, p.Table, "holders-bulk", "/admin/roles/dean/bulk", true, me, hs)
	html := renderPage(t, v, roleDetailPage(v, c.ShellProps{}, p))
	noKeys(t, html)
	want(t, html, `action="/admin/roles/dean/bulk"`, `value="`+hs[0].ID.String()+`:1" form="holders-bulk"`, "End selected",
		`aria-label="Select Person 00 · Dean · Science"`, `name="reason"`)
	for _, x := range hs[1:] {
		if strings.Contains(html, x.ID.String()+":1") {
			t.Fatalf("tick box for %s", x.Name())
		}
	}
	if endBulk(v, p.Table, "f", "/x", false, me, hs) != nil || endBulk(v, p.Table, "f", "/x", true, me, hs[1:]) != nil {
		t.Fatal("a bar without the right, or with nothing to end")
	}
	hv := historyView{Rows: hs, CanAssign: true, Me: me, Table: testTable(t, "/admin/roles/history", "/admin/roles/history", "state", "unit", "role")}
	hv.Bulk = endBulk(v, hv.Table, "history-bulk", "/admin/roles/history/bulk", true, me, hs)
	html = renderPage(t, v, historyPage(v, c.ShellProps{}, hv))
	noKeys(t, html)
	want(t, html, `value="`+hs[0].ID.String()+`:1" form="history-bulk"`)
}
