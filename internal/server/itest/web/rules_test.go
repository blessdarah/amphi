//go:build integration

package web

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Academics → Academic rules (A-08, Paper P1-08) at a live throwaway school: the empty state,
// a draft from the LMD defaults, editing the grade scale (a gap is caught, the live preview
// grades a mark), submitting, the Vice-Chancellor's approval, the rules in force as others
// see them, and the history.
func TestWebAcademicRules(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor"})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error { // live before the first request (tenant cache)
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc, bursar := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "vc"), webSession(t, a, slug, "bursar")

	// Nothing yet: the registrar is offered the LMD defaults; the bursar only reads.
	st, page, _ := registrar.get("/admin/rules")
	if st != 200 || !strings.Contains(page, "Use LMD defaults") || !strings.Contains(page, "Start from scratch") {
		t.Fatalf("empty state: %d", st)
	}
	if _, page, _ := bursar.get("/admin/rules"); strings.Contains(page, "Use LMD defaults") || !strings.Contains(page, "The Registrar sets the academic rules") {
		t.Fatal("bursar is offered to set the rules")
	}
	_, page, _ = registrar.get("/admin/rules?defaults=1")
	year := regexp.MustCompile(`<option value="(\d{4})" selected`).FindStringSubmatch(page)
	if year == nil {
		t.Fatalf("defaults dialog: no year")
	}

	// Apply as a draft: the version page, with every section and its Edit link.
	st, _, to := registrar.post("/admin/rules", url.Values{"start": {"defaults"}, "year": {year[1]}, "send": {"0"}})
	if st != 303 || !strings.HasPrefix(to, "/admin/rules/") {
		t.Fatalf("create: %d %s", st, to)
	}
	id := strings.TrimSuffix(strings.TrimPrefix(to, "/admin/rules/"), "?done=created")
	st, page, _ = registrar.get(to)
	if st != 200 || !strings.Contains(page, "created from LMD defaults") || !strings.Contains(page, "/sections/grade_scale") ||
		!strings.Contains(page, "Semester GPA ≥ 2.00, max 2 courses") {
		t.Fatalf("draft page: %d", st)
	}
	// The overview opens the first change while nothing is in force.
	if st, _, to := registrar.get("/admin/rules"); st != 303 || to != "/admin/rules/"+id {
		t.Fatalf("overview with a first draft: %d %s", st, to)
	}

	// The grade scale editor: C+ from 56 leaves 55 in no grade; the check says so.
	_, page, _ = registrar.get("/admin/rules/" + id + "/sections/grade_scale")
	form := url.Values{"version": {"1"}, "rounding": {"half_up"}}
	grades := [][]string{{"A", "80", "100", "4"}, {"B+", "70", "79", "3.5"}, {"B", "60", "69", "3"}, {"C+", "56", "59", "2.5"},
		{"C", "50", "54", "2"}, {"D+", "45", "49", "1.5"}, {"D", "40", "44", "1"}, {"F", "0", "39", "0"}}
	for i, g := range grades {
		k := "g" + string(rune('0'+i)) + "."
		form.Set(k+"letter", g[0])
		form.Set(k+"min", g[1])
		form.Set(k+"max", g[2])
		form.Set(k+"point", g[3])
		form.Set(k+"en", "x")
		form.Set(k+"fr", "x")
	}
	if !strings.Contains(page, `name="g9.letter"`) {
		t.Fatal("no blank rows to add grades")
	}
	if st, _, to := registrar.post("/admin/rules/"+id+"/sections/grade_scale", form); st != 303 || !strings.HasSuffix(to, "?done=saved") {
		t.Fatalf("save scale: %d %s", st, to)
	}
	_, page, _ = registrar.get("/admin/rules/" + id + "/sections/grade_scale?mark=54.5")
	if !strings.Contains(page, "Gap: mark 55 is not in any grade.") || !strings.Contains(page, "55 is not in any grade range") {
		t.Fatal("gap not shown")
	}
	// Not a number: the form comes back with the field marked.
	bad := url.Values{"version": {"2"}, "ca": {"thirty"}, "exam": {"70"}}
	if st, page, _ := registrar.post("/admin/rules/"+id+"/sections/weights", bad); st != 422 || !strings.Contains(page, "A whole number") {
		t.Fatalf("bad weights: %d", st)
	}
	form.Set("version", "2")
	form.Set("g3.min", "55")
	registrar.post("/admin/rules/"+id+"/sections/grade_scale", form)
	_, page, _ = registrar.get("/admin/rules/" + id + "/sections/grade_scale?mark=54.5")
	if !strings.Contains(page, "55 is C+ (2.5, x). Passed.") || !strings.Contains(page, "Nothing stops this draft being submitted.") {
		t.Fatal("fixed scale: preview or checks")
	}

	// Submit needs a reason once live; then the VC approves.
	if st, page, _ := registrar.post("/admin/rules/"+id+"/submit", url.Values{"version": {"3"}, "year": {year[1]}}); st != 422 ||
		!strings.Contains(page, "Say why: the Vice-Chancellor sees it.") {
		t.Fatalf("submit without reason: %d", st)
	}
	if st, _, to := registrar.post("/admin/rules/"+id+"/submit", url.Values{"version": {"3"}, "year": {year[1]}, "reason": {"Senate 2026/14"}}); st != 303 ||
		!strings.HasSuffix(to, "?done=submitted") {
		t.Fatalf("submit: %d %s", st, to)
	}
	_, page, _ = vc.get("/admin/rules/" + id)
	if !strings.Contains(page, "Waiting for the Vice-Chancellor") || !strings.Contains(page, "Reason: Senate 2026/14") || !strings.Contains(page, "/approve") {
		t.Fatal("pending page for the VC")
	}
	if st, page, _ := vc.post("/admin/rules/"+id+"/reject", url.Values{"version": {"4"}}); st != 422 || !strings.Contains(page, "Say why it is rejected.") {
		t.Fatalf("reject without reason: %d", st)
	}
	if st, _, to := vc.post("/admin/rules/"+id+"/approve", url.Values{"version": {"4"}}); st != 303 || !strings.HasSuffix(to, "?done=approved") {
		t.Fatalf("approve: %d %s", st, to)
	}

	// In force: the overview shows v1 and its sections; the bursar reads it, view only.
	_, page, _ = bursar.get("/admin/rules")
	if !strings.Contains(page, "Rules v1") || !strings.Contains(page, "View only") || !strings.Contains(page, "CA 30%") || strings.Contains(page, "Start a change") {
		t.Fatal("bursar's overview")
	}
	if _, page, _ := registrar.get("/admin/rules"); !strings.Contains(page, "Start a change") {
		t.Fatal("registrar can't start a change")
	}
	if _, page, _ := registrar.get("/admin/rules/history"); !strings.Contains(page, "All sections") || !strings.Contains(page, "v1") {
		t.Fatal("history")
	}
	// The Academics panel links the page.
	if _, page, _ := bursar.get("/admin/structure"); !strings.Contains(page, `href="/admin/rules"`) {
		t.Fatal("no Academic rules in the panel")
	}
}
