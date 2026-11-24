//go:build integration

package foundation

import (
	"context"
	"reflect"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Academic rules (A-08, Paper P1-08) at a live throwaway school: the registrar drafts from the
// LMD defaults, the checks, the live preview, the Vice-Chancellor's approval, a change for next
// year (a change for this year is refused once rules are in force), rejection and withdrawal,
// a faculty override, what is in force, and who sees drafts.
func TestAcademicRulesOnceLive(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor"})
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error { // live before the first request (tenant cache)
		_, err := tx.Exec(ctx, `update tenants set status = 'active' where id = $1`, tid)
		return err
	})
	registrar, vc, bursar := as(t, a, slug, "registrar"), as(t, a, slug, "vc"), as(t, a, slug, "bursar")

	// A faculty for the override: a proposal once live, approved by the VC.
	_, fhs := registrar.Do("POST", "/v1/faculties", map[string]any{"code": "FHS", "nameEn": "Health Sciences", "nameFr": "Sciences de la santé"})
	if st, b := vc.Do("POST", "/v1/faculties/"+fhs["id"].(string)+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("faculty: %d %v", st, b)
	}
	fhsID := fhs["id"].(string)

	// Only the registrar starts a change.
	start := map[string]any{"fromYear": 2099, "start": "defaults"}
	for name, c := range map[string]caller{"bursar": bursar, "VC": vc} {
		if st, b := c.Do("POST", "/v1/academic-rules", start); st != 403 {
			t.Fatalf("%s create: %d %v", name, st, b)
		}
	}
	st, v := registrar.Do("POST", "/v1/academic-rules", start)
	if st != 201 || v["status"] != "draft" || v["origin"] != "defaults" || v["label"] != nil ||
		len(v["rules"].(map[string]any)["scale"].(map[string]any)["grades"].([]any)) != 8 {
		t.Fatalf("create: %d %v", st, v)
	}
	id := v["id"].(string)
	if st, b := registrar.Do("POST", "/v1/academic-rules", start); st != 409 || b["code"] != "rules.open_change" {
		t.Fatalf("second open change: %d %v", st, b)
	}
	// The defaults pass; nothing is in force yet, so the first rules may apply this year.
	st, ck := registrar.Do("GET", "/v1/academic-rules/"+id+"/checks", nil)
	if st != 200 || ck["ok"] != true {
		t.Fatalf("checks: %d %v", st, ck)
	}
	year := int(ck["earliestYear"].(float64))
	if st, v = registrar.Do("PATCH", "/v1/academic-rules/"+id, map[string]any{"version": 1, "fromYear": year}); st != 200 || v["version"] != 2.0 {
		t.Fatalf("year: %d %v", st, v)
	}

	// Drafts are the registrar's and the VC's: the bursar sees neither the draft nor it in the list.
	if st, b := bursar.Do("GET", "/v1/academic-rules/"+id, nil); st != 404 {
		t.Fatalf("bursar reads a draft: %d %v", st, b)
	}
	if st, b := bursar.Do("GET", "/v1/academic-rules", nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("bursar list: %d %v", st, b)
	}
	if st, b := vc.Do("GET", "/v1/academic-rules?status=draft", nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("vc list: %d %v", st, b)
	}

	// A gap in the scale can be saved, but not submitted.
	rules := v["rules"].(map[string]any)
	grades := rules["scale"].(map[string]any)["grades"].([]any)
	grades[3].(map[string]any)["min"] = 56 // C+ 56–59: 55 is in no grade
	st, v = registrar.Do("PUT", "/v1/academic-rules/"+id+"/rules", map[string]any{"version": 2, "rules": rules})
	if st != 200 {
		t.Fatalf("save gap: %d %v", st, v)
	}
	_, ck = registrar.Do("GET", "/v1/academic-rules/"+id+"/checks", nil)
	if p := ck["problems"].([]any); ck["ok"] != false || len(p) != 1 || p[0].(map[string]any)["code"] != "scale.gap" {
		t.Fatalf("gap checks: %v", ck)
	}
	if st, g := registrar.Do("GET", "/v1/academic-rules/"+id+"/grade?mark=54.5", nil); st != 200 || g["rounded"] != 55.0 || g["letter"] != nil {
		t.Fatalf("try in the gap: %d %v", st, g)
	}
	if st, b := registrar.Do("POST", "/v1/academic-rules/"+id+"/submit", map[string]any{"version": 3, "reason": "x"}); st != 409 || b["code"] != "rules.checks_failed" {
		t.Fatalf("submit with a gap: %d %v", st, b)
	}
	grades[3].(map[string]any)["min"] = 55
	if st, v = registrar.Do("PUT", "/v1/academic-rules/"+id+"/rules", map[string]any{"version": 3, "rules": rules}); st != 200 {
		t.Fatalf("fix gap: %d %v", st, v)
	}
	if st, g := registrar.Do("GET", "/v1/academic-rules/"+id+"/grade?mark=54.5", nil); st != 200 || g["letter"] != "C+" || g["outcome"] != "passed" {
		t.Fatalf("try: %d %v", st, g)
	}
	// A faculty can't override what is university-wide only.
	if st, b := registrar.Do("POST", "/v1/academic-rules", map[string]any{"facultyId": fhsID, "fromYear": year, "start": "defaults"}); st != 422 {
		t.Fatalf("faculty from defaults: %d %v", st, b)
	}

	// Submit with the reason; the registrar can't approve, the VC does.
	if st, b := registrar.Do("POST", "/v1/academic-rules/"+id+"/submit", map[string]any{"version": 4}); st != 422 {
		t.Fatalf("submit without a reason: %d %v", st, b)
	}
	st, v = registrar.Do("POST", "/v1/academic-rules/"+id+"/submit", map[string]any{"version": 4, "reason": "Senate resolution 2026/14"})
	if st != 200 || v["status"] != "pending" || v["proposedBy"] != seedID(slug, "user:registrar").String() {
		t.Fatalf("submit: %d %v", st, v)
	}
	if st, b := registrar.Do("POST", "/v1/academic-rules/"+id+"/approve", map[string]any{"version": 5}); st != 403 {
		t.Fatalf("registrar approves: %d %v", st, b)
	}
	st, v = vc.Do("POST", "/v1/academic-rules/"+id+"/approve", map[string]any{"version": 5, "comment": "Agreed"})
	if st != 200 || v["status"] != "approved" || v["label"] != "v1" || v["phase"] != "in_force" || v["decidedBy"] != seedID(slug, "user:vc").String() ||
		!reflect.DeepEqual(v["changes"], []any{"grade_scale", "weights", "pass", "standing", "resits"}) {
		t.Fatalf("approve: %d %v", st, v)
	}
	v1 := id

	// Now anyone signed in reads it, and what is in force.
	if st, b := bursar.Do("GET", "/v1/academic-rules/"+v1, nil); st != 200 {
		t.Fatalf("bursar reads v1: %d %v", st, b)
	}
	st, e := bursar.Do("GET", "/v1/academic-rules/effective", nil)
	if st != 200 || e["rules"].(map[string]any)["weights"].(map[string]any)["exam"] != 70.0 {
		t.Fatalf("effective: %d %v", st, e)
	}
	if s := e["sources"].(map[string]any)["grade_scale"].(map[string]any); s["label"] != "v1" || s["since"] != float64(year) {
		t.Fatalf("source: %v", s)
	}

	// A change for this year is refused once rules are in force; next year it goes.
	_, d := registrar.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": year, "start": "copy", "copyFrom": v1})
	r2 := d["rules"].(map[string]any)
	r2["scale"].(map[string]any)["rounding"] = "truncate"
	_, d = registrar.Do("PUT", "/v1/academic-rules/"+d["id"].(string)+"/rules", map[string]any{"version": 1, "rules": r2})
	id2 := d["id"].(string)
	if st, b := registrar.Do("POST", "/v1/academic-rules/"+id2+"/submit", map[string]any{"version": 2, "reason": "Truncate"}); st != 409 ||
		b["code"] != "rules.year_started" || b["params"].(map[string]any)["earliest"] != float64(year+1) {
		t.Fatalf("mid-year change: %d %v", st, b)
	}
	if st, d = registrar.Do("POST", "/v1/academic-rules/"+id2+"/submit", map[string]any{"version": 2, "reason": "Truncate", "fromYear": year + 1}); st != 200 || d["fromYear"] != float64(year+1) {
		t.Fatalf("submit for next year: %d %v", st, d)
	}
	// The VC rejects only with a reason; the registrar withdraws a pending change.
	if st, b := vc.Do("POST", "/v1/academic-rules/"+id2+"/reject", map[string]any{"version": 3}); st != 422 {
		t.Fatalf("reject without reason: %d %v", st, b)
	}
	if st, d = registrar.Do("POST", "/v1/academic-rules/"+id2+"/withdraw", map[string]any{"version": 3}); st != 200 || d["status"] != "draft" {
		t.Fatalf("withdraw: %d %v", st, d)
	}
	_, _ = registrar.Do("POST", "/v1/academic-rules/"+id2+"/submit", map[string]any{"version": 4, "reason": "Truncate"})
	if st, d = vc.Do("POST", "/v1/academic-rules/"+id2+"/reject", map[string]any{"version": 5, "comment": "Not this year"}); st != 200 || d["status"] != "rejected" || d["label"] != nil {
		t.Fatalf("reject: %d %v", st, d)
	}
	// A new draft from the rejected one, approved: v2, scheduled, changing only the scale.
	_, d = registrar.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": year + 1, "start": "copy", "copyFrom": id2})
	id3 := d["id"].(string)
	_, _ = registrar.Do("POST", "/v1/academic-rules/"+id3+"/submit", map[string]any{"version": 1, "reason": "Senate resolution 2026/20"})
	if st, d = vc.Do("POST", "/v1/academic-rules/"+id3+"/approve", map[string]any{"version": 2}); st != 200 || d["label"] != "v2" ||
		d["phase"] != "scheduled" || !reflect.DeepEqual(d["changes"], []any{"grade_scale"}) {
		t.Fatalf("v2: %d %v", st, d)
	}

	// FHS overrides the pass mark from next year: checked against v2, labelled v2.1.
	st, o := registrar.Do("POST", "/v1/academic-rules", map[string]any{"facultyId": fhsID, "fromYear": year + 1, "start": "blank"})
	if st != 201 {
		t.Fatalf("override: %d %v", st, o)
	}
	oid := o["id"].(string)
	if st, b := registrar.Do("PUT", "/v1/academic-rules/"+oid+"/rules", map[string]any{"version": 1, "rules": map[string]any{"scale": r2["scale"]}}); st != 422 {
		t.Fatalf("faculty grade scale: %d %v", st, b)
	}
	pass := map[string]any{"passMark": 60, "compensable": []string{}, "minGpa": 0, "maxCourses": 0}
	if st, b := registrar.Do("PUT", "/v1/academic-rules/"+oid+"/rules", map[string]any{"version": 1, "rules": map[string]any{"pass": pass}}); st != 200 {
		t.Fatalf("faculty pass: %d %v", st, b)
	}
	if _, g := registrar.Do("GET", "/v1/academic-rules/"+oid+"/grade?mark=55.9", nil); g["rounded"] != 55.0 || g["letter"] != "C+" || g["outcome"] != "failed" {
		t.Fatalf("try under FHS (v2 truncates, pass at 60): %v", g)
	}
	_, _ = registrar.Do("POST", "/v1/academic-rules/"+oid+"/submit", map[string]any{"version": 2, "reason": "Health Professions Council minimum"})
	if st, o = vc.Do("POST", "/v1/academic-rules/"+oid+"/approve", map[string]any{"version": 3}); st != 200 || o["label"] != "v2.1" {
		t.Fatalf("override approved: %d %v", st, o)
	}
	st, e = bursar.Do("GET", "/v1/academic-rules/effective?facultyId="+fhsID+"&year="+strconv.Itoa(year+1), nil)
	src := e["sources"].(map[string]any)
	if st != 200 || e["rules"].(map[string]any)["pass"].(map[string]any)["passMark"] != 60.0 ||
		src["pass"].(map[string]any)["label"] != "v2.1" || src["grade_scale"].(map[string]any)["label"] != "v2" ||
		src["grade_scale"].(map[string]any)["since"] != float64(year+1) || src["weights"].(map[string]any)["since"] != float64(year) {
		t.Fatalf("FHS next year: %d %v", st, e)
	}

	// A draft is discarded; anything submitted stays.
	_, d = registrar.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": year + 2, "start": "blank"})
	if st, b := registrar.Do("DELETE", "/v1/academic-rules/"+v1+"?version=6", nil); st != 409 {
		t.Fatalf("delete approved: %d %v", st, b)
	}
	if st, b := registrar.Do("DELETE", "/v1/academic-rules/"+d["id"].(string)+"?version=1", nil); st != 204 {
		t.Fatalf("discard draft: %d %v", st, b)
	}

	// Audited and published: create, update ×3, submit, approve for v1.
	var audits, events int
	err := a.DB().ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select count(*) from audit_log where entity_id = $1`, uuid.MustParse(v1)).Scan(&audits); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from outbox_events where aggregate_id = $1`, uuid.MustParse(v1)).Scan(&events)
	})
	if err != nil || audits != 6 || events != 6 {
		t.Fatalf("audit %d, events %d, %v", audits, events, err)
	}
}

// While the school is onboarding, submitted rules are approved at once, and they tick the
// go-live check.
func TestAcademicRulesWhileOnboarding(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	registrar := as(t, a, slug, "registrar")
	if _, b := registrar.Do("GET", "/v1/institution", nil); checks(b)["academic_rules"] != false {
		t.Fatalf("before: %v", b["checks"])
	}
	_, v := registrar.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": 2099, "start": "defaults"})
	_, ck := registrar.Do("GET", "/v1/academic-rules/"+v["id"].(string)+"/checks", nil)
	st, v := registrar.Do("POST", "/v1/academic-rules/"+v["id"].(string)+"/submit", map[string]any{"version": 1, "fromYear": ck["earliestYear"]})
	if st != 200 || v["status"] != "approved" || v["label"] != "v1" || v["decidedBy"] != nil || v["phase"] != "in_force" {
		t.Fatalf("onboarding submit: %d %v", st, v)
	}
	if _, b := registrar.Do("GET", "/v1/institution", nil); checks(b)["academic_rules"] != true {
		t.Fatalf("after: %v", b["checks"])
	}
}
