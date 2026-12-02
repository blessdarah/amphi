//go:build integration

package web

import (
	"strings"
	"testing"
)

// The seeded superadmin (uba) opens every admin page, including the ones each held by a
// different role: roles (system administrator), fee structures (bursar), status requests
// (registrar, Vice-Deans), the registration window (registrar) … Tests run with APP_ENV=test,
// where the role counts.
func TestWebSuperAdminOpensEveryAdminPage(t *testing.T) {
	a := integrationApp(t)
	sa := webSession(t, a, "uba", "superadmin")
	for _, p := range []string{
		"/home",
		"/admin/structure", "/admin/structure?tab=departments", "/admin/structure/import",
		"/admin/roles", "/admin/roles/duties", "/admin/roles/history", "/admin/scopes", "/admin/staff", "/admin/audit",
		"/admin/students", "/admin/students/corrections", "/admin/students/documents", "/admin/students/status-requests",
		"/admin/matriculation", "/admin/matriculation/import", "/admin/matriculation/migrate",
		"/admin/offerings", "/admin/registration", "/admin/registration/exceptions",
		"/admin/fees/structures", "/admin/reconciliation",
		"/admin/announcements", "/admin/announcements/new",
	} {
		st, body, to := sa.get(p)
		if st != 200 {
			t.Errorf("%s: %d %s", p, st, to)
			continue
		}
		if strings.Contains(body, "You can&#39;t open this page") || strings.Contains(body, "This is outside your scope") {
			t.Errorf("%s: shows a no-access state", p)
		}
	}
}
