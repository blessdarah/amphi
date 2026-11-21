//go:build integration

package foundation

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"
)

// M01 faculty proposals and CRUD against the seeded database, through the real router.
func TestFacultyCRUD(t *testing.T) {
	a := integrationApp(t)
	registrar, vc, student := as(t, a, "uba", "registrar"), as(t, a, "uba", "vc"), as(t, a, "uba", "student01")
	code := fmt.Sprintf("R%c%c%c", 'A'+rand.IntN(26), 'A'+rand.IntN(26), 'A'+rand.IntN(26)) // fresh per run
	proposal := map[string]any{"code": code, "nameEn": "Faculty of Robotics", "nameFr": "Faculté de Robotique"}

	// propose: registrar only; starts proposed
	if st, b := student.Do("POST", "/v1/faculties", proposal); st != 403 {
		t.Fatalf("student propose: %d %v", st, b)
	}
	if st, b := vc.Do("POST", "/v1/faculties", proposal); st != 403 {
		t.Fatalf("VC propose: %d %v", st, b)
	}
	st, f := registrar.Do("POST", "/v1/faculties", proposal)
	if st != 201 || f["status"] != "proposed" || f["type"] != "faculty" || f["proposedBy"] != seedID("uba", "user:registrar").String() {
		t.Fatalf("propose: %d %v", st, f)
	}
	id := f["id"].(string)
	if st, b := registrar.Do("POST", "/v1/faculties", proposal); st != 409 || b["code"] != "orgunit.code_taken" {
		t.Fatalf("duplicate: %d %v", st, b)
	}
	dept := map[string]any{"facultyId": id, "code": code + "D", "nameEn": "Drones", "nameFr": "Drones"}
	if st, b := registrar.Do("POST", "/v1/departments", dept); st != 422 || b["code"] != "orgunit.unknown_faculty" {
		t.Fatalf("department under a proposal: %d %v", st, b)
	}

	// read
	if st, b := student.Do("GET", "/v1/faculties/"+id, nil); st != 200 || b["name"] != "Faculty of Robotics" {
		t.Fatalf("get: %d %v", st, b)
	}
	if st, _ := student.Do("GET", "/v1/faculties/"+seedID("uba", "dept:CSC").String(), nil); st != 404 {
		t.Fatalf("a department is not a faculty: %d", st)
	}
	if st, b := student.Do("GET", "/v1/faculties?status=proposed&q="+code, nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("list proposed: %d %v", st, b)
	}
	if st, b := student.Do("GET", "/v1/faculties?type=school&q="+code, nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("type filter: %d %v", st, b)
	}

	// rename while proposed, then the VC decides
	if st, b := registrar.Do("PATCH", "/v1/faculties/"+id, map[string]any{"version": 1, "nameEn": "Faculty of Robotics and AI"}); st != 200 || b["version"].(float64) != 2 {
		t.Fatalf("rename proposal: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/faculties/"+id+"/approve", map[string]any{"version": 2}); st != 403 || b["code"] != "access.denied" {
		t.Fatalf("registrar approves: %d %v", st, b)
	}
	if st, b := vc.Do("POST", "/v1/faculties/"+id+"/approve", map[string]any{"version": 1}); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale approve: %d %v", st, b)
	}
	if st, b := vc.Do("POST", "/v1/faculties/"+id+"/approve", map[string]any{"version": 2}); st != 200 ||
		b["status"] != "active" || b["decidedAt"] == nil || b["version"].(float64) != 3 {
		t.Fatalf("approve: %d %v", st, b)
	}
	if st, b := vc.Do("POST", "/v1/faculties/"+id+"/approve", map[string]any{"version": 3}); st != 409 || b["code"] != "orgunit.not_proposed" {
		t.Fatalf("approve twice: %d %v", st, b)
	}

	// approved: departments can be created; archive waits until none is active
	st, d := registrar.Do("POST", "/v1/departments", dept)
	if st != 201 {
		t.Fatalf("department under approved faculty: %d %v", st, d)
	}
	st, b := registrar.Do("POST", "/v1/faculties/"+id+"/archive", map[string]any{"version": 3})
	if st != 409 || b["code"] != "orgunit.in_use" || b["params"].(map[string]any)["activeDepartments"].(float64) != 1 {
		t.Fatalf("archive with a department: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/departments/"+d["id"].(string)+"/archive", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("archive department: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/faculties/"+id+"/archive", map[string]any{"version": 3, "reason": "Merged"}); st != 200 || b["status"] != "archived" {
		t.Fatalf("archive faculty: %d %v", st, b)
	}

	// refusal: needs a reason, and frees the code
	other := map[string]any{"type": "school", "code": "S" + letters(5), "nameEn": "School of Mining", "nameFr": "École des Mines"}
	st, s := registrar.Do("POST", "/v1/faculties", other)
	if st != 201 || s["type"] != "school" {
		t.Fatalf("propose school: %d %v", st, s)
	}
	sid := s["id"].(string)
	if st, b := vc.Do("POST", "/v1/faculties/"+sid+"/refuse", map[string]any{"version": 1}); st != 422 || b["params"].(map[string]any)["field"] != "reason" {
		t.Fatalf("refuse without reason: %d %v", st, b)
	}
	if st, b := vc.Do("POST", "/v1/faculties/"+sid+"/refuse", map[string]any{"version": 1, "reason": "No budget this year"}); st != 200 || b["status"] != "refused" {
		t.Fatalf("refuse: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/faculties", other); st != 201 {
		t.Fatalf("propose a refused code again: %d %v", st, b)
	}

	var audits int
	err := a.DB().ReadTx(asTenant(t, a, "uba"), func(ctx context.Context) error {
		return connQueryRow(ctx, `select count(*) from audit_log where entity_id = $1`, uuid.MustParse(id)).Scan(&audits)
	})
	if err != nil || audits != 4 { // propose, rename, approve, archive
		t.Fatalf("audits %d, err %v", audits, err)
	}
}
