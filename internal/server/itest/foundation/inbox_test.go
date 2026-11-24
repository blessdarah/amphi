//go:build integration

package foundation

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The staff Inbox (A-22) at a live throwaway school: a proposed faculty and a pending rules
// change wait on the Vice-Chancellor only, never on the registrar who asked; deciding one takes
// it out; the badge counts them.
func TestInboxWaitingOnMe(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor"})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error { // live before the first request (tenant cache)
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc, bursar := as(t, a, slug, "registrar"), as(t, a, slug, "vc"), as(t, a, slug, "bursar")

	if st, b := vc.Do("GET", "/v1/inbox", nil); st != 200 || b["total"] != 0.0 || len(b["items"].([]any)) != 0 {
		t.Fatalf("empty: %d %v", st, b)
	}
	_, fac := registrar.Do("POST", "/v1/faculties", map[string]any{"code": "LAW", "nameEn": "Faculty of Law", "nameFr": "Faculté de Droit"})
	_, r := registrar.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": 2099, "start": "defaults"})
	_, ck := registrar.Do("GET", "/v1/academic-rules/"+r["id"].(string)+"/checks", nil)
	if st, b := registrar.Do("POST", "/v1/academic-rules/"+r["id"].(string)+"/submit", map[string]any{"version": 1, "reason": "Senate 2026/14",
		"fromYear": ck["earliestYear"]}); st != 200 {
		t.Fatalf("submit rules: %d %v", st, b)
	}

	// The VC: both, with who asked, the target and where to decide.
	st, b := vc.Do("GET", "/v1/inbox", nil)
	if st != 200 || b["total"] != 2.0 || b["byGroup"].(map[string]any)["academics"] != 2.0 {
		t.Fatalf("vc inbox: %d %v", st, b)
	}
	got := map[string]map[string]any{}
	for _, it := range b["items"].([]any) {
		m := it.(map[string]any)
		got[m["kind"].(string)] = m
	}
	f, rl := got["faculty_proposal"], got["academic_rules"]
	if f == nil || f["id"] != fac["id"] || f["subject"] != "Faculty of Law" || f["reference"] != "LAW" || f["fromName"] != "registrar Test" ||
		f["when"] != "this_week" || f["bulk"] != true || f["href"] != "/admin/structure?show=proposed" {
		t.Fatalf("faculty item: %v", f)
	}
	if rl == nil || rl["id"] != r["id"] || rl["href"] != "/admin/rules/"+r["id"].(string) || rl["fromId"] != seedID(slug, "user:registrar").String() {
		t.Fatalf("rules item: %v", rl)
	}
	if st, b := vc.Do("GET", "/v1/inbox?group=money", nil); st != 200 || len(b["items"].([]any)) != 0 || b["total"] != 2.0 {
		t.Fatalf("filter: %d %v", st, b)
	}
	if st, b := vc.Do("GET", "/v1/inbox?q=law", nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("search: %d %v", st, b)
	}
	// Not the registrar's, who asked, nor the bursar's.
	for name, c := range map[string]caller{"registrar": registrar, "bursar": bursar} {
		if st, b := c.Do("GET", "/v1/inbox", nil); st != 200 || b["total"] != 0.0 {
			t.Fatalf("%s: %d %v", name, st, b)
		}
	}

	// Deciding takes it out; the badge follows.
	if st, b := vc.Do("POST", "/v1/faculties/"+fac["id"].(string)+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve: %d %v", st, b)
	}
	if st, b := vc.Do("GET", "/v1/inbox/count", nil); st != 200 || b["total"] != 1.0 || b["overdue"] != 0.0 {
		t.Fatalf("count: %d %v", st, b)
	}
}

// Every seeded role at uba gets an Inbox in which every step answered (none unavailable).
func TestInboxEveryStepAnswers(t *testing.T) {
	a := integrationApp(t)
	for _, user := range []string{"registrar", "vc", "bursar", "cashier", "officer", "hod_csc", "dean_sc", "vdp_sc", "dvc_teaching", "sysadmin", "daa", "superadmin", "student01"} {
		st, b := as(t, a, "uba", user).Do("GET", "/v1/inbox", nil)
		if st != 200 || b["unavailable"] != nil {
			t.Errorf("%s: %d unavailable %v", user, st, b["unavailable"])
			continue
		}
		t.Logf("%s: %v waiting %v", user, b["total"], b["byKind"])
	}
}
