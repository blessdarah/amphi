//go:build integration

package web

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"unisys/internal/foundation/roles"
)

// A-02 in the web app (Paper P0-02): roles and what they can do, who holds them where,
// assigning and ending a role, duty rules, history and the preview.
func TestWebRolesAndAccess(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	sa, registrar, bursar := webSession(t, a, slug, "sysadmin"), webSession(t, a, slug, "registrar"), webSession(t, a, slug, "bursar")

	// A faculty to appoint a dean over.
	st, fac := as(t, a, slug, "registrar").Do("POST", "/v1/faculties", map[string]any{"code": "FA" + letters(3), "nameEn": "Faculty of Arts", "nameFr": "Faculté des Arts"})
	if st != 201 {
		t.Fatalf("faculty: %d %v", st, fac)
	}
	facID := fac["id"].(string)

	// Who sees what: the bursar can't; the registrar reads; only the system administrator assigns.
	if st, body, _ := bursar.get("/admin/roles"); st != 403 || !strings.Contains(body, "Roles are for system admins") {
		t.Fatalf("bursar: %d", st)
	}
	if st, body, _ := registrar.get("/admin/roles"); st != 200 || !strings.Contains(body, "Director of Academic Affairs") || strings.Contains(body, "Assign a role") {
		t.Fatalf("registrar: %d", st)
	}
	st, body, _ := sa.get("/admin/roles")
	if st != 200 || !strings.Contains(body, "Assign a role") || !strings.Contains(body, `href="/admin/roles/hod"`) {
		t.Fatalf("sysadmin: %d", st)
	}
	if st, body, _ := sa.get("/admin/roles?q=bursar"); st != 200 || !strings.Contains(body, "Fee structures") || strings.Contains(body, "Head of Department") {
		t.Fatalf("search: %d", st)
	}
	// The records table: a filter is a chip, the tabs keep it, the footer pages.
	if st, body, _ := sa.get("/admin/roles?scope=department&page=3"); st != 200 || !strings.Contains(body, "Scope level is") ||
		!strings.Contains(body, `href="/admin/roles/hod"`) || strings.Contains(body, `href="/admin/roles/bursar"`) ||
		!strings.Contains(body, `href="/admin/roles?scope=department&amp;show=vacant"`) || !strings.Contains(body, `aria-label="Remove filter: Scope level is Department"`) ||
		!strings.Contains(body, `class="c-pager"`) || !strings.Contains(body, `<input type="hidden" name="scope" value="department">`) {
		t.Fatalf("scope filter: %d", st)
	}

	// A role's permissions come from the policy: the HOD edits courses, only in their department.
	if st, body, _ := sa.get("/admin/roles/hod"); st != 200 || !strings.Contains(body, "Edit: Allowed · Department") || !strings.Contains(body, "Approve: Not allowed") {
		t.Fatalf("hod matrix: %d", st)
	}
	if st, _, _ := sa.get("/admin/roles/nobody"); st != 404 {
		t.Fatalf("unknown role: %d", st)
	}

	// Assigning: a faculty role needs a faculty; nobody appoints themselves; then it works.
	form := func(user, role, unit string) url.Values {
		return url.Values{"user": {user}, "role": {role}, "unit": {unit}, "reason": {"Senate minute 2026/41"}}
	}
	regUser := seedID(slug, "user:registrar").String()
	if st, body, _ := sa.post("/admin/scopes/assign", form(regUser, "dean", "")); st != 422 || !strings.Contains(body, "Choose a unit of the role") {
		t.Fatalf("no unit: %d", st)
	}
	if st, body, _ := sa.post("/admin/scopes/assign", form(seedID(slug, "user:sysadmin").String(), "dean", facID)); st != 422 ||
		!strings.Contains(body, "your own roles") {
		t.Fatalf("self: %d", st)
	}
	if st, _, to := sa.post("/admin/scopes/assign", form(regUser, "dean", facID)); st != 303 || to != "/admin/scopes" {
		t.Fatalf("assign: %d %s", st, to)
	}
	if st, _, _ := registrar.post("/admin/scopes/assign", form(seedID(slug, "user:bursar").String(), "dean", facID)); st != 403 {
		t.Fatalf("registrar assigns: %d", st)
	}
	if st, body, _ := sa.get("/admin/scopes"); st != 200 || !strings.Contains(body, "Faculty of Arts") || !strings.Contains(body, "Dean") ||
		!strings.Contains(body, "r. Test") {
		t.Fatalf("scopes: %d", st)
	}
	if st, body, _ := sa.get("/admin/scopes?assign=1&role=dean&who=bursar"); st != 200 || !strings.Contains(body, "Assign a role") || !strings.Contains(body, "bursar Test") {
		t.Fatalf("drawer search: %d", st)
	}
	// Scopes: vacant posts as a filter; the drawer's keys don't follow the table's links.
	if st, body, _ := sa.get("/admin/scopes?posts=vacant"); st != 200 || !strings.Contains(body, "Head posts is") ||
		strings.Contains(body, "Faculty of Arts") || !strings.Contains(body, `class="c-pager"`) {
		t.Fatalf("scopes filter: %d", st)
	}
	if st, body, _ := sa.get("/admin/scopes?posts=vacant&assign=1"); st != 200 || !strings.Contains(body, `href="/admin/scopes?posts=vacant&amp;view=all"`) {
		t.Fatalf("scopes with the drawer: %d", st)
	}
	// A role's people: search, state and unit filters, pager.
	if st, body, _ := sa.get("/admin/roles/dean?tab=people&state=active"); st != 200 || !strings.Contains(body, "1 assignment matches") ||
		!strings.Contains(body, "State is") || !strings.Contains(body, `href="/admin/roles/dean?tab=people"`) || !strings.Contains(body, "registrar Test") {
		t.Fatalf("people filter: %d", st)
	}
	if st, body, _ := sa.get("/admin/roles/dean?tab=people&q=nobody-here"); st != 200 || !strings.Contains(body, "0 assignments match") {
		t.Fatalf("people search: %d", st)
	}

	// Ending it: the dialog, a refusal for the registrar, then the system administrator ends it.
	hs, err := a.Services().Roles.Holders(sessionCtx(t, a, slug), roles.Filter{Role: "dean", State: "current"}, 10)
	if err != nil || len(hs) != 1 {
		t.Fatalf("holders: %v %v", hs, err)
	}
	id := hs[0].ID.String()
	if st, body, _ := sa.get("/admin/roles/dean?tab=people&revoke=" + id); st != 200 || !strings.Contains(body, "End registrar Test&#39;s role as Dean?") {
		t.Fatalf("dialog: %d", st)
	}
	revoke := url.Values{"version": {strconv.Itoa(hs[0].Version)}, "reason": {"Term ended"}, "back": {"/admin/roles/dean?tab=people&revoke=" + id}}
	if st, _, _ := registrar.post("/admin/role-assignments/"+id+"/revoke", revoke); st != 403 && st != 422 {
		t.Fatalf("registrar ends: %d", st)
	}
	if st, _, to := sa.post("/admin/role-assignments/"+id+"/revoke", revoke); st != 303 || to != "/admin/roles/dean?tab=people" {
		t.Fatalf("end: %d %s", st, to)
	}
	if st, body, _ := sa.get("/admin/roles/history"); st != 200 || !strings.Contains(body, "Ended early") || !strings.Contains(body, "Term ended") {
		t.Fatalf("history: %d", st)
	}
	if st, body, _ := sa.get("/admin/roles/history?role=dean&state=revoked"); st != 200 || !strings.Contains(body, "Role is") || !strings.Contains(body, "Term ended") ||
		!strings.Contains(body, `href="/admin/roles/history?role=dean"`) || !strings.Contains(body, "Clear filters") || !strings.Contains(body, `class="c-pager"`) {
		t.Fatalf("history filter: %d", st)
	}

	// Duty rules and the preview.
	if st, body, _ := sa.get("/admin/roles/duties"); st != 200 || !strings.Contains(body, "Proposer isn&#39;t the approver") || !strings.Contains(body, "BR-ACCESS-009") {
		t.Fatalf("duties: %d", st)
	}
	if st, body, _ := sa.get("/admin/roles/preview?user=" + regUser); st != 200 || !strings.Contains(body, "Registrar") || !strings.Contains(body, "Why things are hidden") {
		t.Fatalf("preview: %d", st)
	}
}
