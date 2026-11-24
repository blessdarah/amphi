//go:build integration

package foundation

import (
	"context"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

// Going live is one way, so this test never touches the seeded schools: it creates its own
// onboarding school (a registrar and a bursar, no structure) through the owner role, and
// removes it again at the end.
func TestInstitutionGoLive(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	registrar, bursar := as(t, a, slug, "registrar"), as(t, a, slug, "bursar")
	code := fmt.Sprintf("G%c%c%c", 'A'+rand.IntN(26), 'A'+rand.IntN(26), 'A'+rand.IntN(26))

	// Anyone signed in reads the profile and checklist.
	st, b := bursar.Do("GET", "/v1/institution", nil)
	if st != 200 || b["slug"] != slug || b["status"] != "onboarding" || b["ready"] != false || b["nameFr"] != "École jetable" {
		t.Fatalf("get: %d %v", st, b)
	}
	if got := checks(b); !reflect.DeepEqual(got, map[string]bool{"active_faculty": false, "active_department": false, "academic_year_published": false, "academic_rules": false}) {
		t.Fatalf("checks: %v", got)
	}

	// Only the registrar takes the school live.
	if st, b := bursar.Do("POST", "/v1/institution/go-live", map[string]any{}); st != 403 || b["code"] != "access.denied" {
		t.Fatalf("bursar go-live: %d %v", st, b)
	}

	// Not ready: no structure yet.
	st, b = registrar.Do("POST", "/v1/institution/go-live", nil)
	if st != 409 || b["code"] != "institution.not_ready" ||
		!reflect.DeepEqual(b["params"].(map[string]any)["failed"], []any{"active_faculty", "active_department", "academic_year_published", "academic_rules"}) {
		t.Fatalf("not ready: %d %v", st, b)
	}

	// Load the structure as it exists: while onboarding, faculties are active straight away.
	st, f := registrar.Do("POST", "/v1/faculties", map[string]any{"code": code, "nameEn": "Faculty of Arts", "nameFr": "Faculté des Arts"})
	if st != 201 || f["status"] != "active" {
		t.Fatalf("faculty: %d %v", st, f)
	}
	st, b = registrar.Do("POST", "/v1/institution/go-live", nil)
	if st != 409 || !reflect.DeepEqual(b["params"].(map[string]any)["failed"], []any{"active_department", "academic_year_published", "academic_rules"}) {
		t.Fatalf("faculty but no department: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/departments", map[string]any{"facultyId": f["id"], "code": code + "D",
		"nameEn": "History", "nameFr": "Histoire"}); st != 201 {
		t.Fatalf("department: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/institution", nil); st != 200 || b["ready"] != false {
		t.Fatalf("structure but no calendar: %d %v", st, b)
	}
	// The Director of Academic Affairs publishes the year's calendar.
	daa := as(t, a, slug, "daa")
	st, y := daa.Do("POST", "/v1/academic-years", map[string]any{"code": "2026/27", "startsOn": "2026-09-01", "endsOn": "2027-07-31"})
	if st != 201 {
		t.Fatalf("year: %d %v", st, y)
	}
	st, y = daa.Do("POST", "/v1/academic-years/"+y["id"].(string)+"/semesters", map[string]any{"version": y["version"],
		"number": 1, "nameEn": "First semester", "nameFr": "Premier semestre", "startsOn": "2026-09-01", "endsOn": "2027-01-31"})
	if st != 200 {
		t.Fatalf("semester: %d %v", st, y)
	}
	if st, b := daa.Do("POST", "/v1/academic-years/"+y["id"].(string)+"/publish", map[string]any{"version": y["version"]}); st != 200 {
		t.Fatalf("publish: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/institution", nil); st != 200 || b["ready"] != false || !reflect.DeepEqual(checks(b),
		map[string]bool{"active_faculty": true, "active_department": true, "academic_year_published": true, "academic_rules": false}) {
		t.Fatalf("calendar but no academic rules: %d %v", st, b)
	}
	// The registrar sets the academic rules from the LMD defaults: approved at once while onboarding (A-08).
	st, r := registrar.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": 2099, "start": "defaults"})
	if st != 201 {
		t.Fatalf("rules: %d %v", st, r)
	}
	_, ck := registrar.Do("GET", "/v1/academic-rules/"+r["id"].(string)+"/checks", nil) // the first rules may apply this year
	if st, b := registrar.Do("POST", "/v1/academic-rules/"+r["id"].(string)+"/submit", map[string]any{"version": 1,
		"fromYear": ck["earliestYear"]}); st != 200 || b["status"] != "approved" {
		t.Fatalf("rules submit: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/institution", nil); st != 200 || b["ready"] != true {
		t.Fatalf("ready now: %d %v", st, b)
	}

	// Ready: it goes live.
	st, b = registrar.Do("POST", "/v1/institution/go-live", map[string]any{"reason": "set-up signed off"})
	if st != 200 || b["status"] != "active" || b["ready"] != true {
		t.Fatalf("go-live: %d %v", st, b)
	}
	// This instance forgot its cached tenant, so the next request already sees it live.
	if st, b := bursar.Do("GET", "/v1/institution", nil); st != 200 || b["status"] != "active" || len(b["checks"].([]any)) != 0 {
		t.Fatalf("after go-live: %d %v", st, b)
	}

	// One way only.
	if st, b := registrar.Do("POST", "/v1/institution/go-live", nil); st != 409 || b["code"] != "institution.not_onboarding" {
		t.Fatalf("second go-live: %d %v", st, b)
	}

	// Live: a new faculty is a proposal for the VC.
	if st, f := registrar.Do("POST", "/v1/faculties", map[string]any{"code": code + "P", "nameEn": "Faculty of Law", "nameFr": "Faculté de Droit"}); st != 201 || f["status"] != "proposed" {
		t.Fatalf("faculty after go-live: %d %v", st, f)
	}

	// Audited and published in the same transaction.
	tenantID := tenantBySlug(t, a, slug).ID
	var action, reason, entityType string
	var events int
	err := a.DB().ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select action, reason, entity_type from audit_log where entity_id = $1`, tenantID).
			Scan(&action, &reason, &entityType); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from outbox_events where type = 'foundation.InstitutionWentLive.v1' and aggregate_id = $1`,
			tenantID).Scan(&events)
	})
	if err != nil || action != "institution.go_live" || entityType != "tenant" || reason != "set-up signed off" || events != 1 {
		t.Fatalf("audit %q %q %q, events %d, %v", action, entityType, reason, events, err)
	}
}

func checks(b map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, c := range b["checks"].([]any) {
		m := c.(map[string]any)
		out[m["name"].(string)] = m["ok"].(bool)
	}
	return out
}
