//go:build integration

package foundation

import (
	"context"
	"testing"
)

// GET /v1/me for a staff member, a student and someone at a school with only core modules.
func TestMe(t *testing.T) {
	a := integrationApp(t)

	// The HOD of Computer Science: one department role, a staff record, every module on.
	st, b := as(t, a, "uba", "hod_csc").Do("GET", "/v1/me", nil)
	if st != 200 || b["givenNames"] != "Emmanuel" || b["displayName"] != "Emmanuel Fon" || b["student"] != nil {
		t.Fatalf("hod: %d %v", st, b)
	}
	inst := b["institution"].(map[string]any)
	if inst["slug"] != "uba" || inst["status"] != "active" || inst["timeZone"] != "Africa/Douala" {
		t.Fatalf("institution: %v", inst)
	}
	roles := b["roles"].([]any)
	if len(roles) != 1 {
		t.Fatalf("roles: %v", roles)
	}
	r := roles[0].(map[string]any)
	u, _ := r["unit"].(map[string]any)
	if r["role"] != "hod" || r["scope"] != "department" || r["roleName"] == "" || r["roleName"] == "role.name.hod" ||
		u == nil || u["code"] != "CSC" || u["id"] != seedID("uba", "dept:CSC").String() || u["name"] != "Computer Science" {
		t.Fatalf("hod role: %v", r)
	}
	if s, _ := b["staff"].(map[string]any); s == nil || s["contract"] != "permanent" || s["email"] != "hod_csc@uba.localhost" {
		t.Fatalf("staff: %v", b["staff"])
	}
	if n := len(b["modules"].([]any)); n != 30 {
		t.Fatalf("modules: %d", n)
	}

	// French: role and unit names follow the language.
	fr := as(t, a, "uba", "hod_csc")
	fr.Locale = "fr"
	_, b = fr.Do("GET", "/v1/me", nil)
	if r := b["roles"].([]any)[0].(map[string]any); r["unit"].(map[string]any)["name"] != "Informatique" || r["roleName"] == roles[0].(map[string]any)["roleName"] {
		t.Fatalf("french: %v", r)
	}

	// A student: the student role (from the record), a student record, no staff record.
	st, b = as(t, a, "uba", "student01").Do("GET", "/v1/me", nil)
	s, _ := b["student"].(map[string]any)
	if st != 200 || b["staff"] != nil || s == nil || s["matricule"] != "24SC0001" || s["level"] != 200.0 {
		t.Fatalf("student: %d %v", st, b)
	}
	if rs := b["roles"].([]any); len(rs) != 1 || rs[0].(map[string]any)["scope"] != "self" || rs[0].(map[string]any)["roleName"] != "Student" {
		t.Fatalf("student role: %v", rs)
	}

	// An institution-wide role has no unit.
	_, b = as(t, a, "uba", "registrar").Do("GET", "/v1/me", nil)
	if r := b["roles"].([]any)[0].(map[string]any); r["scope"] != "institution" || r["unit"] != nil {
		t.Fatalf("registrar: %v", r)
	}

	// A school still being set up has only the core modules on. (A throwaway school: the seeded
	// newu may have been through the set-up wizard locally.)
	fresh := throwawaySchool(t)
	st, b = as(t, a, fresh, "sysadmin").Do("GET", "/v1/me", nil)
	if st != 200 || len(b["modules"].([]any)) != 5 || b["institution"].(map[string]any)["status"] != "onboarding" {
		t.Fatalf("onboarding school: %d %v", st, b)
	}
}

// PATCH /v1/me: anyone sets their own language, and null goes back to the institution's.
func TestMeSetLocale(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t) // its own users, so the seeded ones keep their language
	bursar := as(t, a, slug, "bursar")

	if st, b := bursar.Do("GET", "/v1/me", nil); st != 200 || b["locale"] != "en" {
		t.Fatalf("before: %d %v", st, b)
	}
	if st, b := bursar.Do("PATCH", "/v1/me", map[string]any{"locale": "de"}); st != 422 {
		t.Fatalf("de: %d %v", st, b)
	}
	if st, b := bursar.Do("PATCH", "/v1/me", map[string]any{}); st != 422 {
		t.Fatalf("missing: %d %v", st, b)
	}
	st, b := bursar.Do("PATCH", "/v1/me", map[string]any{"locale": "fr"})
	if st != 200 || b["locale"] != "fr" {
		t.Fatalf("fr: %d %v", st, b)
	}
	// The API now answers this user in French without an Accept-Language header.
	if st, b := bursar.Do("PATCH", "/v1/me", map[string]any{"locale": "de"}); st != 422 || b["title"] == "The request is invalid" {
		t.Fatalf("errors in French: %d %v", st, b)
	}
	if _, b := bursar.Do("PATCH", "/v1/me", map[string]any{"locale": "fr"}); b["locale"] != "fr" { // no change
		t.Fatalf("again: %v", b)
	}
	if st, b := bursar.Do("PATCH", "/v1/me", map[string]any{"locale": nil}); st != 200 || b["locale"] != "en" {
		t.Fatalf("null: %d %v", st, b)
	}

	// Two real changes, two audit rows.
	var n int
	err := a.DB().ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		return connQueryRow(ctx, `select count(*) from audit_log where action = 'user.locale'`).Scan(&n)
	})
	if err != nil || n != 2 {
		t.Fatalf("audit: %d %v", n, err)
	}
}
