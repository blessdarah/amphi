//go:build integration

package foundation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Editing the institution profile (M01 A). Writes go to a throwaway school; the seeded uba is
// only read, plus a refused edit (its matricule format is locked by its students).
func TestInstitutionProfileEdit(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	registrar, sysadmin, bursar := as(t, a, slug, "registrar"), as(t, a, slug, "sysadmin"), as(t, a, slug, "bursar")

	// Never edited: version 0, defaults.
	st, b := bursar.Do("GET", "/v1/institution", nil)
	if st != 200 || b["version"] != 0.0 || b["matriculeFormat"] != "" || b["matriculeFormatLocked"] != false ||
		b["currency"] != "XAF" || b["timeZone"] != "Africa/Douala" {
		t.Fatalf("get: %d %v", st, b)
	}

	// Who may edit what. (The system administrator may edit registrar fields too while the school
	// is onboarding: TestSysadminSetsProfileWhileOnboarding.)
	for _, c := range []struct {
		who  caller
		body map[string]any
	}{
		{bursar, map[string]any{"version": 0, "acronym": "TS"}},
		{registrar, map[string]any{"version": 0, "timeZone": "Africa/Lagos"}},                  // a technical setting
		{registrar, map[string]any{"version": 0, "timeZone": "Africa/Lagos", "acronym": "TS"}}, // both: needs both
	} {
		if st, b := c.who.Do("PATCH", "/v1/institution", c.body); st != 403 || b["code"] != "access.denied" {
			t.Fatalf("%v: %d %v", c.body, st, b)
		}
	}

	// The registrar edits the profile; values are normalised.
	st, b = registrar.Do("PATCH", "/v1/institution", map[string]any{"version": 0,
		"nameEn": " Throwaway University ", "acronym": "tu", "email": "registrar@tu.cm", "website": "https://tu.cm",
		"brandColour": "#AA0000", "matriculeFormat": "tu{yy}-{fac}-{seq:4}"})
	if st != 200 || b["version"] != 1.0 || b["nameEn"] != "Throwaway University" || b["acronym"] != "TU" ||
		b["brandColour"] != "#aa0000" || b["matriculeFormat"] != "TU{YY}-{FAC}-{SEQ:4}" ||
		b["contact"].(map[string]any)["email"] != "registrar@tu.cm" || b["updatedAt"] == nil {
		t.Fatalf("registrar edit: %d %v", st, b)
	}
	if b["status"] != "onboarding" || len(b["checks"].([]any)) != 3 {
		t.Fatalf("checklist kept while onboarding: %v", b)
	}

	// A stale version is refused.
	if st, b := registrar.Do("PATCH", "/v1/institution", map[string]any{"version": 0, "acronym": "XX"}); st != 409 ||
		b["code"] != "conflict.stale_version" {
		t.Fatalf("stale: %d %v", st, b)
	}

	// The system administrator sets the technical settings; the next request already sees them
	// (this instance forgot its cached tenant).
	st, b = sysadmin.Do("PATCH", "/v1/institution", map[string]any{"version": 1, "timeZone": "Africa/Lagos", "defaultLocale": "fr"})
	if st != 200 || b["version"] != 2.0 || b["timeZone"] != "Africa/Lagos" || b["defaultLocale"] != "fr" {
		t.Fatalf("settings: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/institution", nil); st != 200 || b["timeZone"] != "Africa/Lagos" ||
		b["nameEn"] != "Throwaway University" || b["version"] != 2.0 {
		t.Fatalf("after settings: %d %v", st, b)
	}
	if tz := tenantBySlug(t, a, slug).TimeZone.String(); tz != "Africa/Lagos" {
		t.Fatalf("tenant cache: %s", tz)
	}

	// Validation.
	for body, want := range map[string]map[string]any{
		`{"version":2,"matriculeFormat":"{YY}{SEQ:4}"}`: {"code": "institution.matricule_format_invalid", "rule": "faculty_missing"},
		`{"version":2,"email":"not an email"}`:          {"code": "request.invalid", "field": "email"},
		`{"version":2,"timeZone":"Mars/Olympus"}`:       {"code": "request.invalid", "field": "timeZone"},
		`{"version":2}`: {"code": "request.invalid", "field": "body"},
	} {
		var m map[string]any
		_ = json.Unmarshal([]byte(body), &m)
		who := registrar
		if _, ok := m["timeZone"]; ok {
			who = sysadmin
		}
		st, b := who.Do("PATCH", "/v1/institution", m)
		p, _ := b["params"].(map[string]any)
		if st != 422 || b["code"] != want["code"] || (want["rule"] != nil && p["rule"] != want["rule"]) ||
			(want["field"] != nil && p["field"] != want["field"]) {
			t.Errorf("%s: %d %v", body, st, b)
		}
	}

	// Nothing changes: no new version, nothing written.
	if st, b := registrar.Do("PATCH", "/v1/institution", map[string]any{"version": 2, "acronym": "TU"}); st != 200 || b["version"] != 2.0 {
		t.Fatalf("no-op: %d %v", st, b)
	}

	// Two saved edits: two audit rows and two events, in order.
	var audits, events int
	var changed []string
	err := a.DB().ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select count(*) from audit_log where action = 'institution.update'`).Scan(&audits); err != nil {
			return err
		}
		if err := connQueryRow(ctx, `select count(*) from outbox_events where type = 'foundation.InstitutionProfileUpdated.v1'`).
			Scan(&events); err != nil {
			return err
		}
		return connQueryRow(ctx, `select array(select jsonb_array_elements_text(payload->'changed')) from outbox_events
			where type = 'foundation.InstitutionProfileUpdated.v1' and aggregate_seq = 2`).Scan(&changed)
	})
	if err != nil || audits != 2 || events != 2 || !reflect.DeepEqual(changed, []string{"defaultLocale", "timeZone"}) {
		t.Fatalf("audit %d events %d changed %v: %v", audits, events, changed, err)
	}

	// Preview: anyone signed in, nothing saved.
	q := url.Values{"format": {"{yy}{fac}{seq:4}"}, "faculty": {"LAW"}}
	yy := time.Now().Year() % 100
	st, b = bursar.Do("GET", "/v1/institution/matricule-format/preview?"+q.Encode(), nil)
	if st != 200 || b["format"] != "{YY}{FAC}{SEQ:4}" || !reflect.DeepEqual(b["samples"],
		[]any{fmt.Sprintf("%02dLAW0001", yy), fmt.Sprintf("%02dLAW0002", yy), fmt.Sprintf("%02dLAW0412", yy)}) {
		t.Fatalf("preview: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/institution/matricule-format/preview?format=%7BFAC%7D", nil); st != 422 ||
		b["code"] != "institution.matricule_format_invalid" {
		t.Fatalf("bad preview: %d %v", st, b)
	}
}

// uba's students hold matricules in its seeded format, so the format can't change any more.
func TestInstitutionMatriculeFormatLocked(t *testing.T) {
	a := integrationApp(t)
	registrar := as(t, a, "uba", "registrar")
	st, b := registrar.Do("GET", "/v1/institution", nil)
	if st != 200 || b["matriculeFormat"] != "{YY}{FAC}{SEQ:4}" || b["matriculeFormatLocked"] != true {
		t.Fatalf("get: %d %v", st, b)
	}
	v := b["version"]
	if st, b := registrar.Do("PATCH", "/v1/institution", map[string]any{"version": v, "matriculeFormat": "{YYYY}{FAC}{SEQ:5}"}); st != 409 ||
		b["code"] != "institution.matricule_format_locked" {
		t.Fatalf("locked: %d %v", st, b)
	}
	// The same format, spelled differently, is not a change.
	if st, b := registrar.Do("PATCH", "/v1/institution", map[string]any{"version": v, "matriculeFormat": "{yy}{fac}{seq:4}"}); st != 200 ||
		b["version"] != v {
		t.Fatalf("same format: %d %v", st, b)
	}
}

// The set-up wizard: while onboarding, the system administrator sets the profile too; once the
// school is live, profile fields are the registrar's again.
func TestSysadminSetsProfileWhileOnboarding(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	sysadmin := as(t, a, slug, "sysadmin")
	st, b := sysadmin.Do("PATCH", "/v1/institution", map[string]any{"version": 0, "nameEn": "Highlands University",
		"acronym": "HU", "motto": "Knowledge for service", "country": "cm", "region": "North-West", "defaultLocale": "fr"})
	if st != 200 || b["acronym"] != "HU" || b["country"] != "CM" || b["motto"] != "Knowledge for service" || b["defaultLocale"] != "fr" {
		t.Fatalf("onboarding: %d %v", st, b)
	}
	pool, err := pgxpool.New(context.Background(), os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), `update tenants set status = 'active' where slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	if st, b := sysadmin.Do("PATCH", "/v1/institution", map[string]any{"version": 1, "motto": "x"}); st != 403 || b["code"] != "access.denied" {
		t.Fatalf("live: %d %v", st, b)
	}
}
