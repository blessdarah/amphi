//go:build integration

package assessment

import (
	"testing"
)

// A-21 resit marks: after publication, s2 resits CSC301 (D+, 48; CA 15). Only its lecturer opens
// the sheet; a mark over the cap records C · 50; the HOD returns it, then approves it (never the
// lecturer who entered it): s2's published semester is recomputed, they leave the resit list and
// the change is logged as a resit.
func TestResitSheets(t *testing.T) {
	m, a := newMarksSchool(t, false)
	publishedResults(t, a, m)
	s2 := m.students[1]
	open := map[string]any{"semesterId": m.semester, "offeringId": m.offering}

	if st, b := m.dean.Do("POST", "/v1/resit-sheets", open); st != 403 || b["code"] != "resits.not_lecturer" {
		t.Fatalf("dean opens: %d %v", st, b)
	}
	st, sh := m.lect.Do("POST", "/v1/resit-sheets", open)
	lines, _ := sh["lines"].([]any)
	if st != 201 || sh["status"] != "draft" || sh["cap"] != "C" || sh["capTotal"] != "50" || len(lines) != 1 {
		t.Fatalf("open: %d %v", st, sh)
	}
	if l := lines[0].(map[string]any); l["studentId"] != s2 || l["firstGrade"] != "D+" || l["firstTotal"] != "48" || l["ca"] != "15" {
		t.Fatalf("line: %v", l)
	}
	id := sh["id"].(string)
	if st, b := m.lect.Do("POST", "/v1/resit-sheets", open); st != 409 || b["code"] != "resits.already_open" {
		t.Fatalf("open twice: %d %v", st, b)
	}
	_, rs := m.regr.Do("GET", "/v1/resits?semesterId="+m.semester, nil)
	if c := rs["items"].([]any)[0].(map[string]any); c["sheetId"] != id || c["sheetStatus"] != "draft" {
		t.Fatalf("resit list shows the sheet: %v", c)
	}

	// Marks: complete before sending, in range, capped at C.
	if st, b := m.lect.Do("POST", "/v1/resit-sheets/"+id+"/submit", map[string]any{"version": ver(sh)}); st != 409 || b["code"] != "resits.incomplete" {
		t.Fatalf("submit empty: %d %v", st, b)
	}
	over, mark := "101", "78" // the resit is the course mark
	if sh["mode"] == "replace_exam" {
		over, mark = "71", "65" // out of the exam's 70; with the CA 15: 80
	}
	if st, b := m.lect.Do("POST", "/v1/resit-sheets/"+id+"/marks", map[string]any{"entries": []any{map[string]any{"studentId": s2, "mark": over}}}); st != 422 ||
		b["code"] != "resits.out_of_range" {
		t.Fatalf("out of range: %d %v", st, b)
	}
	st, sh = m.lect.Do("POST", "/v1/resit-sheets/"+id+"/marks", map[string]any{"entries": []any{map[string]any{"studentId": s2, "mark": mark}}})
	if l := sh["lines"].([]any)[0].(map[string]any); st != 200 || l["recorded"] != "50" || l["capped"] != true {
		t.Fatalf("capped mark: %d %v", st, sh)
	}
	st, sh = m.lect.Do("POST", "/v1/resit-sheets/"+id+"/submit", map[string]any{"version": ver(sh)})
	if st != 200 || sh["status"] != "submitted" {
		t.Fatalf("submit: %d %v", st, sh)
	}

	// The HOD returns it, then approves it; the lecturer can't approve.
	if !inInboxAs(t, m.hod, "resit_sheet", id) {
		t.Fatal("inbox: the HOD approves")
	}
	if st, _ := m.lect.Do("POST", "/v1/resit-sheets/"+id+"/approve", map[string]any{"version": ver(sh)}); st != 403 {
		t.Fatalf("lecturer approves: %d", st)
	}
	st, sh = m.hod.Do("POST", "/v1/resit-sheets/"+id+"/return", map[string]any{"version": ver(sh), "comment": "Check the script"})
	if st != 200 || sh["status"] != "draft" || sh["returnComment"] != "Check the script" {
		t.Fatalf("return: %d %v", st, sh)
	}
	_, sh = m.lect.Do("POST", "/v1/resit-sheets/"+id+"/submit", map[string]any{"version": ver(sh)})
	st, sh = m.hod.Do("POST", "/v1/resit-sheets/"+id+"/approve", map[string]any{"version": ver(sh)})
	if st != 200 || sh["status"] != "approved" {
		t.Fatalf("approve: %d %v", st, sh)
	}

	// Recorded: s2 passes CSC301 at C · 50 and no longer resits; the log has it.
	if st, b := m.regr.Do("GET", "/v1/resits?semesterId="+m.semester, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("resits after approval: %d %v", st, b)
	}
	_, gc := m.regr.Do("GET", "/v1/grade-changes?semesterId="+m.semester, nil)
	items, _ := gc["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("grade changes: %v", gc)
	}
	if c := items[0].(map[string]any); c["kind"] != "resit" || c["fromGrade"] != "D+" || c["toTotal"] != "50" || c["toGrade"] != "C" ||
		c["fromOutcome"] != "resit" || c["toOutcome"] == "resit" {
		t.Fatalf("logged resit: %v", c)
	}
}
