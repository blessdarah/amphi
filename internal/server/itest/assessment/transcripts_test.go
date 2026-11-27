//go:build integration

package assessment

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// publishedResults takes the approved sheet through a jury to published results: the lecturer
// presides, the HOD sits, the Registrar publishes.
func publishedResults(t *testing.T, a *server.App, m *marksSchool) {
	t.Helper()
	juryStaff(t, a, m)
	approvedSheet(t, m)
	_, cs := m.dean.Do("GET", "/v1/cohorts?semesterId="+m.semester, nil)
	row := cs["items"].([]any)[0].(map[string]any)
	st, d := m.dean.Do("POST", "/v1/deliberations", map[string]any{"semesterId": m.semester, "programmeId": row["programmeId"], "level": 300,
		"president": servertest.SeedID(m.slug, "user:lect").String(), "members": []string{servertest.SeedID(m.slug, "user:hod").String()},
		"endsOn": time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)})
	if st != 201 {
		t.Fatalf("convene: %d %v", st, d)
	}
	id := d["id"].(string)
	_, d = m.lect.Do("POST", "/v1/deliberations/"+id+"/sign", map[string]any{"version": ver(d)})
	if st, d = m.regr.Do("POST", "/v1/deliberations/"+id+"/publish", map[string]any{"version": ver(d)}); st != 200 || d["status"] != "published" {
		t.Fatalf("publish: %d %v", st, d)
	}
}

// verify checks a code as anyone would: no sign-in, on the school's host (BR-LIFE-006).
func verify(t *testing.T, a *server.App, slug, code string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", "/v1/verify/documents/"+code, nil)
	req.Host = slug + ".localhost"
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// A-21: the resit list from published results; a transcript request held by a hold that blocks
// transcripts (BR-FIN-002), issued once it is lifted with a verification code anyone can check,
// then reissued: the old code checks as revoked (BR-LIFE-006).
func TestTranscriptsAndResits(t *testing.T) {
	m, a := newMarksSchool(t, false)
	s1, s2 := m.students[0], m.students[1]

	// Before any results: an attestation can be issued, a transcript can't.
	st, r := m.regr.Do("POST", "/v1/document-requests", map[string]any{"studentId": s1, "kind": "transcript", "copies": 2, "language": "en"})
	if st != 201 || r["reference"] == "" || r["rights"].(map[string]any)["issue"] != false {
		t.Fatalf("request before results: %d %v", st, r)
	}
	if st, b := m.regr.Do("POST", "/v1/document-requests/"+r["id"].(string)+"/issue", map[string]any{"version": ver(r)}); st != 409 ||
		b["code"] != "transcripts.no_results" {
		t.Fatalf("issue without results: %d %v", st, b)
	}
	if st, b := m.dean.Do("GET", "/v1/document-requests", nil); st != 403 {
		t.Fatalf("dean reading requests: %d %v", st, b)
	}

	publishedResults(t, a, m)

	// The resit list: s2 failed CSC301 with D+ (48) and resits it, at the LMD fee, capped at C.
	st, rs := m.regr.Do("GET", "/v1/resits?semesterId="+m.semester, nil)
	items, _ := rs["items"].([]any)
	if st != 200 || len(items) != 1 {
		t.Fatalf("resits: %d %v", st, rs)
	}
	course := items[0].(map[string]any)
	studs := course["students"].([]any)
	if course["courseCode"] != "CSC301" || course["fee"] != 10000.0 || course["cap"] != "C" || len(studs) != 1 ||
		studs[0].(map[string]any)["studentId"] != s2 || studs[0].(map[string]any)["grade"] != "D+" {
		t.Fatalf("resit course: %v", course)
	}

	// The transcript preview now has the semester; a documents hold blocks issuing.
	_, r = m.regr.Do("GET", "/v1/document-requests/"+r["id"].(string), nil)
	content := r["content"].(map[string]any)
	if len(content["semesters"].([]any)) != 1 || content["cgpa"] != 3.5 || r["rights"].(map[string]any)["issue"] != true {
		t.Fatalf("preview: %v", r)
	}
	st, h := m.regr.Do("POST", "/v1/holds", map[string]any{"studentId": s1, "kind": "documents", "blocks": []string{"transcripts"},
		"reason": "missing_document"})
	if st != 201 {
		t.Fatalf("hold: %d %v", st, h)
	}
	if st, b := m.regr.Do("GET", "/v1/document-requests?queue=held", nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("held queue: %d %v", st, b)
	}
	if st, b := m.regr.Do("POST", "/v1/document-requests/"+r["id"].(string)+"/issue", map[string]any{"version": ver(r)}); st != 409 ||
		b["code"] != "transcripts.held" {
		t.Fatalf("issue while held: %d %v", st, b)
	}
	if st, b := m.regr.Do("POST", "/v1/holds/"+h["id"].(string)+"/lift", map[string]any{"version": ver(h), "reason": "resolved"}); st != 200 {
		t.Fatalf("lift: %d %v", st, b)
	}
	if !inInboxAs(t, m.regr, "document_request", r["id"].(string)) {
		t.Fatal("inbox: the Registrar issues it")
	}

	// Issued: frozen, with a code anyone can check.
	st, r = m.regr.Do("POST", "/v1/document-requests/"+r["id"].(string)+"/issue", map[string]any{"version": ver(r)})
	if st != 200 || r["status"] != "issued" || len(r["documents"].([]any)) != 1 {
		t.Fatalf("issue: %d %v", st, r)
	}
	code := r["documents"].([]any)[0].(map[string]any)["code"].(string)
	if st, v := verify(t, a, m.slug, code); st != 200 || v["result"] != "valid" || v["document"].(map[string]any)["matricule"] != "25SC0001" {
		t.Fatalf("verify: %d %v", st, v)
	}
	if st, _ := verify(t, a, m.slug, "0000-0000-0000"); st != 404 {
		t.Fatalf("unknown code: %d", st)
	}

	// Reissued: a new code; the old one checks as revoked.
	st, r = m.regr.Do("POST", "/v1/document-requests/"+r["id"].(string)+"/reissue", map[string]any{"version": ver(r), "reason": "Lost in the post"})
	docs, _ := r["documents"].([]any)
	if st != 200 || len(docs) != 2 || docs[0].(map[string]any)["code"] == code || docs[1].(map[string]any)["status"] != "revoked" {
		t.Fatalf("reissue: %d %v", st, r)
	}
	if st, v := verify(t, a, m.slug, code); st != 200 || v["result"] != "revoked" || v["document"] != nil {
		t.Fatalf("old code: %d %v", st, v)
	}

	// An attestation; a cancelled request.
	st, at := m.regr.Do("POST", "/v1/document-requests", map[string]any{"studentId": s2, "kind": "attestation", "copies": 1, "language": "fr"})
	if st != 201 || at["content"].(map[string]any)["programme"] != "Info" {
		t.Fatalf("attestation: %d %v", st, at)
	}
	if st, b := m.regr.Do("POST", "/v1/document-requests/"+at["id"].(string)+"/cancel", map[string]any{"version": ver(at), "reason": "Asked twice"}); st != 200 ||
		b["status"] != "cancelled" {
		t.Fatalf("cancel: %d %v", st, b)
	}
}
