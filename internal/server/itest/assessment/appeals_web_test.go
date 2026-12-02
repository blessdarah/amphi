//go:build integration

package assessment

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"unisys/internal/server/servertest"
)

// The appeals pages (Paper P5-21): the Registry files s2's appeal (search, pick, a reason is
// required) and sends it; the Dean can't pick the lecturer as second marker and asks the HOD;
// the HOD marks blind; the Dean changes the grade; the grade change log has it.
func TestWebAppeals(t *testing.T) {
	m, a := newMarksSchool(t, false)
	publishedResults(t, a, m)
	regr, dean, hod := webSession(t, a, m.slug, "registrar"), webSession(t, a, m.slug, "dean"), webSession(t, a, m.slug, "hod")
	s2 := m.students[1]
	user := func(l string) string { return servertest.SeedID(m.slug, "user:"+l).String() }

	if st, page, _ := regr.get("/admin/appeals"); st != 200 || !strings.Contains(page, "No appeal in progress") {
		t.Fatalf("empty queue: %d", st)
	}
	if st, page, _ := regr.post("/admin/appeals/new", url.Values{"q": {"25SC0002"}, "do": {"search"}}); st != 200 || !strings.Contains(page, `value="`+s2+`|`) {
		t.Fatalf("search: %d", st)
	}
	_, page, _ := regr.post("/admin/appeals/new", url.Values{"pick": {s2 + "|stu2 Test"}})
	if !strings.Contains(page, "CSC301 · 48 · D+") || !strings.Contains(page, `name="offering" value="`+m.offering+`"`) {
		t.Fatal("picked: the course to appeal")
	}
	form := url.Values{"student": {s2}, "name": {"stu2 Test"}, "offering": {m.offering}}
	if st, page, _ := regr.post("/admin/appeals/new", form); st != 422 || !strings.Contains(page, "Write the student&#39;s reason for appealing") {
		t.Fatalf("no reason: %d", st)
	}
	form.Set("reason", "Q4 continues on the extra sheet")
	st, _, to := regr.post("/admin/appeals/new", form)
	if st != 303 || !strings.HasPrefix(to, "/admin/appeals/") || !strings.HasSuffix(to, "?done=filed") {
		t.Fatalf("file: %d %s", st, to)
	}
	path := strings.TrimSuffix(to, "?done=filed")
	id := strings.TrimPrefix(path, "/admin/appeals/")
	version := func() string {
		_, b := m.regr.Do("GET", "/v1/appeals/"+id, nil)
		return strconv.Itoa(ver(b))
	}
	if _, page, _ := regr.get(to); !strings.Contains(page, "Appeal filed") || !strings.Contains(page, "Send to Dean") {
		t.Fatal("filed page")
	}
	if st, _, to := regr.post(path+"/send", url.Values{"version": {version()}}); st != 303 || !strings.HasSuffix(to, "done=sent") {
		t.Fatalf("send: %d %s", st, to)
	}

	// The Dean asks a second marker: not the lecturer.
	if _, page, _ := dean.get(path + "?dialog=assign"); !strings.Contains(page, "Assign a second marker") {
		t.Fatal("assign dialog")
	}
	if st, page, _ := dean.post(path+"/assign", url.Values{"version": {version()}, "q": {"ST-J"}, "do": {"search"}}); st != 200 || !strings.Contains(page, "ST-J2") {
		t.Fatalf("find staff: %d", st)
	}
	assign := url.Values{"version": {version()}, "marker": {user("lect")}, "markBy": {"2099-01-01"}, "blind": {"on"}}
	if st, page, _ := dean.post(path+"/assign", assign); st != 422 || !strings.Contains(page, "You marked this course") {
		t.Fatalf("lecturer as marker: %d", st)
	}
	assign.Set("marker", user("hod"))
	if st, _, to := dean.post(path+"/assign", assign); st != 303 || !strings.HasSuffix(to, "done=assigned") {
		t.Fatalf("assign: %d %s", st, to)
	}

	// The HOD marks blind.
	_, page, _ = hod.get(path)
	if !strings.Contains(page, "Blind marking") || strings.Contains(page, "stu2 Test") || strings.Contains(page, "Q4 continues") || strings.Contains(page, "48 · D+") {
		t.Fatal("blind marker's page")
	}
	if st, _, to := hod.post(path+"/mark", url.Values{"version": {version()}, "exam": {"41"}}); st != 303 || !strings.HasSuffix(to, "done=marked") {
		t.Fatalf("mark: %d %s", st, to)
	}

	// The Dean changes the grade; the log has it.
	if _, page, _ := dean.get(path); !strings.Contains(page, "Course mark with the second exam") || !strings.Contains(page, `value="56"`) {
		t.Fatal("dean's decision form")
	}
	if st, page, _ := dean.post(path+"/decide", url.Values{"version": {version()}, "choice": {"change"}, "total": {"56"}}); st != 422 ||
		!strings.Contains(page, "A reason is required") {
		t.Fatalf("change without reason: %d", st)
	}
	if st, _, to := dean.post(path+"/decide", url.Values{"version": {version()}, "choice": {"change"}, "total": {"56"}, "reason": {"Q4 marked"}}); st != 303 ||
		!strings.HasSuffix(to, "done=changed") {
		t.Fatalf("change: %d %s", st, to)
	}
	if _, page, _ := dean.get("/admin/appeals/changes?semester=" + m.semester); !strings.Contains(page, "Appeal · changed") || !strings.Contains(page, "Q4 marked") {
		t.Fatal("grade change log")
	}
	if _, page, _ := regr.get("/admin/appeals?queue=decided"); !strings.Contains(page, "Grade changed") {
		t.Fatal("decided queue")
	}
}

