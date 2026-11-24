//go:build integration

package web

import (
	"net/url"
	"strings"
	"testing"
)

// Academics → Course bank and Programmes (P1-06, P1-07) at uba, a live school: the HOD of
// Computer Science adds courses and a programme, the Dean approves the programme, the HOD
// builds its first curriculum in the browser (the checks stop submission until both semesters
// have courses), submits it, and it goes up the chain: Vice-Dean, Dean, DVC teaching. A second
// version is returned with comments. The bursar reads everything and changes nothing.
func TestWebCourseBankAndCurricula(t *testing.T) {
	a := integrationApp(t)
	hod, vdp, dean := webSession(t, a, "uba", "hod_csc"), webSession(t, a, "uba", "vdp_sc"), webSession(t, a, "uba", "dean_sc")
	dvc, bursar := webSession(t, a, "uba", "dvc_teaching"), webSession(t, a, "uba", "bursar")
	csc := seedID("uba", "dept:CSC").String()

	get := func(b browser, path string, want ...string) string {
		t.Helper()
		st, body, _ := b.get(path)
		if st != 200 {
			t.Fatalf("%s: %d", path, st)
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q", path, w)
			}
		}
		return body
	}
	post := func(b browser, path string, form url.Values, wantTo string) string {
		t.Helper()
		st, body, to := b.post(path, form)
		if st != 303 || !strings.Contains(to, wantTo) {
			t.Fatalf("%s: %d %s %s", path, st, to, snippet(body))
		}
		return to
	}
	idOf := func(to, prefix string) string {
		s := strings.TrimPrefix(to, prefix)
		return s[:36]
	}

	// ---- the course bank ----
	prefix := letters(3)
	course := func(n, title string) string {
		to := post(hod, "/admin/courses", url.Values{"code": {prefix + n}, "dept": {csc}, "title_en": {title}, "title_fr": {title + " (FR)"},
			"credits": {"6"}, "lecture": {"30"}, "tutorial": {"15"}, "practical": {"0"}, "ca": {"30"}, "exam": {"70"}, "language": {"en"}},
			"?done=created")
		return idOf(to, "/admin/courses/")
	}
	c1, c2 := course("901", "Algorithms Lab"), course("902", "Systems Lab")
	get(hod, "/admin/courses?q="+prefix, "Course bank", "New course", prefix+" 901", "Algorithms Lab", "2 courses")
	get(hod, "/admin/courses/"+c1, "Algorithms Lab", "Key facts", "30 lecture · 15 tutorial · 0 lab",
		"Continuous assessment 30% · Exam 70%", "No curriculum uses this course yet.", "?edit=1", "?retire=1", "?delete=1")

	// a taken code comes back on its field, with what was typed
	st, body, _ := hod.post("/admin/courses", url.Values{"code": {prefix + "901"}, "dept": {csc}, "title_en": {"Again"}, "title_fr": {"Encore"},
		"credits": {"6"}, "ca": {"30"}, "exam": {"70"}, "language": {"en"}})
	if st != 422 || !strings.Contains(body, `value="Again"`) || !strings.Contains(body, `id="code-error"`) {
		t.Fatalf("taken code: %d", st)
	}
	// and the weighting must make 100
	st, body, _ = hod.post("/admin/courses/"+c2+"/edit", url.Values{"version": {"1"}, "title_en": {"Systems Lab"}, "title_fr": {"Labo systèmes"},
		"credits": {"6"}, "ca": {"50"}, "exam": {"60"}, "language": {"en"}})
	if st != 422 || !strings.Contains(body, "add up to 100") {
		t.Fatalf("bad weighting: %d", st)
	}
	to := post(hod, "/admin/courses/"+c2+"/edit", url.Values{"version": {"1"}, "title_en": {"Systems Lab"}, "title_fr": {"Labo systèmes"},
		"credits": {"6"}, "ca": {"40"}, "exam": {"60"}, "language": {"bilingual"}}, "?done=saved")
	get(hod, to, "Changes saved.", "Labo systèmes", "Exam 60%", "Bilingual")

	// the bursar reads the bank but can't add or change a course
	body = get(bursar, "/admin/courses?q="+prefix, "Algorithms Lab")
	if strings.Contains(body, "New course") {
		t.Error("bursar: offered New course")
	}
	if body = get(bursar, "/admin/courses/"+c1); strings.Contains(body, "?edit=1") || strings.Contains(body, "?retire=1") {
		t.Error("bursar: offered Edit or Retire")
	}
	if st, _, _ := bursar.post("/admin/courses/"+c1+"/retire", url.Values{"version": {"1"}, "reason": {"no"}}); st != 403 {
		t.Errorf("bursar retire: %d", st)
	}

	// ---- a programme, approved by the Dean ----
	code := "CERT-" + letters(4)
	to = post(hod, "/admin/programmes", url.Values{"dept": {csc}, "code": {code}, "name_en": {"Certificate in Labs"}, "name_fr": {"Certificat labos"},
		"qual_en": {"Certificate"}, "qual_fr": {"Certificat"}, "cycle": {"licence"}, "mode": {"full_time"}, "levels": {"1"}, "credits": {"12"},
		"max_sem": {"6"}}, "?done=created")
	pid := idOf(to, "/admin/programmes/")
	page := "/admin/programmes/" + pid
	body = get(hod, page, "Certificate in Labs", code, "Draft", "1 year · 2 semesters", "?edit=1")
	if strings.Contains(body, "do=activate") {
		t.Error("HOD: offered Approve programme")
	}
	get(dean, page, "do=activate")
	post(dean, page+"/activate", url.Values{"version": {"1"}}, "?done=activate")
	get(hod, "/admin/programmes?q="+code, "Certificate in Labs", "Build curriculum")

	// ---- the first curriculum, built in the page ----
	get(hod, page+"?tab=curriculum", "No curriculum yet", "newv=1")
	to = post(hod, page+"/curricula", url.Values{"year": {"2027"}, "copy": {""}, "notes": {"First intake"}}, "done=created")
	cv := to[strings.Index(to, "cv=")+3:][:36]
	tab := page + "?tab=curriculum&cv=" + cv
	get(hod, to, "Version started.")
	body = get(hod, tab, "v1", "Level 100", "Semester 1", "Semester 2", "Fix 3 issues before you submit",
		"has no courses", "add=1-1", "First intake")
	if strings.Contains(body, "submit=1") {
		t.Error("submit offered while the checks fail")
	}
	get(hod, tab+"&add=1-1&cq="+prefix, "Add courses", "Algorithms Lab", "Systems Lab", "Add as")
	post(hod, "/admin/curricula/"+cv+"/add", url.Values{"version": {"1"}, "level": {"1"}, "semester": {"1"}, "kind": {"core"}, "course": {c1}}, "done=added")
	// the version moved on: a stale form is refused, not saved over
	st, body, _ = hod.post("/admin/curricula/"+cv+"/add", url.Values{"version": {"1"}, "level": {"1"}, "semester": {"2"}, "kind": {"core"}, "course": {c2}})
	if st != 422 || !strings.Contains(body, "changed this version") {
		t.Fatalf("stale add: %d", st)
	}
	post(hod, "/admin/curricula/"+cv+"/add", url.Values{"version": {"2"}, "level": {"1"}, "semester": {"2"}, "kind": {"core"}, "course": {c2}}, "done=added")
	body = get(hod, tab, "Algorithms Lab", "Systems Lab", "12 / 12", "submit=1")
	if strings.Contains(body, "before you submit") {
		t.Error("problems still shown with both semesters full")
	}
	get(hod, "/admin/courses/"+c1, "Used in 1 programme", "Certificate in Labs", "Level 100 · Semester 1 · Core")

	// ---- up the chain ----
	if body = get(vdp, tab); strings.Contains(body, "decide=approve") {
		t.Error("Vice-Dean offered a decision on a draft")
	}
	get(hod, post(hod, "/admin/curricula/"+cv+"/submit", url.Values{"version": {"3"}}, "done=submit"), "Submitted for approval.")
	body = get(hod, tab, "With the Vice-Dean")
	if strings.Contains(body, "decide=") || strings.Contains(body, "/remove") {
		t.Error("HOD: offered a decision or edits on their own submission")
	}
	get(vdp, "/admin/programmes", "for your decision")
	get(vdp, tab, "Forward to the Dean", "decide=return")
	post(vdp, "/admin/curricula/"+cv+"/approve", url.Values{"version": {"4"}}, "done=approve")
	get(dean, tab+"&decide=approve", "Approve and send to Senate", "faculty board minute")
	post(dean, "/admin/curricula/"+cv+"/approve", url.Values{"version": {"5"}, "reference": {"FB-2026-11"}}, "done=approve")
	post(dvc, "/admin/curricula/"+cv+"/approve", url.Values{"version": {"6"}, "reference": {"SEN-12"}}, "done=approve")
	get(hod, page+"?tab=approvals&cv="+cv, "Approval route", "Vice-Dean for programmes", "Dean · faculty board", "DVC teaching · Senate",
		"Reference FB-2026-11", "Reference SEN-12")
	get(hod, tab, "Approved for a later intake")
	if body = get(hod, "/admin/courses/"+c1); strings.Contains(body, "?delete=1") {
		t.Error("a course in an approved curriculum offers Delete")
	}

	// ---- a second version, returned with comments ----
	to = post(hod, page+"/curricula", url.Values{"year": {"2028"}, "copy": {cv}}, "done=created")
	cv2 := to[strings.Index(to, "cv=")+3:][:36]
	tab2 := page + "?tab=curriculum&cv=" + cv2
	get(hod, tab2+"&view=changes", "Nothing changed", "Compared with v1")
	post(hod, "/admin/curricula/"+cv2+"/submit", url.Values{"version": {"1"}}, "done=submit")
	st, body, _ = vdp.post("/admin/curricula/"+cv2+"/return", url.Values{"version": {"2"}})
	if st != 422 || !strings.Contains(body, "Say what needs to change") {
		t.Fatalf("return without a comment: %d", st)
	}
	post(vdp, "/admin/curricula/"+cv2+"/return", url.Values{"version": {"2"}, "comment": {"Add an elective group."}}, "done=return")
	get(hod, tab2, "Returned by the Vice-Dean for programmes", "Add an elective group.", "/remove")

	// History: the programme and its versions, with who did what
	get(hod, page+"?tab=history", "Created the programme", "Approved the programme", "Submitted curriculum v1 · 2027/28",
		"Approved curriculum v1 · 2027/28", "Returned curriculum v2 · 2028/29")
	get(bursar, page+"?tab=history", "This is outside your scope")
	if body = get(bursar, tab2); strings.Contains(body, "/remove") || strings.Contains(body, "decide=") {
		t.Error("bursar: offered edits or decisions")
	}
}

func snippet(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}
