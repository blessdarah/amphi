//go:build integration

package assessment

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// M15 and A-20: a jury can't sit until the cohort's sheet is approved (BR-ASSESS-012); the Dean
// convenes it; members set an outcome apart from the proposal only with a reason
// (BR-ASSESS-013); only the president signs; nobody who approved a sheet publishes
// (BR-ACCESS-002); each student hears their results are out.
func TestDeliberationChain(t *testing.T) {
	m, a := newMarksSchool(t, false)
	s1, s2, s3 := m.students[0], m.students[1], m.students[2]
	user := func(l string) uuid.UUID { return servertest.SeedID(m.slug, "user:"+l) }
	juryStaff(t, a, m)
	cohorts := func(c servertest.Caller) map[string]any {
		t.Helper()
		st, b := c.Do("GET", "/v1/cohorts?semesterId="+m.semester, nil)
		if st != 200 || len(b["items"].([]any)) != 1 {
			t.Fatalf("cohorts: %d %v", st, b)
		}
		return b["items"].([]any)[0].(map[string]any)
	}

	// Marks in: s1 72 (C… B+), s2 48 (D+, two below the pass mark), s3 80.
	_, sheet := m.lect.Do("GET", "/v1/offerings/"+m.offering+"/marks", nil)
	id := sheet["id"].(string)
	_, b := m.lect.Do("PUT", "/v1/marks-sheets/"+id+"/items", map[string]any{"version": 1, "items": []any{map[string]any{"code": "CA", "name": "CA", "max": "30"}}})
	var entries []any
	for s, marks := range map[string][2]string{s1: {"25", "47"}, s2: {"15", "33"}, s3: {"20", "60"}} {
		entries = append(entries, map[string]any{"studentId": s, "item": "CA", "score": marks[0]}, map[string]any{"studentId": s, "item": "", "score": marks[1]})
	}
	if st, b2 := m.lect.Do("POST", "/v1/marks-sheets/"+id+"/marks", map[string]any{"entries": entries}); st != 200 || len(problems(b2)) != 0 {
		t.Fatalf("marks: %d %v", st, b2)
	}

	// Not ready while the sheet is a draft: the board says so and the Dean can't convene.
	if c := cohorts(m.dean); c["status"] != "not_ready" || c["canConvene"] != false || c["students"] != 3.0 {
		t.Fatalf("board before: %v", c)
	}
	ends := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	convene := map[string]any{"semesterId": m.semester, "programmeId": cohorts(m.dean)["programmeId"], "level": 300,
		"president": user("lect").String(), "members": []string{user("hod").String()}, "endsOn": ends}
	if st, b2 := m.dean.Do("POST", "/v1/deliberations", convene); st != 409 || b2["code"] != "results.sheets_not_approved" {
		t.Fatalf("convene too early: %d %v", st, b2)
	}

	_, b = m.lect.Do("POST", "/v1/marks-sheets/"+id+"/submit", map[string]any{"version": ver(b)})
	_, b = m.hod.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)})
	if st, b2 := m.dean.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)}); st != 200 || b2["status"] != "approved" {
		t.Fatalf("approve: %d %v", st, b2)
	}

	// Ready: the Dean convenes; the Registrar can't; nobody convenes twice.
	if c := cohorts(m.dean); c["status"] != "ready" || c["canConvene"] != true {
		t.Fatalf("board ready: %v", c)
	}
	if c := cohorts(m.regr); c["canConvene"] != false {
		t.Fatalf("registrar convenes: %v", c)
	}
	if st, b2 := m.regr.Do("POST", "/v1/deliberations", convene); st != 403 {
		t.Fatalf("registrar convening: %d %v", st, b2)
	}
	st, d := m.dean.Do("POST", "/v1/deliberations", convene)
	if st != 201 || d["status"] != "open" || len(d["members"].([]any)) != 2 || len(d["students"].([]any)) != 3 {
		t.Fatalf("convene: %d %v", st, d)
	}
	did := d["id"].(string)
	if st, b2 := m.dean.Do("POST", "/v1/deliberations", convene); st != 409 || b2["code"] != "results.already_convened" {
		t.Fatalf("twice: %d %v", st, b2)
	}

	// The sheet as the jury sees it: s2 resits (D+ not compensated with one course), borderline.
	if st, b2 := m.other.Do("GET", "/v1/deliberations/"+did, nil); st != 403 {
		t.Fatalf("outsider: %d %v", st, b2)
	}
	_, d = m.lect.Do("GET", "/v1/deliberations/"+did, nil)
	r2 := student(d, s2)
	if r2["proposal"] != "resit" || r2["outcome"] != "resit" || r2["earned"] != 0.0 || r2["borderline"].([]any)[0] != "near_pass" {
		t.Fatalf("s2: %v", r2)
	}
	if r1 := student(d, s1); r1["proposal"] != "pass" || r1["earned"] != 6.0 || r1["gpa"] != 3.5 {
		t.Fatalf("s1: %v", r1)
	}
	if r := d["rights"].(map[string]any); r["decide"] != true || r["sign"] != true || r["publish"] != false {
		t.Fatalf("president rights: %v", r)
	}

	// Decisions: members only, a reason apart from the proposal; the marks don't move.
	decide := func(c servertest.Caller, outcome, reason string) (int, map[string]any) {
		return c.Do("POST", "/v1/deliberations/"+did+"/decisions", map[string]any{"studentId": s2, "outcome": outcome, "reason": reason})
	}
	if st, b2 := decide(m.dean, "pass", "condoned"); st != 403 || b2["code"] != "results.not_jury" {
		t.Fatalf("dean deciding: %d %v", st, b2)
	}
	if st, b2 := decide(m.hod, "pass", ""); st != 422 {
		t.Fatalf("no reason: %d %v", st, b2)
	}
	st, d = decide(m.hod, "pass", "Condoned: illness during the exam period")
	if r2 = student(d, s2); st != 200 || r2["outcome"] != "pass" || r2["proposal"] != "resit" || r2["decidedBy"] != user("hod").String() ||
		r2["courses"].([]any)[0].(map[string]any)["total"] != "48" {
		t.Fatalf("decide: %d %v", st, r2)
	}

	// Only the president signs; the Registrar's Inbox then has it.
	if st, b2 := m.hod.Do("POST", "/v1/deliberations/"+did+"/sign", map[string]any{"version": ver(d)}); st != 403 || b2["code"] != "results.not_president" {
		t.Fatalf("member signing: %d %v", st, b2)
	}
	if !inInboxAs(t, m.lect, "deliberation", did) || inInboxAs(t, m.regr, "deliberation", did) {
		t.Fatal("inbox: president to sign")
	}
	st, d = m.lect.Do("POST", "/v1/deliberations/"+did+"/sign", map[string]any{"version": ver(d), "minutes": "Jury sat on " + ends})
	if st != 200 || d["status"] != "signed" || d["minutes"] == "" {
		t.Fatalf("sign: %d %v", st, d)
	}
	if st, b2 := decide(m.hod, "resit", ""); st != 409 {
		t.Fatalf("decide after signing: %d %v", st, b2)
	}
	if !inInboxAs(t, m.regr, "deliberation", did) || inInboxAs(t, m.lect, "deliberation", did) {
		t.Fatal("inbox: registrar to publish")
	}

	// The Dean, made Registrar too, approved the sheet: they can't publish (BR-ACCESS-002).
	servertest.Owner(t, a, m.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
			values ($1,$2,$3,'registrar','institution',null,'2026-01-01',$3)`, uuid.New(), tid, user("dean"))
		return err
	})
	_, d = m.dean.Do("GET", "/v1/deliberations/"+did, nil)
	if r := d["rights"].(map[string]any); r["publish"] != false || r["why"] != "own_approval" {
		t.Fatalf("approver's rights: %v", r)
	}
	if st, b2 := m.dean.Do("POST", "/v1/deliberations/"+did+"/publish", map[string]any{"version": ver(d)}); st != 403 || b2["code"] != "results.own_approval" {
		t.Fatalf("approver publishing: %d %v", st, b2)
	}
	st, d = m.regr.Do("POST", "/v1/deliberations/"+did+"/publish", map[string]any{"version": ver(d)})
	if st != 200 || d["status"] != "published" || student(d, s2)["outcome"] != "pass" {
		t.Fatalf("publish: %d %v", st, d)
	}
	if c := cohorts(m.dean); c["status"] != "published" || c["deliberationId"] != did {
		t.Fatalf("board after: %v", c)
	}

	// One "results are out" event per student, with no grades in it.
	servertest.Owner(t, a, m.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from outbox_events where tenant_id = $1 and type = 'assessment.ResultPublished.v1'
			and not (payload ? 'gpa') and not (payload ? 'outcome')`, tid).Scan(&n); err != nil {
			return err
		}
		if n != 3 {
			t.Errorf("published events: %d", n)
		}
		return nil
	})
}

