//go:build integration

package foundation

import (
	"fmt"
	"strings"
	"testing"
)

// M02 programmes against the seeded database, through the real router.
func TestProgrammeCRUD(t *testing.T) {
	a := integrationApp(t)
	vdp, hod, hodMat, dean := as(t, a, "uba", "vdp_sc"), as(t, a, "uba", "hod_csc"), as(t, a, "uba", "hod_mat"), as(t, a, "uba", "dean_sc")
	registrar, student := as(t, a, "uba", "registrar"), as(t, a, "uba", "student01")
	csc, mat := seedID("uba", "dept:CSC").String(), seedID("uba", "dept:MAT").String()
	code := "BSC-" + letters(4) // fresh per run: codes of retired programmes stay reserved
	newProg := map[string]any{
		"departmentId": csc, "code": code, "nameEn": "BSc Robotics", "nameFr": "Licence en Robotique",
		"cycle": "licence", "qualificationEn": "Bachelor of Science", "qualificationFr": "Licence en Sciences",
		"levels": 3, "totalCredits": 180, "maxSemesterCredits": 36, "contributingDepartmentIds": []string{mat},
		"options": []map[string]any{{"code": "ai", "nameEn": "AI", "nameFr": "IA", "fromLevel": 3}},
	}

	// create: HOD of the department or the faculty's Vice-Dean; not the registrar, Dean or student
	for name, c := range map[string]caller{"student": student, "registrar": registrar, "dean": dean, "HOD of MAT": hodMat} {
		if st, b := c.Do("POST", "/v1/programmes", newProg); st != 403 {
			t.Fatalf("%s create: %d %v", name, st, b)
		}
	}
	bad := clone(newProg)
	bad["contributingDepartmentIds"] = []string{"00000000-0000-0000-0000-000000000001"}
	if st, b := vdp.Do("POST", "/v1/programmes", bad); st != 422 || b["code"] != "programme.unknown_department" {
		t.Fatalf("unknown contributor: %d %v", st, b)
	}
	st, p := vdp.Do("POST", "/v1/programmes", newProg)
	if st != 201 || p["status"] != "draft" || p["mode"] != "full_time" || len(p["options"].([]any)) != 1 ||
		len(p["contributingDepartmentIds"].([]any)) != 1 {
		t.Fatalf("create: %d %v", st, p)
	}
	id := p["id"].(string)
	if st, b := hod.Do("POST", "/v1/programmes", newProg); st != 409 || b["code"] != "programme.code_taken" {
		t.Fatalf("duplicate: %d %v", st, b)
	}

	// read
	if st, b := student.Do("GET", "/v1/programmes/"+id, nil); st != 200 || b["name"] != "BSc Robotics" || b["options"].([]any)[0].(map[string]any)["code"] != "AI" {
		t.Fatalf("get: %d %v", st, b)
	}
	if st, b := student.Do("GET", "/v1/programmes?departmentId="+csc+"&status=draft&q="+code, nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("list: %d %v", st, b)
	}

	// draft: structure can change; the Dean approves
	if st, b := hod.Do("PATCH", "/v1/programmes/"+id, map[string]any{"version": 1, "levels": 4, "totalCredits": 240}); st != 200 || b["levels"].(float64) != 4 {
		t.Fatalf("draft edit: %d %v", st, b)
	}
	if st, b := hod.Do("POST", "/v1/programmes/"+id+"/activate", map[string]any{"version": 2}); st != 403 {
		t.Fatalf("HOD approves: %d %v", st, b)
	}
	if st, b := dean.Do("POST", "/v1/programmes/"+id+"/activate", map[string]any{"version": 2}); st != 200 || b["status"] != "active" || b["activatedAt"] == nil {
		t.Fatalf("activate: %d %v", st, b)
	}

	// active: structure is locked, names aren't
	if st, b := hod.Do("PATCH", "/v1/programmes/"+id, map[string]any{"version": 3, "levels": 3}); st != 409 || b["code"] != "programme.structure_locked" {
		t.Fatalf("structural edit when active: %d %v", st, b)
	}
	if st, b := hod.Do("PATCH", "/v1/programmes/"+id, map[string]any{"version": 3, "nameEn": "BSc Robotics and AI"}); st != 200 || b["version"].(float64) != 4 {
		t.Fatalf("rename when active: %d %v", st, b)
	}
	if st, b := vdp.Do("DELETE", fmt.Sprintf("/v1/programmes/%s?version=4", id), nil); st != 409 || b["code"] != "programme.wrong_status" {
		t.Fatalf("delete active: %d %v", st, b)
	}

	// close, reopen, close, retire (no students)
	for i, step := range []struct{ path, want string }{{"close", "closed"}, {"activate", "active"}, {"close", "closed"}, {"retire", "retired"}} {
		if st, b := dean.Do("POST", "/v1/programmes/"+id+"/"+step.path, map[string]any{"version": 4 + i, "reason": "test"}); st != 200 || b["status"] != step.want {
			t.Fatalf("%s: %d %v", step.path, st, b)
		}
	}

	// the seeded BSc that the students follow can't be retired
	bsc := seedID("uba", "programme:BSc-CSC").String()
	_, cur := student.Do("GET", "/v1/programmes/"+bsc, nil)
	if st, b := dean.Do("POST", "/v1/programmes/"+bsc+"/retire", map[string]any{"version": cur["version"]}); st != 409 ||
		b["code"] != "programme.has_students" || b["params"].(map[string]any)["currentStudents"].(float64) < 1 {
		t.Fatalf("retire with students: %d %v", st, b)
	}

	// a draft can be deleted, and its code used again
	draft := clone(newProg)
	draft["code"] = code + "-D"
	st, d := hod.Do("POST", "/v1/programmes", draft)
	if st != 201 {
		t.Fatalf("create draft: %d %v", st, d)
	}
	if st, b := hod.Do("DELETE", fmt.Sprintf("/v1/programmes/%s?version=1", d["id"]), nil); st != 204 {
		t.Fatalf("delete draft: %d %v", st, b)
	}
	if st, b := hod.Do("POST", "/v1/programmes", draft); st != 201 {
		t.Fatalf("reuse a deleted draft's code: %d %v", st, b)
	}

	// BR-FND-002: a department that owns a programme can't be archived
	deptCode := "P" + letters(3)
	st, dep := registrar.Do("POST", "/v1/departments", map[string]any{"facultyId": seedID("uba", "faculty:SC").String(),
		"code": deptCode, "nameEn": "Quantum", "nameFr": "Quantique"})
	if st != 201 {
		t.Fatalf("department: %d %v", st, dep)
	}
	held := clone(newProg)
	held["departmentId"], held["code"], held["contributingDepartmentIds"] = dep["id"], "MSC-"+deptCode, []string{}
	if st, b := vdp.Do("POST", "/v1/programmes", held); st != 201 {
		t.Fatalf("programme in new department: %d %v", st, b)
	}
	if st, b := registrar.Do("POST", "/v1/departments/"+dep["id"].(string)+"/archive", map[string]any{"version": 1}); st != 409 ||
		b["params"].(map[string]any)["openProgrammes"].(float64) != 1 {
		t.Fatalf("archive department with a programme: %d %v", st, b)
	}
}

