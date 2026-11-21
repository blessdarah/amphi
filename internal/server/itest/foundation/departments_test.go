//go:build integration

package foundation

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"
)

// M01 department CRUD against the seeded database, through the real router.
func TestDepartmentCRUD(t *testing.T) {
	a := integrationApp(t)
	registrar, hod, student := as(t, a, "uba", "registrar"), as(t, a, "uba", "hod_csc"), as(t, a, "uba", "student01")
	science, csc := seedID("uba", "faculty:SC").String(), seedID("uba", "dept:CSC").String()
	// A fresh code per run, because archived codes stay reserved.
	code := fmt.Sprintf("Q%c%c%c", 'A'+rand.IntN(26), 'A'+rand.IntN(26), 'A'+rand.IntN(26))
	newDept := map[string]any{"facultyId": science, "code": code, "nameEn": "Quantum Studies", "nameFr": "Études quantiques"}

	// create: registrar only, under an active faculty
	if st, b := student.Do("POST", "/v1/departments", newDept); st != 403 {
		t.Fatalf("student create: %d %v", st, b)
	}
	if st, b := hod.Do("POST", "/v1/departments", newDept); st != 403 {
		t.Fatalf("HOD create: %d %v", st, b)
	}
	underDept := clone(newDept)
	underDept["facultyId"] = csc
	if st, b := registrar.Do("POST", "/v1/departments", underDept); st != 422 || b["code"] != "orgunit.unknown_faculty" {
		t.Fatalf("department as parent: %d %v", st, b)
	}
	badCode := clone(newDept)
	badCode["code"] = "1AB"
	if st, b := registrar.Do("POST", "/v1/departments", badCode); st != 422 || b["code"] != "orgunit.invalid_code" {
		t.Fatalf("bad code: %d %v", st, b)
	}
	st, created := registrar.Do("POST", "/v1/departments", newDept)
	if st != 201 || created["code"] != code || created["facultyId"] != science || created["status"] != "active" {
		t.Fatalf("create: %d %v", st, created)
	}
	id := created["id"].(string)
	if st, b := registrar.Do("POST", "/v1/departments", newDept); st != 409 || b["code"] != "orgunit.code_taken" {
		t.Fatalf("duplicate: %d %v", st, b)
	}
	sameAsFaculty := clone(newDept)
	sameAsFaculty["code"] = "SC"
	if st, b := registrar.Do("POST", "/v1/departments", sameAsFaculty); st != 409 {
		t.Fatalf("code of a faculty: %d %v", st, b)
	}

	// read
	if st, b := student.Do("GET", "/v1/departments/"+id, nil); st != 200 || b["name"] != "Quantum Studies" {
		t.Fatalf("get: %d %v", st, b)
	}
	if st, b := student.Do("GET", "/v1/departments/"+science, nil); st != 404 || b["code"] != "orgunit.not_found" {
		t.Fatalf("a faculty is not a department: %d %v", st, b)
	}
	if st, _ := as(t, a, "inst", "student01").Do("GET", "/v1/departments/"+id, nil); st != 404 {
		t.Fatalf("other school: %d", st)
	}
	st, page := student.Do("GET", "/v1/departments?facultyId="+science+"&status=active&limit=1", nil)
	if st != 200 || len(page["items"].([]any)) != 1 || page["nextAfter"] != "CSC" {
		t.Fatalf("list: %d %v", st, page)
	}

	// rename, with optimistic concurrency
	if st, b := registrar.Do("PATCH", "/v1/departments/"+id, map[string]any{"version": 1, "nameEn": "Quantum Science"}); st != 200 ||
		b["nameEn"] != "Quantum Science" || b["nameFr"] != "Études quantiques" || b["version"].(float64) != 2 {
		t.Fatalf("rename: %d %v", st, b)
	}
	if st, b := registrar.Do("PATCH", "/v1/departments/"+id, map[string]any{"version": 1, "nameEn": "Late"}); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale: %d %v", st, b)
	}

	// the new department joined the tree: courses can be created in it
	st, course := registrar.Do("POST", "/v1/courses", map[string]any{
		"departmentId": id, "code": code + "101", "titleEn": "Qubits", "titleFr": "Qubits", "credits": 4,
		"hours": map[string]int{"lecture": 20, "tutorial": 10, "practical": 0}, "weighting": map[string]int{"ca": 40, "exam": 60},
	})
	if st != 201 {
		t.Fatalf("course in new department: %d %v", st, course)
	}

	// archive is refused while it owns an active course (BR-FND-002)
	st, b := registrar.Do("POST", "/v1/departments/"+id+"/archive", map[string]any{"version": 2})
	if st != 409 || b["code"] != "orgunit.in_use" || b["params"].(map[string]any)["activeCourses"].(float64) != 1 {
		t.Fatalf("archive in use: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/courses/"+course["id"].(string)+"/retire", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("retire course: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/departments/"+id+"/archive", map[string]any{"version": 2, "reason": "Merged into Physics"}); st != 200 ||
		b["status"] != "archived" || b["archivedAt"] == nil || b["version"].(float64) != 3 {
		t.Fatalf("archive: %d %v", st, b)
	}

	// archived: no renames, no new courses
	if st, b := registrar.Do("PATCH", "/v1/departments/"+id, map[string]any{"version": 3, "nameEn": "x"}); st != 409 || b["code"] != "orgunit.not_active" {
		t.Fatalf("rename archived: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/courses", map[string]any{
		"departmentId": id, "code": code + "102", "titleEn": "x", "titleFr": "x", "credits": 2,
		"hours": map[string]int{"lecture": 1, "tutorial": 0, "practical": 0}, "weighting": map[string]int{"ca": 50, "exam": 50},
	}); st != 422 || b["code"] != "course.unknown_department" {
		t.Fatalf("course in archived department: %d %v", st, b)
	}

	// closure rows and audit trail
	var depth, audits int
	err := a.DB().ReadTx(asTenant(t, a, "uba"), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select depth from org_closure where ancestor_id = $1 and descendant_id = $2`,
			uuid.MustParse(science), uuid.MustParse(id)).Scan(&depth); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from audit_log where entity_id = $1`, uuid.MustParse(id)).Scan(&audits)
	})
	if err != nil || depth != 1 || audits != 3 { // create, rename, archive
		t.Fatalf("closure depth %d, audits %d, err %v", depth, audits, err)
	}
}