func student(d map[string]any, id string) map[string]any {
	for _, r := range d["students"].([]any) {
		if m := r.(map[string]any); m["studentId"] == id {
			return m
		}
	}
	return nil
}

func inInboxAs(t *testing.T, c servertest.Caller, kind, id string) bool {
	t.Helper()
	st, b := c.Do("GET", "/v1/inbox?kind="+kind, nil)
	if st != 200 {
		t.Fatalf("inbox: %d %v", st, b)
	}
	for _, it := range b["items"].([]any) {
		if it.(map[string]any)["id"] == id {
			return true
		}
	}
	return false
}

// juryStaff makes the lecturer and the HOD active staff accounts, so they can sit on a jury.
func juryStaff(t *testing.T, a *server.App, m *marksSchool) {
	t.Helper()
	servertest.Owner(t, a, m.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for i, l := range []string{"lect", "hod"} {
			if _, err := tx.Exec(ctx, `insert into staff_members (tenant_id, person_id, staff_number, contract, email)
				values ($1,$2,$3,'permanent',$4) on conflict do nothing`, tid, servertest.SeedID(m.slug, "person:"+l),
				"ST-J"+string(rune('1'+i)), l+"@jury.test"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update users set status = 'active' where tenant_id = $1 and id = $2`, tid,
				servertest.SeedID(m.slug, "user:"+l)); err != nil {
				return err
			}
		}
		return nil
	})
}

// approvedSheet enters marks for the three students (totals 72, 48, 80), submits the sheet and
// has the HOD then the Dean approve it, through the API.
func approvedSheet(t *testing.T, m *marksSchool) {
	t.Helper()
	_, sheet := m.lect.Do("GET", "/v1/offerings/"+m.offering+"/marks", nil)
	id := sheet["id"].(string)
	_, b := m.lect.Do("PUT", "/v1/marks-sheets/"+id+"/items", map[string]any{"version": 1, "items": []any{map[string]any{"code": "CA", "name": "CA", "max": "30"}}})
	var entries []any
	for i, marks := range [][2]string{{"25", "47"}, {"15", "33"}, {"20", "60"}} {
		entries = append(entries, map[string]any{"studentId": m.students[i], "item": "CA", "score": marks[0]},
			map[string]any{"studentId": m.students[i], "item": "", "score": marks[1]})
	}
	m.lect.Do("POST", "/v1/marks-sheets/"+id+"/marks", map[string]any{"entries": entries})
	_, b = m.lect.Do("POST", "/v1/marks-sheets/"+id+"/submit", map[string]any{"version": ver(b)})
	_, b = m.hod.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)})
	if st, b := m.dean.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)}); st != 200 || b["status"] != "approved" {
		t.Fatalf("approve: %d %v", st, b)
	}
}
