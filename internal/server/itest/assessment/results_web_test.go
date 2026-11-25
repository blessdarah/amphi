//go:build integration

package assessment

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"unisys/internal/server/servertest"
)

// The juries pages (Paper P5-20): the board, the Dean convening a jury (search, a president
// is required), the deliberation sheet with the borderline student first, a member's decision
// (a reason is required), the president's signature and the Registrar's publication.
func TestWebResults(t *testing.T) {
	m, a := newMarksSchool(t, false)
	juryStaff(t, a, m)
	dean, lect, hod, regr := webSession(t, a, m.slug, "dean"), webSession(t, a, m.slug, "lect"), webSession(t, a, m.slug, "hod"),
		webSession(t, a, m.slug, "registrar")
	s2 := m.students[1]
	user := func(l string) string { return servertest.SeedID(m.slug, "user:"+l).String() }

	// Before the sheet is approved: waiting on marks, nothing to convene.
	if st, page, _ := dean.get("/admin/results"); st != 200 || !strings.Contains(page, "Waiting on marks") || strings.Contains(page, "Convene jury") {
		t.Fatalf("board before: %d", st)
	}
	approvedSheet(t, m)
	_, cs := m.dean.Do("GET", "/v1/cohorts?semesterId="+m.semester, nil)
	row := cs["items"].([]any)[0].(map[string]any)
	key := row["programmeId"].(string) + ".300"
	_, page, _ := dean.get("/admin/results")
	if !strings.Contains(page, "Ready to convene") || !strings.Contains(page, "convene="+key) || !strings.Contains(page, "1 of 1 sheets approved") {
		t.Fatal("board ready")
	}
	if _, page, _ := dean.get("/admin/results?semester=" + m.semester + "&convene=" + key); !strings.Contains(page, "Set up jury session") {
		t.Fatal("convene drawer")
	}

	// Find staff, then convene: a president is required among the members.
	form := url.Values{"semester": {m.semester}, "programme": {row["programmeId"].(string)}, "faculty": {row["facultyId"].(string)},
		"level": {"300"}, "endsOn": {time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)}}
	search := url.Values{}
	for k, v := range form {
		search[k] = v
	}
	search.Set("q", "ST-J")
	search.Set("do", "search")
	if st, page, _ := dean.post("/admin/results/convene", search); st != 200 || !strings.Contains(page, "ST-J1") || !strings.Contains(page, "ST-J2") {
		t.Fatalf("search: %d", st)
	}
	form["member"] = []string{user("lect"), user("hod")}
	if st, page, _ := dean.post("/admin/results/convene", form); st != 422 || !strings.Contains(page, "Choose a president among the members") {
		t.Fatalf("no president: %d", st)
	}
	form.Set("president", user("lect"))
	st, _, to := dean.post("/admin/results/convene", form)
	if st != 303 || !strings.HasPrefix(to, "/admin/results/") || !strings.HasSuffix(to, "done=convened") {
		t.Fatalf("convene: %d %s", st, to)
	}
	delib := strings.TrimSuffix(to, "?done=convened")
	id := strings.TrimPrefix(delib, "/admin/results/")

	// The sheet: the president signs; s2 is borderline and resits.
	_, page, _ = lect.get(delib)
	if !strings.Contains(page, "Sign the minutes") || !strings.Contains(page, "Near the pass mark") || !strings.Contains(page, "Resit") {
		t.Fatal("deliberation sheet")
	}
	if _, page, _ := lect.get(delib + "?decide=" + s2); !strings.Contains(page, "Record decision") {
		t.Fatal("decide drawer")
	}
	if st, page, _ := hod.post(delib+"/decide", url.Values{"student": {s2}, "outcome": {"pass"}}); st != 422 || !strings.Contains(page, "Say why the jury departs from the proposal") {
		t.Fatalf("no reason: %d", st)
	}
	if st, _, to := hod.post(delib+"/decide", url.Values{"student": {s2}, "outcome": {"pass"}, "reason": {"Condoned"}}); st != 303 || !strings.HasSuffix(to, "done=decided") {
		t.Fatalf("decide: %d %s", st, to)
	}
	if _, page, _ := hod.get(delib); !strings.Contains(page, "Jury&#39;s decision · proposal: Resit") || strings.Contains(page, "Sign the minutes") {
		t.Fatal("after deciding: the jury's decision, and only the president signs")
	}

	// Sign, then the Registrar publishes.
	_, d := m.lect.Do("GET", "/v1/deliberations/"+id, nil)
	if st, _, to := lect.post(delib+"/sign", url.Values{"version": {strconv.Itoa(ver(d))}, "minutes": {"Sat today"}}); st != 303 || !strings.HasSuffix(to, "done=signed") {
		t.Fatalf("sign: %d %s", st, to)
	}
	if _, page, _ := dean.get(delib); strings.Contains(page, "Publish results") || !strings.Contains(page, "wait on the Registrar") {
		t.Fatal("dean after signing")
	}
	_, page, _ = regr.get(delib + "?publish=1")
	if !strings.Contains(page, "Publish results to 3 students?") {
		t.Fatal("publish dialog")
	}
	_, d = m.regr.Do("GET", "/v1/deliberations/"+id, nil)
	if st, _, to := regr.post(delib+"/publish", url.Values{"version": {strconv.Itoa(ver(d))}}); st != 303 || !strings.HasSuffix(to, "done=published") {
		t.Fatalf("publish: %d %s", st, to)
	}
	if _, page, _ := regr.get(delib); !strings.Contains(page, "Students were told their results are out") {
		t.Fatal("published")
	}
	if _, page, _ := dean.get("/admin/results"); !strings.Contains(page, "Published") {
		t.Fatal("board after")
	}
}
