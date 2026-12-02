//go:build integration

package assessment

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server/servertest"
)

// Review on PR #1: a HOD who also teaches the course enters a mark the lecturer then re-enters;
// the HOD still can't approve, across requests (the entrants are stored). And the audit log keeps
// the mark a later entry replaced.
func TestResitSheetEntrants(t *testing.T) {
	m, a := newMarksSchool(t, false)
	publishedResults(t, a, m)
	s2 := m.students[1]
	servertest.Owner(t, a, m.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into offering_lecturers (tenant_id, offering_id, person_id) values ($1, $2, $3)`, tid,
			uuid.MustParse(m.offering), servertest.SeedID(m.slug, "person:hod"))
		return err
	})
	st, sh := m.lect.Do("POST", "/v1/resit-sheets", map[string]any{"semesterId": m.semester, "offeringId": m.offering})
	if st != 201 {
		t.Fatalf("open: %d %v", st, sh)
	}
	id := sh["id"].(string)
	enter := func(c servertest.Caller, mark string) {
		t.Helper()
		if st, b := c.Do("POST", "/v1/resit-sheets/"+id+"/marks", map[string]any{"entries": []any{map[string]any{"studentId": s2, "mark": mark}}}); st != 200 {
			t.Fatalf("enter %s: %d %v", mark, st, b)
		}
	}
	enter(m.hod, "40")
	enter(m.lect, "45")
	_, sh = m.lect.Do("GET", "/v1/resit-sheets/"+id, nil)
	st, sh = m.lect.Do("POST", "/v1/resit-sheets/"+id+"/submit", map[string]any{"version": ver(sh)})
	if st != 200 {
		t.Fatalf("submit: %d %v", st, sh)
	}
	if r := sh["rights"].(map[string]any); r["approve"] == true {
		t.Fatalf("rights: %v", r)
	}
	if st, b := m.hod.Do("POST", "/v1/resit-sheets/"+id+"/approve", map[string]any{"version": ver(sh)}); st != 403 || b["code"] != "resits.own_marks" {
		t.Fatalf("earlier entrant approves: %d %v", st, b)
	}
	if st, b := m.hod.Do("POST", "/v1/resit-sheets/"+id+"/return", map[string]any{"version": ver(sh), "comment": "x"}); st != 403 ||
		b["code"] != "resits.own_marks" {
		t.Fatalf("earlier entrant returns: %d %v", st, b)
	}

	// The audit of the second entry: before 40 (400 tenths), after 45.
	var before, after []byte
	servertest.Owner(t, a, m.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		return tx.QueryRow(ctx, `select before, after from audit_log where tenant_id = $1 and entity_id = $2 and action = 'resits.enter'
			order by occurred_at desc limit 1`, tid, uuid.MustParse(id)).Scan(&before, &after)
	})
	var b, af map[string]map[string]any
	_ = json.Unmarshal(before, &b)
	_ = json.Unmarshal(after, &af)
	if b["marks"][s2] != 400.0 || af["marks"][s2] != 450.0 {
		t.Fatalf("audit before %s after %s", before, after)
	}
}