// The resit sheet pages: the lecturer opens CSC301's sheet from the resit list (they don't read
// the faculty's results), a mark out of range is refused, they send it; the HOD can't return it
// without a comment, then approves it. s2's issued transcript is then due a free reissue.
func TestWebResitSheets(t *testing.T) {
	m, a := newMarksSchool(t, false)
	publishedResults(t, a, m)
	lect, hod, regr := webSession(t, a, m.slug, "lect"), webSession(t, a, m.slug, "hod"), webSession(t, a, m.slug, "registrar")
	s2 := m.students[1]

	_, r := m.regr.Do("POST", "/v1/document-requests", map[string]any{"studentId": s2, "kind": "transcript", "copies": 1, "language": "en"})
	_, r = m.regr.Do("POST", "/v1/document-requests/"+r["id"].(string)+"/issue", map[string]any{"version": ver(r)})
	reqPath := "/admin/transcripts/" + r["id"].(string)

	if st, page, _ := lect.get("/admin/resits?semester=" + m.semester); st != 200 || !strings.Contains(page, "Open sheet") {
		t.Fatalf("lecturer's resit list: %d", st)
	}
	st, _, to := lect.post("/admin/resits/sheets/open", url.Values{"semester": {m.semester}, "offering": {m.offering}})
	if st != 303 || !strings.HasPrefix(to, "/admin/resits/sheets/") {
		t.Fatalf("open: %d %s", st, to)
	}
	path := strings.TrimSuffix(to, "?done=opened")
	_, page, _ := lect.get(to)
	if !strings.Contains(page, "Resit sheet opened") || !strings.Contains(page, "The system records at most C (50)") {
		t.Fatal("sheet page")
	}
	_, sh := m.lect.Do("GET", "/v1/resit-sheets/"+strings.TrimPrefix(path, "/admin/resits/sheets/"), nil)
	over, mark := "101", "78"
	if sh["mode"] == "replace_exam" {
		over, mark = "71", "65"
	}
	// Someone saved a mark after this page was opened (blank then): saving the old page is refused
	// for that row and shows the newer mark; an untouched row is never sent (review on PR #5).
	m.lect.Do("POST", "/v1/resit-sheets/"+sh["id"].(string)+"/marks", map[string]any{"entries": []any{map[string]any{"studentId": s2, "mark": "40"}}})
	if st, page, _ := lect.post(path+"/marks", url.Values{"m." + s2: {"45"}, "o." + s2: {""}, "do": {"save"}}); st != 422 ||
		!strings.Contains(page, "Changed by someone else since you opened the sheet: it is now 40") {
		t.Fatalf("stale save: %d", st)
	}
	if st, _, _ := lect.post(path+"/marks", url.Values{"m." + s2: {""}, "o." + s2: {""}, "do": {"save"}}); st != 303 {
		t.Fatalf("untouched row: %d", st)
	}
	if _, b := m.lect.Do("GET", "/v1/resit-sheets/"+sh["id"].(string), nil); b["lines"].([]any)[0].(map[string]any)["mark"] != "40" {
		t.Fatalf("the untouched row kept the newer mark: %v", b["lines"])
	}
	if st, page, _ := lect.post(path+"/marks", url.Values{"m." + s2: {over}, "o." + s2: {"40"}, "do": {"save"}}); st != 422 || !strings.Contains(page, "or ABS") {
		t.Fatalf("out of range: %d", st)
	}
	if st, _, to := lect.post(path+"/marks", url.Values{"m." + s2: {mark}, "do": {"submit"}}); st != 303 || !strings.HasSuffix(to, "done=submitted") {
		t.Fatalf("submit: %d %s", st, to)
	}
	_, page, _ = hod.get(path)
	if !strings.Contains(page, "Capped") || !strings.Contains(page, "Approve") {
		t.Fatal("HOD's view")
	}
	_, sh = m.hod.Do("GET", "/v1/resit-sheets/"+sh["id"].(string), nil)
	if st, page, _ := hod.post(path+"/return", url.Values{"version": {strconv.Itoa(ver(sh))}}); st != 422 || !strings.Contains(page, "Say what to fix") {
		t.Fatalf("return without comment: %d", st)
	}
	if st, _, to := hod.post(path+"/approve", url.Values{"version": {strconv.Itoa(ver(sh))}}); st != 303 || !strings.HasSuffix(to, "done=approved") {
		t.Fatalf("approve: %d %s", st, to)
	}

	deliverGradeChanges(t, a, m.slug)
	if _, page, _ := regr.get(reqPath); !strings.Contains(page, "A grade on this transcript changed") || !strings.Contains(page, "Superseded") {
		t.Fatal("transcript after the resit")
	}
	if _, page, _ := regr.get("/admin/transcripts"); !strings.Contains(page, "Reissue due") {
		t.Fatal("queue: the free reissue")
	}
}
