//go:build integration

package web

import (
	"strings"
	"testing"
)

// A page someone can't open says so in its own words, and the rail doesn't lead there.
// Before: every staff 403 was titled "Only the system administrator can run set-up", and the
// rail sent the system administrator to Students, which isn't theirs.
func TestNoAccessPages(t *testing.T) {
	a := integrationApp(t)
	const setupTitle = "Only the system administrator can run set-up"
	const noAccess = "You can&#39;t open this page"
	studentsLink := `href="/admin/students"`

	cases := []struct {
		user           string
		studentsStatus int
		railLinks      bool // Students is a link in the rail on their Home
	}{
		{"sysadmin", 403, false},
		{"bursar", 403, false},
		{"registrar", 200, true},
		{"officer", 200, true}, // a faculty officer: their faculty's records
	}
	for _, c := range cases {
		b := webSession(t, a, "uba", c.user)
		st, home, _ := b.get("/home")
		if st != 200 || strings.Contains(home, studentsLink) != c.railLinks {
			t.Errorf("%s: Home %d, Students link in the rail: %v", c.user, st, strings.Contains(home, studentsLink))
		}
		st, page, _ := b.get("/admin/students")
		if st != c.studentsStatus {
			t.Errorf("%s: /admin/students %d", c.user, st)
		}
		if st == 403 && (!strings.Contains(page, noAccess) || strings.Contains(page, setupTitle) || !strings.Contains(page, "c-empty")) {
			t.Errorf("%s: the locked state isn't the general one", c.user)
		}
	}

	// Set-up keeps its own words, for anyone but the system administrator.
	st, page, _ := webSession(t, a, "uba", "registrar").get("/setup")
	if st != 403 || !strings.Contains(page, setupTitle) || strings.Contains(page, noAccess) {
		t.Errorf("registrar at /setup: %d", st)
	}
	// A student who wanders into the staff area sees the general state, not set-up's.
	st, page, _ = webSession(t, a, "uba", "student01").get("/admin/students")
	if st != 403 || !strings.Contains(page, noAccess) {
		t.Errorf("student at /admin/students: %d", st)
	}
}
