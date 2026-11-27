//go:build integration

package assessment

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// The transcripts pages (Paper P5-21): the Registrar's queue, recording a request (search, a
// student is required), the request with its preview and checks, a hold refusing the issue,
// issuing with a code, reissuing (a reason is required), cancelling; and the resit list.
func TestWebTranscripts(t *testing.T) {
	m, a := newMarksSchool(t, false)
	regr, dean := webSession(t, a, m.slug, "registrar"), webSession(t, a, m.slug, "dean")
	s1 := m.students[0]

	if st, page, _ := regr.get("/admin/transcripts"); st != 200 || !strings.Contains(page, "Nothing to issue") || !strings.Contains(page, "Transcripts and attestations") {
		t.Fatalf("empty queue: %d", st)
	}
	if st, _, _ := dean.get("/admin/transcripts"); st != 403 {
		t.Fatalf("dean: %d", st)
	}
	if _, page, _ := regr.get("/admin/transcripts?new=1"); !strings.Contains(page, "Record request") {
		t.Fatal("new request drawer")
	}

	// Find the student, then record: a student is required.
	if st, page, _ := regr.post("/admin/transcripts/new", url.Values{"q": {"25SC0001"}, "do": {"search"}, "kind": {"transcript"}, "copies": {"2"}}); st != 200 ||
		!strings.Contains(page, `value="`+s1+`"`) {
		t.Fatalf("search: %d", st)
	}
	form := url.Values{"kind": {"transcript"}, "copies": {"2"}, "language": {"en"}}
	if st, page, _ := regr.post("/admin/transcripts/new", form); st != 422 || !strings.Contains(page, "Find and choose the student") {
		t.Fatalf("no student: %d", st)
	}
	form.Set("student", s1)
	st, _, to := regr.post("/admin/transcripts/new", form)
	if st != 303 || !strings.HasPrefix(to, "/admin/transcripts/") || !strings.HasSuffix(to, "?done=requested") {
		t.Fatalf("record: %d %s", st, to)
	}
	req := strings.TrimSuffix(to, "?done=requested")
	id := strings.TrimPrefix(req, "/admin/transcripts/")

	// Before results: a preview with nothing on it, no issuing.
	_, page, _ := regr.get(to)
	if !strings.Contains(page, "Request recorded") || !strings.Contains(page, "No published results yet") || strings.Contains(page, "dialog=issue") {
		t.Fatal("request before results")
	}

	publishedResults(t, a, m)

	_, page, _ = regr.get(req)
	if !strings.Contains(page, "CSC301") || !strings.Contains(page, "dialog=issue") || !strings.Contains(page, "Cumulative to date · 1 semester") {
		t.Fatal("preview with results")
	}
	if _, page, _ := regr.get(req + "?dialog=issue"); !strings.Contains(page, "Issuing locks this copy") {
		t.Fatal("issue dialog")
	}

	// A hold refuses the issue; the request sits On hold.
	st, h := m.regr.Do("POST", "/v1/holds", map[string]any{"studentId": s1, "kind": "documents", "blocks": []string{"transcripts"}, "reason": "missing_document"})
	if st != 201 {
		t.Fatalf("hold: %d %v", st, h)
	}
	_, page, _ = regr.get(req)
	if !strings.Contains(page, "a hold blocks this student") || !strings.Contains(page, "/admin/students/holds?student="+s1) {
		t.Fatal("held request")
	}
	if _, page, _ := regr.get("/admin/transcripts?queue=held"); !strings.Contains(page, req) {
		t.Fatal("held queue")
	}
	_, r := m.regr.Do("GET", "/v1/document-requests/"+id, nil)
	if st, _, _ := regr.post(req+"/issue", url.Values{"version": {strconv.Itoa(ver(r))}}); st != 422 {
		t.Fatalf("issue while held: %d", st)
	}
	if st, b := m.regr.Do("POST", "/v1/holds/"+h["id"].(string)+"/lift", map[string]any{"version": ver(h), "reason": "resolved"}); st != 200 {
		t.Fatalf("lift: %d %v", st, b)
	}

	// Issue: the code shows; reissue needs a reason and revokes it.
	if st, _, to := regr.post(req+"/issue", url.Values{"version": {strconv.Itoa(ver(r))}}); st != 303 || !strings.HasSuffix(to, "done=issued") {
		t.Fatalf("issue: %d %s", st, to)
	}
	_, r = m.regr.Do("GET", "/v1/document-requests/"+id, nil)
	code := r["documents"].([]any)[0].(map[string]any)["code"].(string)
	if _, page, _ := regr.get(req); !strings.Contains(page, code) || !strings.Contains(page, "As issued") || !strings.Contains(page, "dialog=reissue") {
		t.Fatal("issued request")
	}
	if st, page, _ := regr.post(req+"/reissue", url.Values{"version": {strconv.Itoa(ver(r))}}); st != 422 || !strings.Contains(page, "Say why") {
		t.Fatalf("reissue without reason: %d", st)
	}
	if st, _, to := regr.post(req+"/reissue", url.Values{"version": {strconv.Itoa(ver(r))}, "reason": {"Lost"}}); st != 303 || !strings.HasSuffix(to, "done=reissued") {
		t.Fatalf("reissue: %d %s", st, to)
	}
	if _, page, _ := regr.get(req); !strings.Contains(page, "Revoked") || !strings.Contains(page, "Lost") {
		t.Fatal("after reissue")
	}
	if _, page, _ := regr.get("/admin/transcripts?queue=issued"); !strings.Contains(page, req) {
		t.Fatal("issued queue")
	}

	// Cancel an attestation.
	_, at := m.regr.Do("POST", "/v1/document-requests", map[string]any{"studentId": m.students[1], "kind": "attestation", "copies": 1, "language": "fr"})
	atReq := "/admin/transcripts/" + at["id"].(string)
	if _, page, _ := regr.get(atReq); !strings.Contains(page, "is enrolled in") {
		t.Fatal("attestation preview")
	}
	if st, _, to := regr.post(atReq+"/cancel", url.Values{"version": {strconv.Itoa(ver(at))}, "reason": {"Asked twice"}}); st != 303 ||
		to != "/admin/transcripts?queue=cancelled&done=cancelled" {
		t.Fatalf("cancel: %d %s", st, to)
	}

	// The resit list: CSC301, capped at C; the drawer lists s2 at D+.
	_, rs := m.regr.Do("GET", "/v1/resits?semesterId="+m.semester, nil)
	offering := rs["items"].([]any)[0].(map[string]any)["offeringId"].(string)
	_, page, _ = regr.get("/admin/resits?semester=" + m.semester)
	if !strings.Contains(page, "CSC301") || !strings.Contains(page, "Capped at C") || !strings.Contains(page, "1 course · 1 student") {
		t.Fatal("resit list")
	}
	if _, page, _ := regr.get("/admin/resits?semester=" + m.semester + "&course=" + offering); !strings.Contains(page, "D+") {
		t.Fatal("resit drawer")
	}
}
