//go:build integration

package web

import (
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// A faculty's tabs (A-03): Overview, Staff, Programmes, Budget and History beside Departments.
// On a throwaway school the system administrator creates a faculty with its Dean and a
// department; the tabs show them, and History reads them back from the audit log. The bursar
// sees the faculty but not who holds which role, nor the log.
func TestWebFacultyTabs(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"tanyi": ""})
	sa, bursar := webSession(t, a, slug, "sysadmin"), webSession(t, a, slug, "bursar")

	st, _, page := sa.post("/admin/structure/faculties", url.Values{"nameEn": {"Faculty of Science"}, "nameFr": {"Faculté des Sciences"},
		"code": {"SC"}, "type": {"faculty"}, "head": {seedID(slug, "user:tanyi").String()}, "years": {"3"}})
	if st != 303 || !strings.HasPrefix(page, "/admin/structure/") {
		t.Fatalf("create: %d %s", st, page)
	}
	if st, _, _ := sa.post(page+"/departments", url.Values{"nameEn": {"Computer Science"}, "nameFr": {"Informatique"}, "code": {"CSC"}}); st != 303 {
		t.Fatalf("department: %d", st)
	}
	f, _ := mustStructure(t, a, slug).Find(uuid.MustParse(strings.TrimPrefix(page, "/admin/structure/")))

	get := func(b browser, path string, want ...string) string {
		t.Helper()
		st, body, _ := b.get(path)
		if st != 200 {
			t.Fatalf("%s: %d", path, st)
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q", path, w)
			}
		}
		return body
	}

	// Departments stays the default; every tab is a link, and an unknown tab is Departments.
	get(sa, page, `href="`+page+`?tab=overview"`, `href="`+page+`?tab=history"`, "Search departments")
	get(sa, page+"?tab=nonsense", "Search departments")

	// Overview: the facts, the Dean, the department without a head, and what just happened.
	get(sa, page+"?tab=overview", "About", "Faculty", "Leadership", "tanyi Test", "Needs attention",
		"Computer Science has no head of department.", "Recent activity", "Faculty of Science created")

	// Staff: the Dean, filterable by the units someone holds a role in (not the empty department).
	body := get(sa, page+"?tab=staff", "tanyi Test", "Dean", `?tab=staff&amp;unit=`+f.ID.String(), "1 person")
	if strings.Contains(body, "unit="+f.Departments[0].ID.String()) {
		t.Error("staff: a filter tab for a department nobody holds a role in")
	}
	get(sa, page+"?tab=staff&q=nobody", "No one matches")

	// Programmes: none yet, on every status.
	get(sa, page+"?tab=programmes", "No open programmes", "Closed to intake")
	get(sa, page+"?tab=programmes&show=retired", "No retired programmes")

	get(sa, page+"?tab=budget", "Budgets aren&#39;t set up yet")

	// History: the faculty, its department and the Dean's role, newest first.
	body = get(sa, page+"?tab=history", "What happened", "Faculty of Science created", "Computer Science created", "tanyi Test became Dean")
	if strings.Index(body, "Computer Science created") > strings.Index(body, "Faculty of Science created") {
		t.Error("history: not newest first")
	}

	// The bursar: the faculty and its leadership, not the role holders' list or the log.
	get(bursar, page+"?tab=staff", "This is outside your scope", "Role holders are visible to")
	get(bursar, page+"?tab=history", "This is outside your scope")
	body = get(bursar, page+"?tab=overview", "Leadership", "tanyi Test", "Needs attention")
	if strings.Contains(body, "Recent activity") || strings.Contains(body, "See all staff") {
		t.Error("bursar overview: shows history or the staff link")
	}
}
