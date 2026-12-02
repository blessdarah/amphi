//go:build integration

package assessment

import (
	"strings"
	"testing"
	"time"

	"unisys/internal/server/servertest"
)

// A-21 grade appeals: the Registry records s2's appeal against CSC301 (D+, 48) and sends it to
// the Dean, who can't pick the course's lecturer as second marker (BR-ACCESS-001) and asks the
// HOD instead; the HOD re-marks blind (the exam 33 → 41: 56 with the CA), the Dean changes the
// grade: s2's published semester is recomputed, so they no longer resit, and the change is
// logged. A second appeal is declined by the Registry.
func TestGradeAppeals(t *testing.T) {
	m, a := newMarksSchool(t, false)
	publishedResults(t, a, m)
	s2 := m.students[1]
	user := func(l string) string { return servertest.SeedID(m.slug, "user:"+l).String() }
	_, rs := m.regr.Do("GET", "/v1/resits?semesterId="+m.semester, nil)
	offering := rs["items"].([]any)[0].(map[string]any)["offeringId"].(string)

	// Filed by the Registry; one in progress per course; the Dean doesn't send it on.
	file := map[string]any{"studentId": s2, "offeringId": offering, "reason": "Q4 continues on the extra sheet"}
	st, ap := m.regr.Do("POST", "/v1/appeals", file)
	if st != 201 || ap["status"] != "filed" || !strings.HasPrefix(ap["reference"].(string), "APL-") || ap["publishedGrade"] != "D+" ||
		ap["publishedTotal"] != "48" || ap["rights"].(map[string]any)["send"] != true {
		t.Fatalf("file: %d %v", st, ap)
	}
	id := ap["id"].(string)
	if st, b := m.regr.Do("POST", "/v1/appeals", file); st != 409 || b["code"] != "appeals.already_open" {
		t.Fatalf("second appeal: %d %v", st, b)
	}
	if st, b := m.regr.Do("POST", "/v1/appeals", map[string]any{"studentId": m.students[0], "offeringId": m.semester, "reason": "x"}); st != 404 ||
		b["code"] != "appeals.not_published" {
		t.Fatalf("not a published course: %d %v", st, b)
	}
	if !inInboxAs(t, m.regr, "grade_appeal", id) {
		t.Fatal("inbox: the Registry sends it on")
	}
	if st, _ := m.dean.Do("POST", "/v1/appeals/"+id+"/send", map[string]any{"version": ver(ap)}); st != 403 {
		t.Fatalf("dean sends: %d", st)
	}
	st, ap = m.regr.Do("POST", "/v1/appeals/"+id+"/send", map[string]any{"version": ver(ap)})
	if st != 200 || ap["status"] != "at_dean" {
		t.Fatalf("send: %d %v", st, ap)
	}

	// The Dean: not the lecturer as second marker; the HOD marks blind.
	_, ap = m.dean.Do("GET", "/v1/appeals/"+id, nil)
	if r := ap["rights"].(map[string]any); r["assign"] != true || r["change"] != true || ap["script"].(map[string]any)["exam"] != "33" {
		t.Fatalf("dean's view: %v", ap)
	}
	if !inInboxAs(t, m.dean, "grade_appeal", id) {
		t.Fatal("inbox: the Dean decides")
	}
	markBy := time.Now().UTC().AddDate(0, 0, 5).Format(time.DateOnly)
	if st, b := m.dean.Do("POST", "/v1/appeals/"+id+"/assign", map[string]any{"version": ver(ap), "markerId": user("lect"), "markBy": markBy}); st != 403 ||
		b["code"] != "appeals.own_script" {
		t.Fatalf("lecturer as second marker: %d %v", st, b)
	}
	st, ap = m.dean.Do("POST", "/v1/appeals/"+id+"/assign", map[string]any{"version": ver(ap), "markerId": user("hod"), "markBy": markBy,
		"note": "Mark the whole exam"})
	if st != 200 || ap["status"] != "second_marking" || ap["blind"] != true {
		t.Fatalf("assign: %d %v", st, ap)
	}
	st, blind := m.hod.Do("GET", "/v1/appeals/"+id, nil)
	if st != 200 || blind["name"] != nil || blind["studentId"] != nil || blind["script"] != nil || blind["publishedGrade"] != nil || blind["publishedTotal"] != nil || blind["reason"] != nil || blind["rights"].(map[string]any)["mark"] != true {
		t.Fatalf("blind marker's view: %d %v", st, blind)
	}
	if !inInboxAs(t, m.hod, "grade_appeal", id) {
		t.Fatal("inbox: the second marker marks")
	}
	if st, b := m.regr.Do("POST", "/v1/appeals/"+id+"/mark", map[string]any{"version": ver(ap), "exam": "41"}); st != 403 || b["code"] != "appeals.not_marker" {
		t.Fatalf("someone else marks: %d %v", st, b)
	}
	if st, b := m.hod.Do("POST", "/v1/appeals/"+id+"/mark", map[string]any{"version": ver(ap), "exam": "71"}); st != 422 {
		t.Fatalf("over the exam's weight: %d %v", st, b)
	}
	st, ap = m.hod.Do("POST", "/v1/appeals/"+id+"/mark", map[string]any{"version": ver(ap), "exam": "41"})
	if st != 200 || ap["status"] != "at_dean" || ap["secondTotal"] != "56" {
		t.Fatalf("mark: %d %v", st, ap)
	}

	// The Dean changes the grade: s2 no longer resits; the log has it.
	if st, b := m.dean.Do("POST", "/v1/appeals/"+id+"/change", map[string]any{"version": ver(ap), "total": "48", "reason": "x"}); st != 422 ||
		b["code"] != "appeals.same_total" {
		t.Fatalf("same mark: %d %v", st, b)
	}
	st, ap = m.dean.Do("POST", "/v1/appeals/"+id+"/change", map[string]any{"version": ver(ap), "total": "56", "reason": "Q4 marked by the second marker"})
	if st != 200 || ap["status"] != "changed" || ap["newTotal"] != "56" || ap["newGrade"] == "" || ap["newGrade"] == "D+" {
		t.Fatalf("change: %d %v", st, ap)
	}
	if st, b := m.regr.Do("GET", "/v1/resits?semesterId="+m.semester, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("resits after the change: %d %v", st, b)
	}
	st, gc := m.regr.Do("GET", "/v1/grade-changes?semesterId="+m.semester, nil)
	items, _ := gc["items"].([]any)
	if st != 200 || len(items) != 1 {
		t.Fatalf("grade changes: %d %v", st, gc)
	}
	if c := items[0].(map[string]any); c["kind"] != "changed" || c["fromGrade"] != "D+" || c["toTotal"] != "56" || c["fromOutcome"] != "resit" ||
		c["toOutcome"] == "resit" || c["appealId"] != id || c["decidedBy"] != user("dean") {
		t.Fatalf("logged change: %v", c)
	}

	// Another appeal on the course, declined: a reason is required.
	st, ap = m.regr.Do("POST", "/v1/appeals", map[string]any{"studentId": s2, "offeringId": offering, "reason": "Again"})
	if st != 201 {
		t.Fatalf("file again: %d %v", st, ap)
	}
	if st, b := m.regr.Do("POST", "/v1/appeals/"+ap["id"].(string)+"/decline", map[string]any{"version": ver(ap)}); st != 422 ||
		b["code"] != "appeals.decision_reason_required" {
		t.Fatalf("decline without why: %d %v", st, b)
	}
	if st, b := m.regr.Do("POST", "/v1/appeals/"+ap["id"].(string)+"/decline", map[string]any{"version": ver(ap), "reason": "Already decided"}); st != 200 ||
		b["status"] != "declined" {
		t.Fatalf("decline: %d %v", st, b)
	}
	if st, b := m.regr.Do("GET", "/v1/appeals?semesterId="+m.semester, nil); st != 200 || len(b["items"].([]any)) != 2 {
		t.Fatalf("list: %d %v", st, b)
	}
	// open filters before the limit (review on PR #5): both are decided.
	if st, b := m.regr.Do("GET", "/v1/appeals?open=true", nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("open: %d %v", st, b)
	}
	if st, b := m.regr.Do("GET", "/v1/appeals?open=false", nil); st != 200 || len(b["items"].([]any)) != 2 {
		t.Fatalf("decided: %d %v", st, b)
	}
}
