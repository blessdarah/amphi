//go:build integration

package assessment

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// deliverGradeChanges hands the outbox's GradeChanged events to their subscribers, twice each:
// the second time must change nothing.
func deliverGradeChanges(t *testing.T, a *server.App, slug string) int {
	t.Helper()
	tn := servertest.TenantBySlug(t, a, slug)
	var es []outbox.Envelope
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		rows, err := tx.Query(ctx, `select id, aggregate_id, aggregate_seq, payload, occurred_at from outbox_events
			where tenant_id = $1 and type = 'assessment.GradeChanged.v1' order by occurred_at`, tid)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e := outbox.Envelope{TenantID: tid, Type: "assessment.GradeChanged.v1"}
			var payload []byte
			if err := rows.Scan(&e.ID, &e.AggregateID, &e.Seq, &payload, &e.OccurredAt); err != nil {
				return err
			}
			e.Payload = json.RawMessage(payload)
			es = append(es, e)
		}
		return rows.Err()
	})
	ctx := actor.With(tenancy.With(context.Background(), tn), actor.System(actor.KindSystem))
	for _, e := range es {
		for range 2 {
			if err := a.Deliver(ctx, e); err != nil {
				t.Fatalf("deliver %s: %v", e.ID, err)
			}
		}
	}
	return len(es)
}

// A-21: s2's transcript is issued, then their CSC301 resit is approved. The transcript is
// superseded (its code says so, not what it said), its request is due a free reissue in the
// Registry's Inbox, and s2 is told which course changed, never the grade. The attestation, with
// no grades on it, stays valid. Reissuing makes a fresh transcript and revokes the old one.
func TestTranscriptSupersededAfterResit(t *testing.T) {
	m, a := newMarksSchool(t, false)
	publishedResults(t, a, m)
	s2 := m.students[1]

	issue := func(kind string) (map[string]any, string) {
		t.Helper()
		st, r := m.regr.Do("POST", "/v1/document-requests", map[string]any{"studentId": s2, "kind": kind, "copies": 1, "language": "en"})
		if st != 201 {
			t.Fatalf("request %s: %d %v", kind, st, r)
		}
		st, r = m.regr.Do("POST", "/v1/document-requests/"+r["id"].(string)+"/issue", map[string]any{"version": ver(r)})
		if st != 200 {
			t.Fatalf("issue %s: %d %v", kind, st, r)
		}
		return r, r["documents"].([]any)[0].(map[string]any)["code"].(string)
	}
	tr, trCode := issue("transcript")
	_, atCode := issue("attestation")

	// The resit: 78, recorded C · 50, approved by the HOD.
	_, sh := m.lect.Do("POST", "/v1/resit-sheets", map[string]any{"semesterId": m.semester, "offeringId": m.offering})
	id := sh["id"].(string)
	mark := "78"
	if sh["mode"] == "replace_exam" {
		mark = "65"
	}
	m.lect.Do("POST", "/v1/resit-sheets/"+id+"/marks", map[string]any{"entries": []any{map[string]any{"studentId": s2, "mark": mark}}})
	_, sh = m.lect.Do("GET", "/v1/resit-sheets/"+id, nil)
	_, sh = m.lect.Do("POST", "/v1/resit-sheets/"+id+"/submit", map[string]any{"version": ver(sh)})
	if st, b := m.hod.Do("POST", "/v1/resit-sheets/"+id+"/approve", map[string]any{"version": ver(sh)}); st != 200 {
		t.Fatalf("approve: %d %v", st, b)
	}
	// Issued after the change but before the event reached transcripts: made from the corrected
	// results, it stays valid (review on PR #5).
	_, freshCode := issue("transcript")
	if n := deliverGradeChanges(t, a, m.slug); n != 1 {
		t.Fatalf("grade changes delivered: %d", n)
	}
	if st, v := verify(t, a, m.slug, freshCode); st != 200 || v["result"] != "valid" {
		t.Fatalf("copy issued after the change: %d %v", st, v)
	}

	// The transcript's code: superseded, without its content; the attestation's: valid.
	if st, v := verify(t, a, m.slug, trCode); st != 200 || v["result"] != "superseded" || v["supersededOn"] != time.Now().UTC().Format(time.DateOnly) ||
		v["document"] != nil {
		t.Fatalf("superseded code: %d %v", st, v)
	}
	if st, v := verify(t, a, m.slug, atCode); st != 200 || v["result"] != "valid" {
		t.Fatalf("attestation code: %d %v", st, v)
	}

	// Due a free reissue, in the Registry's Inbox; reissuing clears it.
	reqID := tr["id"].(string)
	_, r := m.regr.Do("GET", "/v1/document-requests/"+reqID, nil)
	if r["reissueDue"] != true || r["documents"].([]any)[0].(map[string]any)["status"] != "superseded" || r["rights"].(map[string]any)["reissue"] != true {
		t.Fatalf("request after the change: %v", r)
	}
	if !inInboxAs(t, m.regr, "document_request", reqID) {
		t.Fatal("inbox: the free reissue")
	}
	st, r := m.regr.Do("POST", "/v1/document-requests/"+reqID+"/reissue", map[string]any{"version": ver(r), "reason": "Grade changed after the resit"})
	docs, _ := r["documents"].([]any)
	if st != 200 || r["reissueDue"] == true || len(docs) != 2 || docs[0].(map[string]any)["status"] != "valid" || docs[1].(map[string]any)["status"] != "revoked" {
		t.Fatalf("reissue: %d %v", st, r)
	}
	if st, v := verify(t, a, m.slug, trCode); st != 200 || v["result"] != "revoked" {
		t.Fatalf("old code after the reissue: %d %v", st, v)
	}

	// s2 is told: which course, no grade.
	var kind string
	var params []byte
	servertest.Owner(t, a, m.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		return tx.QueryRow(ctx, `select n.kind, n.params from notifications n join students s on s.tenant_id = n.tenant_id and s.person_id = n.person_id
			where n.tenant_id = $1 and s.id = $2 and n.kind in ('grade_changed', 'resit_recorded')`, tid, uuid.MustParse(s2)).Scan(&kind, &params)
	})
	var p map[string]string
	_ = json.Unmarshal(params, &p)
	if kind != "resit_recorded" || p["course"] != "CSC301" || len(p) != 1 {
		t.Fatalf("notification: %s %s", kind, params)
	}
}