func TestImportProgrammes(t *testing.T) {
	a := integrationApp(t)
	hod := as(t, a, "uba", "hod_csc")
	c1, c2 := "BSC-"+letters(4), "BSC-"+letters(4)
	csv := "department_code,code,name_en,name_fr,cycle,qualification_en,qualification_fr,levels,total_credits,mode,max_semester_credits\n" +
		"CSC," + c1 + ",BSc Data Science,Licence en Science des données,licence,Bachelor of Science,Licence,3,180,,36\n" +
		"MAT," + c2 + ",BSc Statistics,Licence en Statistique,licence,Bachelor of Science,Licence,3,180,evening,\n" +
		"CSC," + c1 + ",Duplicate,Doublon,licence,BSc,Licence,3,abc,,\n"
	st, b := hod.Upload("/v1/programmes/import", "programmes.csv", []byte(csv))
	if st != 422 || b["code"] != "import.invalid_rows" {
		t.Fatalf("bad file: %d %v", st, b)
	}
	got := fmt.Sprint(rowErrors(t, b))
	for _, want := range []string{"3:department_code:access.denied", "4:total_credits:import.not_a_number"} {
		if !strings.Contains(got, want) {
			t.Errorf("row errors %s: missing %s", got, want)
		}
	}
	good := "department_code,code,name_en,name_fr,cycle,qualification_en,qualification_fr,levels,total_credits\n" +
		"CSC," + c1 + ",BSc Data Science,Licence en Science des données,licence,Bachelor of Science,Licence,3,180\n"
	st, b = hod.Upload("/v1/programmes/import", "programmes.csv", []byte(good))
	if st != 201 || b["created"].(float64) != 1 {
		t.Fatalf("good file: %d %v", st, b)
	}
	if st, p := hod.Do("GET", "/v1/programmes/"+items(b)[0]["id"].(string), nil); st != 200 || p["status"] != "draft" || p["mode"] != "full_time" {
		t.Fatalf("imported programme: %d %v", st, p)
	}
}
