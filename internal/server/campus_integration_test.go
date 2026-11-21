//go:build integration

package server

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// licenceModules stands in for provisioning: the school bought these modules (none switched on).
func licenceModules(t *testing.T, slug string, codes ...string) {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), `update tenants set licensed_modules = $2 where slug = $1`, slug, codes); err != nil {
		t.Fatal(err)
	}
}

// A-01 step 2: campuses, and the units on them, in a throwaway school.
func TestCampuses(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	sa, registrar, bursar := as(t, a, slug, "sysadmin"), as(t, a, slug, "registrar"), as(t, a, slug, "bursar")

	// Only the system administrator manages campuses; anyone signed in reads them.
	newCampus := map[string]any{"code": "bambili", "nameEn": "Bambili campus", "nameFr": "Campus de Bambili", "town": "Bambili"}
	if st, b := registrar.do("POST", "/v1/campuses", newCampus); st != 403 {
		t.Fatalf("registrar create: %d %v", st, b)
	}
	st, c := sa.do("POST", "/v1/campuses", newCampus)
	if st != 201 || c["code"] != "BAMBILI" || c["timeZone"] != "Africa/Douala" || c["status"] != "active" || c["units"] != 0.0 {
		t.Fatalf("create: %d %v", st, c)
	}
	if st, b := sa.do("POST", "/v1/campuses", newCampus); st != 409 || b["code"] != "campus.code_taken" {
		t.Fatalf("duplicate: %d %v", st, b)
	}
	if st, b := sa.do("POST", "/v1/campuses", map[string]any{"code": "BUEA", "nameEn": "Buea", "nameFr": "Buea", "town": "Buea",
		"timeZone": "Mars/Olympus"}); st != 422 || b["code"] != "campus.invalid_time_zone" {
		t.Fatalf("bad time zone: %d %v", st, b)
	}
	st, c2 := sa.do("POST", "/v1/campuses", map[string]any{"code": "BUEA", "nameEn": "Buea", "nameFr": "Buea", "town": "Buea",
		"timeZone": "Africa/Lagos"})
	if st != 201 || c2["timeZone"] != "Africa/Lagos" {
		t.Fatalf("second campus: %d %v", st, c2)
	}
	id, id2 := c["id"].(string), c2["id"].(string)
	if st, b := bursar.do("GET", "/v1/campuses", nil); st != 200 || len(b["items"].([]any)) != 2 {
		t.Fatalf("list: %d %v", st, b)
	}

	// Edits: a no-op keeps the version; a stale version is refused.
	if st, b := sa.do("PATCH", "/v1/campuses/"+id, map[string]any{"version": 1, "town": "Bambili"}); st != 200 || b["version"] != 1.0 {
		t.Fatalf("no-op: %d %v", st, b)
	}
	if st, b := sa.do("PATCH", "/v1/campuses/"+id, map[string]any{"version": 1, "nameEn": "Main campus, Bambili"}); st != 200 || b["version"] != 2.0 {
		t.Fatalf("edit: %d %v", st, b)
	}
	if st, b := sa.do("PATCH", "/v1/campuses/"+id, map[string]any{"version": 1, "town": "x"}); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale: %d %v", st, b)
	}

	// The registrar puts a faculty on campuses.
	st, f := registrar.do("POST", "/v1/faculties", map[string]any{"code": "C" + letters(5), "nameEn": "Faculty of Arts", "nameFr": "Faculté des Arts"})
	if st != 201 {
		t.Fatalf("faculty: %d %v", st, f)
	}
	upath := "/v1/org-units/" + f["id"].(string) + "/campuses"
	// While the school is onboarding the system administrator may set them too (as for the
	// structure itself); someone without either right may not.
	if st, b := bursar.do("PUT", upath, map[string]any{"campusIds": []string{id}}); st != 403 {
		t.Fatalf("bursar sets unit campuses: %d %v", st, b)
	}
	if st, b := registrar.do("PUT", upath, map[string]any{"campusIds": []string{id, id2, id}}); st != 200 || len(b["campuses"].([]any)) != 2 {
		t.Fatalf("set: %d %v", st, b)
	}
	if st, b := registrar.do("PUT", "/v1/org-units/00000000-0000-0000-0000-000000000001/campuses", map[string]any{"campusIds": []string{}}); st != 404 || b["code"] != "campus.unknown_unit" {
		t.Fatalf("unknown unit: %d %v", st, b)
	}
	if st, b := bursar.do("GET", upath, nil); st != 200 || len(b["campuses"].([]any)) != 2 {
		t.Fatalf("read: %d %v", st, b)
	}

	// A campus with units can't be archived; once they move off, it can, and takes no new ones.
	_, cur := sa.do("GET", "/v1/campuses/"+id2, nil)
	if cur["units"] != 1.0 {
		t.Fatalf("units: %v", cur)
	}
	if st, b := sa.do("POST", "/v1/campuses/"+id2+"/archive", map[string]any{"version": cur["version"]}); st != 409 || b["code"] != "campus.in_use" {
		t.Fatalf("archive in use: %d %v", st, b)
	}
	if st, b := registrar.do("PUT", upath, map[string]any{"campusIds": []string{id}}); st != 200 || len(b["campuses"].([]any)) != 1 {
		t.Fatalf("move off: %d %v", st, b)
	}
	st, arch := sa.do("POST", "/v1/campuses/"+id2+"/archive", map[string]any{"version": cur["version"], "reason": "Annex closed"})
	if st != 200 || arch["status"] != "archived" {
		t.Fatalf("archive: %d %v", st, arch)
	}
	if st, b := registrar.do("PUT", upath, map[string]any{"campusIds": []string{id, id2}}); st != 409 || b["code"] != "campus.not_active" {
		t.Fatalf("onto archived: %d %v", st, b)
	}
	if st, b := sa.do("PATCH", "/v1/campuses/"+id2, map[string]any{"version": arch["version"], "town": "Limbe"}); st != 409 || b["code"] != "campus.wrong_status" {
		t.Fatalf("edit archived: %d %v", st, b)
	}
	if st, b := sa.do("POST", "/v1/campuses/"+id2+"/reactivate", map[string]any{"version": arch["version"]}); st != 200 || b["status"] != "active" {
		t.Fatalf("reactivate: %d %v", st, b)
	}
}

