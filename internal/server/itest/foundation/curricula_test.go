//go:build integration

package foundation

import (
	"context"
	"fmt"
	"testing"
)

// Curriculum versions (M02, A-07) at uba, which is live: the full chain HOD → Vice-Dean →
// Dean → DVC teaching, returns, separation of duties, the checks, the diff and the course
// bank's "in use" rule. Each run makes its own programme and courses (fresh codes).
func TestCurriculumChain(t *testing.T) {
	a := integrationApp(t)
	hod, vdp, dean := as(t, a, "uba", "hod_csc"), as(t, a, "uba", "vdp_sc"), as(t, a, "uba", "dean_sc")
	dvc, student, hodMat := as(t, a, "uba", "dvc_teaching"), as(t, a, "uba", "student01"), as(t, a, "uba", "hod_mat")
	csc := seedID("uba", "dept:CSC").String()

	// A 1-level programme of 12 credits, and two 6-credit courses for it.
	st, prog := hod.Do("POST", "/v1/programmes", map[string]any{
		"departmentId": csc, "code": "CERT-" + letters(4), "nameEn": "Certificate", "nameFr": "Certificat",
		"cycle": "licence", "qualificationEn": "Certificate", "qualificationFr": "Certificat",
		"levels": 1, "totalCredits": 12, "maxSemesterCredits": 6,
	})
	if st != 201 {
		t.Fatalf("programme: %d %v", st, prog)
	}
	pid := prog["id"].(string)
	prefix := letters(3)
	course := func(n string) string {
		st, c := hod.Do("POST", "/v1/courses", map[string]any{
			"departmentId": csc, "code": prefix + n, "titleEn": "Course " + n, "titleFr": "Cours " + n, "credits": 6,
			"hours": map[string]int{"lecture": 30, "tutorial": 15, "practical": 0}, "weighting": map[string]int{"ca": 30, "exam": 70},
		})
		if st != 201 {
			t.Fatalf("course %s: %d %v", n, st, c)
		}
		return c["id"].(string)
	}
	c1, c2, c3 := course("901"), course("902"), course("903")

	// Who may start one: the HOD and the faculty's Vice-Dean; not a student or another department's HOD.
	body := map[string]any{"programmeId": pid, "fromYear": 2027, "notes": "First intake"}
	for name, c := range map[string]caller{"student": student, "HOD of MAT": hodMat, "Dean": dean} {
		if st, b := c.Do("POST", "/v1/curricula", body); st != 403 {
			t.Fatalf("%s create: %d %v", name, st, b)
		}
	}
	st, v := hod.Do("POST", "/v1/curricula", body)
	if st != 201 || v["status"] != "draft" || v["number"] != 1.0 || v["label"] != "v1 (2027)" {
		t.Fatalf("create: %d %v", st, v)
	}
	id := v["id"].(string)
	if st, b := hod.Do("POST", "/v1/curricula", body); st != 409 || b["code"] != "curriculum.year_taken" {
		t.Fatalf("same year: %d %v", st, b)
	}

	// The builder: one course per semester. Then the checks pass.
	contents := func(version float64, entries ...map[string]any) (int, map[string]any) {
		return hod.Do("PUT", "/v1/curricula/"+id+"/contents", map[string]any{"version": version, "groups": []any{}, "entries": entries})
	}
	core := func(cid string, sem int) map[string]any {
		return map[string]any{"courseId": cid, "level": 1, "semester": sem, "kind": "core"}
	}
	st, v = contents(1, core(c1, 1))
	if st != 200 || v["version"] != 2.0 || v["entries"].([]any)[0].(map[string]any)["credits"] != 6.0 {
		t.Fatalf("contents: %d %v", st, v)
	}
	st, chk := student.Do("GET", "/v1/curricula/"+id+"/checks", nil)
	if st != 200 || chk["ok"] != false || problem(chk, "semester_empty") == nil || problem(chk, "total_mismatch") == nil {
		t.Fatalf("checks with a gap: %d %v", st, chk)
	}
	if st, b := hod.Do("POST", "/v1/curricula/"+id+"/submit", map[string]any{"version": 2}); st != 422 || b["code"] != "curriculum.checks_failed" {
		t.Fatalf("submit with a gap: %d %v", st, b)
	}
	if st, b := contents(2, core(c1, 1), map[string]any{"courseId": c2, "level": 2, "semester": 1, "kind": "core"}); st != 422 {
		t.Fatalf("level 2 of a 1-level programme: %d %v", st, b)
	}
	if st, v = contents(2, core(c1, 1), core(c2, 2)); st != 200 {
		t.Fatalf("contents: %d %v", st, v)
	}
	if st, chk = hod.Do("GET", "/v1/curricula/"+id+"/checks", nil); chk["ok"] != true {
		t.Fatalf("checks: %d %v", st, chk)
	}

	// Submit: to the Vice-Dean. The HOD and the Dean can't decide this stage.
	st, v = hod.Do("POST", "/v1/curricula/"+id+"/submit", map[string]any{"version": 3})
	if st != 200 || v["status"] != "at_vice_dean" || v["waitingOn"] != "vice_dean" {
		t.Fatalf("submit: %d %v", st, v)
	}
	if st, b := hod.Do("PUT", "/v1/curricula/"+id+"/contents", map[string]any{"version": 4, "groups": []any{}, "entries": []any{}}); st != 409 ||
		b["code"] != "curriculum.locked" {
		t.Fatalf("edit in review: %d %v", st, b)
	}
	for name, c := range map[string]caller{"HOD": hod, "Dean": dean, "DVC": dvc} {
		if st, b := c.Do("POST", "/v1/curricula/"+id+"/approve", map[string]any{"version": 4}); st != 403 {
			t.Fatalf("%s at the Vice-Dean stage: %d %v", name, st, b)
		}
	}
	// It waits in the Vice-Dean's Inbox (A-22), and in nobody else's.
	if !inInbox(t, vdp, "curriculum", id) || inInbox(t, hod, "curriculum", id) || inInbox(t, dean, "curriculum", id) {
		t.Fatal("inbox at the Vice-Dean stage")
	}
	if st, v = vdp.Do("POST", "/v1/curricula/"+id+"/approve", map[string]any{"version": 4, "comment": "Fine"}); st != 200 || v["status"] != "at_dean" {
		t.Fatalf("forward: %d %v", st, v)
	}
	if !inInbox(t, dean, "curriculum", id) || inInbox(t, vdp, "curriculum", id) {
		t.Fatal("inbox at the Dean stage")
	}

	// The Dean returns it; a comment is required.
	if st, b := dean.Do("POST", "/v1/curricula/"+id+"/return", map[string]any{"version": 5}); st != 422 {
		t.Fatalf("return without comment: %d %v", st, b)
	}
	st, v = dean.Do("POST", "/v1/curricula/"+id+"/return", map[string]any{"version": 5, "comment": "Swap the two courses"})
	if st != 200 || v["status"] != "returned" {
		t.Fatalf("return: %d %v", st, v)
	}

	// Fixed and resubmitted, then all the way through.
	if st, v = contents(6, core(c2, 1), core(c1, 2)); st != 200 {
		t.Fatalf("fix: %d %v", st, v)
	}
	steps := []struct {
		who    caller
		path   string
		status string
	}{
		{hod, "submit", "at_vice_dean"},
		{vdp, "approve", "at_dean"},
		{dean, "approve", "at_senate"},
		{dvc, "approve", "approved"},
	}
	ver := 7.0
	for _, s := range steps {
		req := map[string]any{"version": ver}
		if s.path == "approve" {
			req["reference"] = "ref " + s.status
		}
		st, v = s.who.Do("POST", "/v1/curricula/"+id+"/"+s.path, req)
		if st != 200 || v["status"] != s.status {
			t.Fatalf("%s → %s: %d %v", s.path, s.status, st, v)
		}
		ver = v["version"].(float64)
	}
	// 2027 intake: approved, not yet in force (this year's intake is 2026).
	if v["phase"] != "approved" || v["approvedAt"] == nil {
		t.Fatalf("approved: %v", v)
	}
	if ds := v["decisions"].([]any); len(ds) != 7 { // submit, forward, return, submit, forward, approve, approve
		t.Fatalf("history: %v", ds)
	}

	// Locked (BR-FND-008), not deletable, and its courses are now in use (BR-FND-015).
	if st, b := hod.Do("PATCH", "/v1/curricula/"+id, map[string]any{"version": ver, "notes": "x"}); st != 409 || b["code"] != "curriculum.locked" {
		t.Fatalf("edit approved: %d %v", st, b)
	}
	if st, b := hod.Do("DELETE", "/v1/curricula/"+id+"?version="+fmt.Sprint(int(ver)), nil); st != 409 || b["code"] != "curriculum.not_deletable" {
		t.Fatalf("delete approved: %d %v", st, b)
	}
	if st, b := hod.Do("DELETE", "/v1/courses/"+c1+"?version=1", nil); st != 409 || b["code"] != "course.in_use" {
		t.Fatalf("delete a course in use: %d %v", st, b)
	}

	// v2 for 2028, copied: the diff against v1 is empty until something changes.
	st, v2 := hod.Do("POST", "/v1/curricula", map[string]any{"programmeId": pid, "fromYear": 2028, "copyFrom": id})
	if st != 201 || v2["number"] != 2.0 || v2["copiedFrom"] != id || len(v2["entries"].([]any)) != 2 {
		t.Fatalf("copy: %d %v", st, v2)
	}
	id2 := v2["id"].(string)
	st, d := student.Do("GET", "/v1/curricula/"+id2+"/diff", nil)
	if st != 200 || d["baseId"] != id || len(d["added"].([]any))+len(d["removed"].([]any))+len(d["changed"].([]any)) != 0 {
		t.Fatalf("diff of a copy: %d %v", st, d)
	}
	if st, b := hod.Do("PUT", "/v1/curricula/"+id2+"/contents", map[string]any{"version": 1, "groups": []any{},
		"entries": []any{core(c2, 1), core(c3, 2)}}); st != 200 {
		t.Fatalf("v2 contents: %d %v", st, b)
	}
	st, d = hod.Do("GET", "/v1/curricula/"+id2+"/diff", nil)
	if st != 200 || len(d["added"].([]any)) != 1 || len(d["removed"].([]any)) != 1 || len(d["changed"].([]any)) != 0 {
		t.Fatalf("diff: %d %v", st, d)
	}

	// Separation of duties: the Vice-Dean submits v2, so can't forward it.
	if st, b := vdp.Do("POST", "/v1/curricula/"+id2+"/submit", map[string]any{"version": 2}); st != 200 || b["status"] != "at_vice_dean" {
		t.Fatalf("vice-dean submits: %d %v", st, b)
	}
	if st, b := vdp.Do("POST", "/v1/curricula/"+id2+"/approve", map[string]any{"version": 3}); st != 403 || b["code"] != "curriculum.own_submission" {
		t.Fatalf("own submission: %d %v", st, b)
	}

	// Lists: what waits on the Vice-Dean, and the programme's versions.
	st, page := vdp.Do("GET", "/v1/curricula?status=at_vice_dean&programmeId="+pid, nil)
	if st != 200 || len(page["items"].([]any)) != 1 {
		t.Fatalf("waiting: %d %v", st, page)
	}
	if st, page = student.Do("GET", "/v1/curricula?programmeId="+pid, nil); st != 200 || len(page["items"].([]any)) != 2 {
		t.Fatalf("list: %d %v", st, page)
	}

	// Audited and published: one audit row and one event per change of v1.
	var audits, events int
	err := a.DB().ReadTx(asTenant(t, a, "uba"), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select count(*) from audit_log where entity_type = 'curriculum' and entity_id = $1`, id).Scan(&audits); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from outbox_events where aggregate_id = $1`, id).Scan(&events)
	})
	// create, 2 content saves (the refused one writes nothing), submit, forward, return, 1 save,
	// submit, forward, approve, approve
	if err != nil || audits != 11 || events != 11 {
		t.Fatalf("audit %d events %d: %v", audits, events, err)
	}
}

// The seeded BSC-CSC v1 (2024) is the version in force: the students' intake year.
func TestCurriculumSeededActive(t *testing.T) {
	a := integrationApp(t)
	st, v := as(t, a, "uba", "student01").Do("GET", "/v1/curricula/"+seedID("uba", "curriculum:BSc-CSC-2024").String(), nil)
	if st != 200 || v["status"] != "approved" || v["phase"] != "active" || len(v["entries"].([]any)) != 4 {
		t.Fatalf("seeded: %d %v", st, v)
	}
}

func problem(chk map[string]any, code string) map[string]any {
	for _, p := range chk["problems"].([]any) {
		if m := p.(map[string]any); m["code"] == code {
			return m
		}
	}
	return nil
}

// inInbox: the caller's Inbox (A-22) holds the item of this kind and id.
func inInbox(t *testing.T, c caller, kind, id string) bool {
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
