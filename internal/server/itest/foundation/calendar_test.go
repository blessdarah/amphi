//go:build integration

package foundation

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

func date(t time.Time) string { return t.Format(time.DateOnly) }

func windowByType(y map[string]any, typ string, faculty bool) map[string]any {
	for _, w := range y["windows"].([]any) {
		m := w.(map[string]any)
		if _, has := m["facultyId"]; m["type"] == typ && has == faculty {
			return m
		}
	}
	return nil
}

// M01 C: a whole calendar's life in a throwaway school, dates relative to today so the test
// doesn't rot. Draft → semesters, windows, closures → publish → extend an open window.
func TestAcademicCalendar(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	daa, registrar, bursar := as(t, a, slug, "daa"), as(t, a, slug, "registrar"), as(t, a, slug, "bursar")
	today := time.Now().UTC().Truncate(24 * time.Hour)
	start, end := today.AddDate(0, 0, -60), today.AddDate(0, 0, 270)
	code := fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100)
	newYear := map[string]any{"code": code, "startsOn": date(start), "endsOn": date(end)}

	// Only the Director of Academic Affairs manages the calendar.
	if st, b := registrar.Do("POST", "/v1/academic-years", newYear); st != 403 {
		t.Fatalf("registrar create: %d %v", st, b)
	}
	if st, b := daa.Do("POST", "/v1/academic-years", map[string]any{"code": "2026/28", "startsOn": date(start), "endsOn": date(end)}); st != 422 {
		t.Fatalf("bad code: %d %v", st, b)
	}
	st, y := daa.Do("POST", "/v1/academic-years", newYear)
	if st != 201 || y["status"] != "draft" || y["version"] != 1.0 {
		t.Fatalf("create: %d %v", st, y)
	}
	id := y["id"].(string)
	path := "/v1/academic-years/" + id
	if st, b := daa.Do("POST", "/v1/academic-years", newYear); st != 409 || b["code"] != "calendar.code_taken" {
		t.Fatalf("duplicate: %d %v", st, b)
	}

	// Drafts are invisible to everyone else.
	if st, _ := bursar.Do("GET", path, nil); st != 404 {
		t.Fatalf("bursar sees the draft: %d", st)
	}
	if st, b := bursar.Do("GET", "/v1/academic-years", nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("bursar list: %d %v", st, b)
	}

	// Publishing needs a semester.
	if st, b := daa.Do("POST", path+"/publish", map[string]any{"version": y["version"]}); st != 409 || b["code"] != "calendar.no_semesters" {
		t.Fatalf("publish empty: %d %v", st, b)
	}
	sem := func(n int, from, to time.Time) map[string]any {
		return map[string]any{"version": y["version"], "number": n, "nameEn": fmt.Sprint("Semester ", n), "nameFr": fmt.Sprint("Semestre ", n),
			"startsOn": date(from), "endsOn": date(to)}
	}
	mid := today.AddDate(0, 0, 90)
	if st, b := daa.Do("POST", path+"/semesters", sem(1, start, mid.AddDate(0, 0, 1))); st != 200 {
		t.Fatalf("semester 1: %d %v", st, b)
	} else {
		y = b
	}
	if st, b := daa.Do("POST", path+"/semesters", sem(2, mid, end)); st != 409 || b["code"] != "calendar.overlap" {
		t.Fatalf("overlap: %d %v", st, b)
	}
	if st, b := daa.Do("POST", path+"/semesters", sem(2, mid.AddDate(0, 0, 2), end.AddDate(0, 0, 1))); st != 422 || b["code"] != "calendar.outside" {
		t.Fatalf("outside year: %d %v", st, b)
	}
	if st, b := daa.Do("POST", path+"/semesters", sem(2, mid.AddDate(0, 0, 2), end)); st != 200 {
		t.Fatalf("semester 2: %d %v", st, b)
	} else {
		y = b
	}
	s1 := y["semesters"].([]any)[0].(map[string]any)["id"]

	// Windows sit inside their semester, one per type.
	win := func(typ string, from, to time.Time) map[string]any {
		return map[string]any{"version": y["version"], "semesterId": s1, "type": typ, "startsOn": date(from), "endsOn": date(to)}
	}
	for _, w := range []map[string]any{
		win("course_registration", start, today.AddDate(0, 0, -10)),          // closed
		win("ca_entry", today.AddDate(0, 0, -5), today.AddDate(0, 0, 10)),    // open
		win("exam_period", today.AddDate(0, 0, 20), today.AddDate(0, 0, 40)), // scheduled
	} {
		w["version"] = y["version"]
		st, b := daa.Do("POST", path+"/windows", w)
		if st != 200 {
			t.Fatalf("window %v: %d %v", w["type"], st, b)
		}
		y = b
	}
	if st, b := daa.Do("POST", path+"/windows", win("ca_entry", today, today)); st != 409 || b["code"] != "calendar.window_exists" {
		t.Fatalf("second ca_entry: %d %v", st, b)
	}
	if st, b := daa.Do("POST", path+"/windows", win("resit_period", today, mid.AddDate(0, 0, 5))); st != 422 || b["code"] != "calendar.outside" {
		t.Fatalf("window past semester: %d %v", st, b)
	}
	if st, b := daa.Do("POST", path+"/closures", map[string]any{"version": y["version"], "kind": "public_holiday",
		"nameEn": "National Day", "nameFr": "Fête nationale", "startsOn": date(today.AddDate(0, 0, 30)), "endsOn": date(today.AddDate(0, 0, 30))}); st != 200 {
		t.Fatalf("closure: %d %v", st, b)
	} else {
		y = b
	}

	// Stale versions are refused.
	if st, b := daa.Do("POST", path+"/publish", map[string]any{"version": 1}); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale publish: %d %v", st, b)
	}
	st, y = daa.Do("POST", path+"/publish", map[string]any{"version": y["version"]})
	if st != 200 || y["status"] != "published" || y["publishedAt"] == nil {
		t.Fatalf("publish: %d %v", st, y)
	}
	states := map[string]string{}
	for _, w := range y["windows"].([]any) {
		m := w.(map[string]any)
		states[m["type"].(string)] = m["state"].(string)
	}
	if states["course_registration"] != "closed" || states["ca_entry"] != "open" || states["exam_period"] != "scheduled" {
		t.Fatalf("states: %v", states)
	}

	// Everyone sees it now; what's open today is a question anyone signed in can ask.
	if st, b := bursar.Do("GET", path, nil); st != 200 || len(b["closures"].([]any)) != 1 {
		t.Fatalf("bursar get: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/calendar/open-windows", nil); st != 200 || b["today"] != date(today) ||
		len(b["open"].([]any)) != 1 || b["open"].([]any)[0].(map[string]any)["type"] != "ca_entry" {
		t.Fatalf("open windows: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/calendar/open-windows?type=exam_period", nil); st != 200 || len(b["open"].([]any)) != 0 {
		t.Fatalf("exam not open: %d %v", st, b)
	}

	// A published year's structure is frozen; it can't be deleted or closed before it ends.
	if st, b := daa.Do("POST", path+"/semesters", sem(3, end, end)); st != 409 || b["code"] != "calendar.wrong_status" {
		t.Fatalf("semester after publish: %d %v", st, b)
	}
	if st, b := daa.Do("DELETE", fmt.Sprintf("%s?version=%v", path, y["version"]), nil); st != 409 || b["code"] != "calendar.wrong_status" {
		t.Fatalf("delete published: %d %v", st, b)
	}
	if st, b := daa.Do("POST", path+"/close", map[string]any{"version": y["version"]}); st != 409 || b["code"] != "calendar.year_not_over" {
		t.Fatalf("close early: %d %v", st, b)
	}

	// An open window: the start is fixed, extending it needs a reason, and it can't be removed.
	ca := windowByType(y, "ca_entry", false)
	wpath := path + "/windows/" + ca["id"].(string)
	newEnd := date(today.AddDate(0, 0, 17))
	if st, b := daa.Do("PATCH", wpath, map[string]any{"version": y["version"], "endsOn": newEnd}); st != 409 || b["code"] != "calendar.reason_required" {
		t.Fatalf("no reason: %d %v", st, b)
	}
	if st, b := daa.Do("PATCH", wpath, map[string]any{"version": y["version"], "startsOn": date(today), "reason": "x"}); st != 409 || b["code"] != "calendar.window_opened" {
		t.Fatalf("move start: %d %v", st, b)
	}
	if st, b := daa.Do("PATCH", wpath, map[string]any{"version": y["version"], "endsOn": date(today.AddDate(0, 0, -1)), "reason": "x"}); st != 422 {
		t.Fatalf("end in the past: %d %v", st, b)
	}
	if st, b := daa.Do("DELETE", fmt.Sprintf("%s?version=%v", wpath, y["version"]), nil); st != 409 || b["code"] != "calendar.window_opened" {
		t.Fatalf("remove open window: %d %v", st, b)
	}
	st, y = daa.Do("PATCH", wpath, map[string]any{"version": y["version"], "endsOn": newEnd, "reason": "Network outage"})
	if ca = windowByType(y, "ca_entry", false); st != 200 || ca["endsOn"] != newEnd || ca["originalEndsOn"] != date(today.AddDate(0, 0, 10)) {
		t.Fatalf("extend: %d %v", st, y)
	}
	// A scheduled window can still move freely, or go.
	ex := windowByType(y, "exam_period", false)
	if st, b := daa.Do("DELETE", fmt.Sprintf("%s/windows/%s?version=%v", path, ex["id"], y["version"]), nil); st != 200 || windowByType(b, "exam_period", false) != nil {
		t.Fatalf("remove scheduled: %d %v", st, b)
	}

	// The extension is audited with its reason and announced.
	var reason string
	var events int
	err := a.DB().ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select coalesce(reason, '') from audit_log where entity_id = $1 and action = 'calendar.window.update'`, id).Scan(&reason); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from outbox_events where type = 'foundation.CalendarWindowChanged.v1' and aggregate_id = $1`, id).Scan(&events)
	})
	if err != nil || reason != "Network outage" || events != 1 {
		t.Fatalf("audit %q, events %d: %v", reason, events, err)
	}
}