// A-01 step 4: a school's modules, and the gate on a switched-off module's endpoints.
func TestModules(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	sa, registrar := as(t, a, slug, "sysadmin"), as(t, a, slug, "registrar")
	licenceModules(t, slug, "M06", "M17", "M18")

	state := func() map[string]map[string]any {
		st, b := registrar.do("GET", "/v1/institution/modules", nil)
		if st != 200 || len(b["items"].([]any)) != 30 {
			t.Fatalf("list: %d %v", st, b)
		}
		out := map[string]map[string]any{}
		for _, it := range b["items"].([]any) {
			m := it.(map[string]any)
			out[m["code"].(string)] = m
		}
		return out
	}
	m := state()
	if m["M01"]["enabled"] != true || m["M01"]["core"] != true || m["M17"]["licensed"] != true || m["M17"]["enabled"] != false ||
		m["M05"]["licensed"] != false {
		t.Fatalf("initial: %v %v %v", m["M01"], m["M17"], m["M05"])
	}

	// Nothing is on yet: the fees endpoint is refused before it runs.
	if st, b := registrar.do("GET", "/v1/me/fees", nil); st != 403 || b["code"] != "module.disabled" {
		t.Fatalf("gate: %d %v", st, b)
	}

	sw := func(c caller, code string, on bool) (int, map[string]any) {
		return c.do("PUT", "/v1/institution/modules/"+code, map[string]any{"enabled": on, "reason": "set-up"})
	}
	if st, b := sw(registrar, "M06", true); st != 403 {
		t.Fatalf("registrar switch: %d %v", st, b)
	}
	if st, b := sw(sa, "M05", true); st != 409 || b["code"] != "module.not_licensed" {
		t.Fatalf("not licensed: %d %v", st, b)
	}
	if st, b := sw(sa, "M17", true); st != 409 || b["code"] != "module.needs" {
		t.Fatalf("needs M06: %d %v", st, b)
	}
	if st, b := sw(sa, "M04", false); st != 409 || b["code"] != "module.core" {
		t.Fatalf("core: %d %v", st, b)
	}
	if st, b := sw(sa, "M99", true); st != 404 || b["code"] != "module.not_found" {
		t.Fatalf("unknown: %d %v", st, b)
	}
	for _, code := range []string{"M06", "M17", "M18"} {
		if st, b := sw(sa, code, true); st != 200 || b["enabled"] != true {
			t.Fatalf("on %s: %d %v", code, st, b)
		}
	}
	if st, b := sw(sa, "M17", true); st != 200 || b["enabled"] != true { // already on: no change
		t.Fatalf("again: %d %v", st, b)
	}
	if st, b := sw(sa, "M17", false); st != 409 || b["code"] != "module.needed_by" {
		t.Fatalf("needed by M18: %d %v", st, b)
	}

	// Switched on, the request reaches the handler (this registrar has no student record).
	if st, b := registrar.do("GET", "/v1/me/fees", nil); st == 403 && b["code"] == "module.disabled" {
		t.Fatalf("still gated: %d %v", st, b)
	}
	if st, b := sw(sa, "M18", false); st != 200 || b["enabled"] != false {
		t.Fatalf("off M18: %d %v", st, b)
	}
	if st, b := sw(sa, "M17", false); st != 200 {
		t.Fatalf("off M17: %d %v", st, b)
	}
	if st, b := registrar.do("GET", "/v1/me/fees", nil); st != 403 || b["code"] != "module.disabled" {
		t.Fatalf("gated again: %d %v", st, b)
	}

	// Each switch is audited and announced: 3 on, 2 off.
	var audits, events int
	err := a.db.ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select count(*) from audit_log where entity_type = 'module'`).Scan(&audits); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from outbox_events where type = 'foundation.ModuleSwitched.v1'`).Scan(&events)
	})
	if err != nil || audits != 5 || events != 5 {
		t.Fatal(fmt.Sprint("audits ", audits, " events ", events, " ", err))
	}
}
