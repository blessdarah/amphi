//go:build integration

package foundation

import (
	"fmt"
	"testing"
	"time"
)

// M04 role assignments against the seeded database, through the real router. It also
// checks the point of it all: a granted role really grants access, and a revoked one stops.
func TestRoleAssignments(t *testing.T) {
	a := integrationApp(t)
	registrar, sysadmin, vc, student := as(t, a, "uba", "registrar"), as(t, a, "uba", "sysadmin"), as(t, a, "uba", "vc"), as(t, a, "uba", "student01")
	cashierID := seedID("uba", "user:cashier").String()
	cashier := as(t, a, "uba", "cashier")

	// catalogue and people
	if st, b := student.Do("GET", "/v1/roles", nil); st != 200 || len(b["roles"].([]any)) < 5 {
		t.Fatalf("catalogue: %d %v", st, b)
	}
	if st, b := registrar.Do("GET", "/v1/people?q=Ayuk", nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("people search: %d %v", st, b)
	}
	if st, _ := student.Do("GET", "/v1/people", nil); st != 403 {
		t.Fatalf("student lists people: %d", st)
	}

	// a fresh department per run, so the test never trips over its own earlier grants
	st, dept := registrar.Do("POST", "/v1/departments", map[string]any{"facultyId": seedID("uba", "faculty:SC").String(),
		"code": "R" + letters(3), "nameEn": "Robotics", "nameFr": "Robotique"})
	if st != 201 {
		t.Fatalf("department: %d %v", st, dept)
	}
	deptID := dept["id"].(string)
	course := func(code string) (int, map[string]any) {
		return cashier.Do("POST", "/v1/courses", map[string]any{"departmentId": deptID, "code": code, "titleEn": "Kinematics",
			"titleFr": "Cinématique", "credits": 4, "hours": map[string]int{"lecture": 20, "tutorial": 10, "practical": 0},
			"weighting": map[string]int{"ca": 40, "exam": 60}})
	}
	if st, _ := course(dept["code"].(string) + "101"); st != 403 {
		t.Fatalf("the cashier can't create courses before being made HOD: %d", st)
	}

	grant := map[string]any{"userId": cashierID, "role": "hod", "scopeId": deptID, "reason": "Appointment letter 2026/14"}
	for name, c := range map[string]struct {
		body map[string]any
		code string
		who  caller
		st   int
	}{
		"unknown role":     {map[string]any{"userId": cashierID, "role": "wizard"}, "role.unknown_role", sysadmin, 422},
		"faculty as scope": {map[string]any{"userId": cashierID, "role": "hod", "scopeId": seedID("uba", "faculty:SC").String()}, "role.wrong_scope", sysadmin, 422},
		"acting, no end":   {map[string]any{"userId": cashierID, "role": "hod", "scopeId": deptID, "acting": true}, "request.invalid", sysadmin, 422},
		"registrar grants": {grant, "access.denied", registrar, 403}, // only the system administrator grants roles
		"self-grant":       {map[string]any{"userId": seedID("uba", "user:sysadmin").String(), "role": "hod", "scopeId": deptID}, "role.self", sysadmin, 403},
		"student grants":   {grant, "access.denied", student, 403},
	} {
		if st, b := c.who.Do("POST", "/v1/role-assignments", c.body); st != c.st || b["code"] != c.code {
			t.Errorf("%s: %d %v", name, st, b)
		}
	}

	st, g := sysadmin.Do("POST", "/v1/role-assignments", grant)
	if st != 201 || g["state"] != "active" || g["roleName"] != "Head of Department" {
		t.Fatalf("assign: %d %v", st, g)
	}
	id := g["id"].(string)
	if st, b := sysadmin.Do("POST", "/v1/role-assignments", grant); st != 409 || b["code"] != "role.already_held" {
		t.Fatalf("same role twice: %d %v", st, b)
	}

	// the grant works: the new HOD can now create a course in their department
	if st, b := course(dept["code"].(string) + "101"); st != 201 {
		t.Fatalf("HOD creates a course: %d %v", st, b)
	}

	// read: by scope, as the holder, and with role.read
	if st, b := vc.Do("GET", "/v1/role-assignments?role=hod&state=active&scopeId="+deptID, nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("who heads the department: %d %v", st, b)
	}
	if st, b := cashier.Do("GET", "/v1/role-assignments?userId="+cashierID, nil); st != 200 || len(b["items"].([]any)) < 1 {
		t.Fatalf("own assignments: %d %v", st, b)
	}
	if st, _ := student.Do("GET", "/v1/role-assignments", nil); st != 403 {
		t.Fatalf("student lists everyone's: %d", st)
	}

	// change the end date, with optimistic concurrency
	end := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if st, b := registrar.Do("PATCH", "/v1/role-assignments/"+id, map[string]any{"version": 1, "validTo": end}); st != 403 {
		t.Fatalf("registrar changes a role: %d %v", st, b)
	}
	if st, b := sysadmin.Do("PATCH", "/v1/role-assignments/"+id, map[string]any{"version": 1, "validTo": end}); st != 200 || b["validTo"] == nil || b["version"].(float64) != 2 {
		t.Fatalf("set end: %d %v", st, b)
	}
	if st, b := sysadmin.Do("PATCH", "/v1/role-assignments/"+id, map[string]any{"version": 1, "validTo": end}); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale: %d %v", st, b)
	}
	if st, b := cashier.Do("POST", "/v1/role-assignments/"+id+"/revoke", map[string]any{"version": 2}); st != 403 {
		t.Fatalf("the holder can't revoke (no role.assign): %d %v", st, b)
	}

	// revoke: the role stops working at once, and the history stays
	if st, b := registrar.Do("POST", "/v1/role-assignments/"+id+"/revoke", map[string]any{"version": 2}); st != 403 {
		t.Fatalf("registrar revokes a role: %d %v", st, b)
	}
	if st, b := sysadmin.Do("POST", "/v1/role-assignments/"+id+"/revoke", map[string]any{"version": 2, "reason": "Term ended"}); st != 200 ||
		b["state"] != "revoked" || b["revokedAt"] == nil {
		t.Fatalf("revoke: %d %v", st, b)
	}
	if st, _ := course(dept["code"].(string) + "102"); st != 403 {
		t.Fatalf("revoked HOD still creates courses: %d", st)
	}
	if st, b := sysadmin.Do("POST", "/v1/role-assignments/"+id+"/revoke", map[string]any{"version": 3}); st != 409 || b["code"] != "role.ended" {
		t.Fatalf("revoke twice: %d %v", st, b)
	}

	// a position that gives no permissions yet can still be recorded: faculty exams officer of Science
	st, eo := sysadmin.Do("POST", "/v1/role-assignments", map[string]any{"userId": cashierID, "role": "faculty_exams_officer",
		"scopeId": seedID("uba", "faculty:SC").String()})
	if st != 201 || eo["roleName"] != "Faculty exams officer" {
		t.Fatalf("faculty exams officer: %d %v", st, eo)
	}
	if st, b := sysadmin.Do("POST", "/v1/role-assignments/"+eo["id"].(string)+"/revoke", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("revoke exams officer: %d %v", st, b)
	}

	// the last registrar can't be removed
	st, regs := vc.Do("GET", "/v1/role-assignments?role=registrar&state=active", nil)
	if st != 200 || len(regs["items"].([]any)) != 1 {
		t.Skipf("expected exactly one active registrar at uba, got %d %v", st, regs)
	}
	r := regs["items"].([]any)[0].(map[string]any)
	if st, b := sysadmin.Do("POST", fmt.Sprintf("/v1/role-assignments/%s/revoke", r["id"]), map[string]any{"version": r["version"]}); st != 409 || b["code"] != "role.last_holder" {
		t.Fatalf("revoke the last registrar: %d %v", st, b)
	}
}