// Copying a year, a Dean's override and deleting drafts, at the seeded university on a draft
// far in the future (removed at the end), so the seeded 2026/27 calendar is untouched.
func TestAcademicCalendarCopyAndOverrides(t *testing.T) {
	a := integrationApp(t)
	daa, dean, student := as(t, a, "uba", "daa"), as(t, a, "uba", "dean_sc"), as(t, a, "uba", "student01")
	sc, fa := seedID("uba", "faculty:SC").String(), seedID("uba", "faculty:FA").String()
	seeded := seedID("uba", "year:2026/27").String()
	first := 2100 + rand.IntN(98)
	code := fmt.Sprintf("%d/%02d", first, (first+1)%100)

	// A copy of 2026/27 shifted to the new start: semesters, windows (the override too) and closures.
	st, y := daa.Do("POST", "/v1/academic-years", map[string]any{"code": code, "startsOn": fmt.Sprintf("%d-09-01", first), "copyFromYearId": seeded})
	if st != 201 {
		t.Fatalf("copy: %d %v", st, y)
	}
	path := "/v1/academic-years/" + y["id"].(string)
	t.Cleanup(func() {
		_, cur := daa.Do("GET", path, nil)
		daa.Do("DELETE", fmt.Sprintf("%s?version=%v", path, cur["version"]), nil)
	})
	if y["status"] != "draft" || y["endsOn"] != fmt.Sprintf("%d-07-31", first+1) || len(y["semesters"].([]any)) != 2 ||
		len(y["windows"].([]any)) != 10 || len(y["closures"].([]any)) != 3 {
		t.Fatalf("copied: %v", y)
	}
	if o := windowByType(y, "ca_entry", true); o == nil || o["facultyId"] != sc || o["startsOn"] != fmt.Sprintf("%d-11-02", first) {
		t.Fatalf("override copied: %v", o)
	}

	// The Dean manages their own faculty's windows only, never the institution's.
	s2 := y["semesters"].([]any)[1].(map[string]any)["id"]
	w := map[string]any{"version": y["version"], "semesterId": s2, "type": "ca_entry",
		"startsOn": fmt.Sprintf("%d-03-01", first+1), "endsOn": fmt.Sprintf("%d-03-31", first+1)}
	if st, b := dean.Do("POST", path+"/windows", w); st != 403 {
		t.Fatalf("dean institution window: %d %v", st, b)
	}
	other := clone(w)
	other["facultyId"] = fa
	if st, b := dean.Do("POST", path+"/windows", other); st != 403 {
		t.Fatalf("dean other faculty: %d %v", st, b)
	}
	own := clone(w)
	own["facultyId"] = sc
	if st, b := dean.Do("POST", path+"/windows", own); st != 200 || windowByType(b, "ca_entry", true) == nil {
		t.Fatalf("dean own faculty: %d %v", st, b)
	} else {
		y = b
	}
	unknown := clone(w)
	unknown["version"] = y["version"]
	unknown["facultyId"] = seedID("uba", "dept:CSC").String() // a department, not a faculty
	if st, b := daa.Do("POST", path+"/windows", unknown); st != 409 && st != 422 || b["code"] != "calendar.unknown_faculty" {
		t.Fatalf("department as faculty: %d %v", st, b)
	}
	if st, _ := student.Do("GET", path, nil); st != 404 {
		t.Fatalf("student sees a draft: %d", st)
	}

	// Editing the draft's header: semesters must still fit.
	if st, b := daa.Do("PATCH", path, map[string]any{"version": y["version"], "endsOn": fmt.Sprintf("%d-06-30", first+1)}); st != 422 || b["code"] != "calendar.outside" {
		t.Fatalf("shrink: %d %v", st, b)
	}
	// Removing a semester takes its windows with it.
	st, y = daa.Do("DELETE", fmt.Sprintf("%s/semesters/%s?version=%v", path, s2, y["version"]), nil)
	if st != 200 || len(y["semesters"].([]any)) != 1 || len(y["windows"].([]any)) != 7 {
		t.Fatalf("remove semester: %d %v", st, y)
	}
	if st, b := daa.Do("DELETE", fmt.Sprintf("%s?version=%v", path, y["version"]), nil); st != 204 {
		t.Fatalf("delete draft: %d %v", st, b)
	}
	if st, _ := daa.Do("GET", path, nil); st != 404 {
		t.Fatalf("after delete: %d", st)
	}
}
