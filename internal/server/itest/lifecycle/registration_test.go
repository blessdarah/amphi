//go:build integration

package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// regSchool is a throwaway school with one faculty (CSC and MAT departments), BSc CS with an
// approved curriculum for level 200 semester 1 (CSC201 and MAT201 core, CSC211 and CSC221
// electives, 6 to 18 credits), a current semester whose registration window is open today,
// and four enrolled level-200 students; stu3 has a registration hold.
type regSchool struct {
	t                   *testing.T
	a                   *server.App
	slug                string
	semester, programme string
	csc, mat, regWindow uuid.UUID
	addDrop             uuid.UUID
	hod, hodMat, dean   servertest.Caller
	registrar, lecturer servertest.Caller
	lecturerID          string
	stu                 map[string]servertest.Caller
	students            map[string]uuid.UUID
}

// day is a civil date in the school's time zone (Africa/Douala, UTC+1), offset from today.
func day(offset int) time.Time {
	n := time.Now().In(time.FixedZone("WAT", 3600))
	return time.Date(n.Year(), n.Month(), n.Day()+offset, 0, 0, 0, 0, time.UTC)
}

func newRegSchool(t *testing.T) *regSchool {
	t.Helper()
	a := servertest.Start(t)
	slug := servertest.ThrowawaySchool(t)
	servertest.AddPeople(t, a, slug, map[string]string{"hod": "", "hodmat": "", "dean": "", "lect": "",
		"stu1": "student", "stu2": "student", "stu3": "student", "stu4": "student"})
	r := &regSchool{t: t, a: a, slug: slug, stu: map[string]servertest.Caller{}, students: map[string]uuid.UUID{}}
	faculty, csc, mat := uuid.New(), uuid.New(), uuid.New()
	prog, version, year, sem := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	r.csc, r.mat, r.regWindow, r.addDrop = csc, mat, uuid.New(), uuid.New()
	courses := map[string]struct {
		id      uuid.UUID
		dept    uuid.UUID
		credits int
	}{"CSC201": {uuid.New(), csc, 6}, "CSC211": {uuid.New(), csc, 5}, "CSC221": {uuid.New(), csc, 5}, "MAT201": {uuid.New(), mat, 6}}
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		user := func(login string) uuid.UUID { return servertest.SeedID(slug, "user:"+login) }
		person := func(login string) uuid.UUID { return servertest.SeedID(slug, "person:"+login) }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M07,M17}', enabled_modules = '{M06,M07,M17}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,'2026/27',$3,$4,'published',1,now())`, year, tid, day(-60), day(300))
			},
			func() error {
				return exec(`insert into semesters (id, tenant_id, year_id, number, name_en, name_fr, starts_on, ends_on)
					values ($1,$2,$3,1,'First semester','Premier semestre',$4,$5)`, sem, tid, year, day(-30), day(120))
			},
			func() error {
				return exec(`insert into calendar_windows (id, tenant_id, semester_id, type, starts_on, ends_on) values
					($1,$3,$4,'course_registration',$5,$6),($2,$3,$4,'add_drop',$7,$8)`,
					r.regWindow, r.addDrop, tid, sem, day(-5), day(5), day(6), day(20))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$4,'faculty','SC','Science','Sciences',null),($2,$4,'department','CSC','CS','Info',$1),($3,$4,'department','MAT','Maths','Maths',$1)`,
					faculty, csc, mat, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
					($1,$2,$2,0),($1,$3,$3,0),($1,$4,$4,0),($1,$2,$3,1),($1,$2,$4,1)`, tid, faculty, csc, mat)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, min_semester_credits, max_semester_credits, status, activated_at) values
					($1,$2,$3,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time',6,18,'active',now())`, prog, tid, csc)
			},
			func() error {
				for code, c := range courses {
					if err := exec(`insert into courses (id, tenant_id, department_id, code, title_en, title_fr, credits, lecture_hours,
						tutorial_hours, practical_hours, ca_weight, exam_weight, language, status)
						values ($1,$2,$3,$4,$4,$4,$5,30,15,15,30,70,'en','active')`, c.id, tid, c.dept, code, c.credits); err != nil {
						return err
					}
				}
				return nil
			},
			func() error {
				return exec(`insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status,
					submitted_at, approved_at, version) values ($1,$2,$3,$4,1,2020,'x','approved',now(),now(),2)`, version, tid, prog, csc)
			},
			func() error {
				return exec(`insert into curriculum_groups (tenant_id, version_id, code, level, semester, name_en, name_fr, min_credits)
					values ($1,$2,'A',2,1,'Options','Options',5)`, tid, version)
			},
			func() error {
				for code, c := range courses {
					kind, group := "core", (*string)(nil)
					if code == "CSC211" || code == "CSC221" {
						g := "A"
						kind, group = "elective", &g
					}
					if err := exec(`insert into curriculum_entries (tenant_id, version_id, course_id, level, semester, kind, group_code, course_code, credits)
						values ($1,$2,$3,2,1,$4,$5,$6,$7)`, tid, version, c.id, kind, group, code, c.credits); err != nil {
						return err
					}
				}
				return nil
			},
			func() error {
				return exec(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by) values
					($1,$4,$5,'hod','department',$8,'2026-01-01',$5),($2,$4,$6,'hod','department',$9,'2026-01-01',$6),
					($3,$4,$7,'dean','faculty',$10,'2026-01-01',$7)`,
					uuid.New(), uuid.New(), uuid.New(), tid, user("hod"), user("hodmat"), user("dean"), csc, mat, faculty)
			},
			func() error {
				return exec(`insert into staff_members (tenant_id, person_id, staff_number, contract, email) values ($1,$2,'ST001','permanent','lect@test.localhost')`,
					tid, person("lect"))
			},
			func() error {
				for i, u := range []string{"stu1", "stu2", "stu3", "stu4"} {
					id := servertest.SeedID(slug, "student:"+u)
					r.students[u] = id
					if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, user(u)); err != nil {
						return err
					}
					if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
						faculty_id, level, category, status) values ($1,$2,$3,$4,$5,$6,$7,$8,200,'regular','active')`,
						id, tid, person(u), uuid.New(), fmt.Sprintf("25SC%04d", i+1), prog, version, faculty); err != nil {
						return err
					}
					if err := exec(`insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at)
						values ($1,$2,$3,200,now())`, tid, id, year); err != nil {
						return err
					}
				}
				return exec(`insert into holds (id, tenant_id, student_id, kind, blocks, lift_roles, reason, source_type, source_ref, status, placed_at)
					values ($1,$2,$3,'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment','x:1','active',now())`, uuid.New(), tid, r.students["stu3"])
			},
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	r.semester, r.programme = sem.String(), prog.String()
	r.hod, r.hodMat, r.dean = servertest.As(t, a, slug, "hod"), servertest.As(t, a, slug, "hodmat"), servertest.As(t, a, slug, "dean")
	r.registrar, r.lecturer = servertest.As(t, a, slug, "registrar"), servertest.As(t, a, slug, "lect")
	r.lecturerID = servertest.SeedID(slug, "person:lect").String()
	for _, u := range []string{"stu1", "stu2", "stu3", "stu4"} {
		r.stu[u] = servertest.As(t, a, slug, u)
	}
	return r
}

// windows moves the registration and add/drop windows (offsets from today).
func (r *regSchool) windows(regFrom, regTo, adFrom, adTo int) {
	servertest.Owner(r.t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		if _, err := tx.Exec(ctx, `update calendar_windows set starts_on = $2, ends_on = $3 where id = $1`, r.regWindow, day(regFrom), day(regTo)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update calendar_windows set starts_on = $2, ends_on = $3 where id = $1`, r.addDrop, day(adFrom), day(adTo))
		return err
	})
}

// keyed posts with an Idempotency-Key.
func (r *regSchool) keyed(c servertest.Caller, path, key string, body any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Host = c.Host
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	r.a.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func items(b map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := b["items"].([]any)
	for _, i := range list {
		out = append(out, i.(map[string]any))
	}
	return out
}

func byCode(list []map[string]any, code, group string) map[string]any {
	for _, o := range list {
		if o["courseCode"] == code && (group == "" || o["group"] == group) {
			return o
		}
	}
	return nil
}

func gateCodes(b map[string]any) []string {
	var out []string
	for _, g := range b["gates"].([]any) {
		out = append(out, g.(map[string]any)["code"].(string))
	}
	return out
}

func errCode(b map[string]any) string { c, _ := b["code"].(string); return c }

// offerings sets up the semester: the HODs start from the curriculum, fill in lecturers,
// slots and capacity, add a second CSC201 group, submit, and the Dean approves.
func (r *regSchool) offerings() map[string]string {
	t := r.t
	st, b := r.hod.Do("POST", "/v1/semesters/"+r.semester+"/offerings/start-from-curriculum", map[string]any{"departmentId": r.csc.String()})
	expect(t, "start CSC", 200, st, b)
	if n := len(items(b)); n != 3 {
		t.Fatalf("CSC starts with %d offerings, want 3 (CSC201, CSC211, CSC221)", n)
	}
	st, b = r.hod.Do("POST", "/v1/semesters/"+r.semester+"/offerings/start-from-curriculum", map[string]any{"departmentId": r.csc.String()})
	expect(t, "start again", 200, st, b)
	if len(items(b)) != 0 {
		t.Fatal("start-from-curriculum duplicated offerings")
	}
	st, b = r.hod.Do("POST", "/v1/semesters/"+r.semester+"/offerings/start-from-curriculum", map[string]any{"departmentId": r.mat.String()})
	expect(t, "CSC HOD on MAT", 403, st, b)
	st, b = r.hodMat.Do("POST", "/v1/semesters/"+r.semester+"/offerings/start-from-curriculum", map[string]any{"departmentId": r.mat.String()})
	expect(t, "start MAT", 200, st, b)

	st, b = r.hod.Do("POST", "/v1/semesters/"+r.semester+"/offerings/submit", map[string]any{"departmentId": r.csc.String()})
	expect(t, "submit without lecturers", 422, st, b)
	if errCode(b) != "offering.no_lecturer" {
		t.Fatalf("%v", b)
	}

	st, b = r.hod.Do("GET", "/v1/semesters/"+r.semester+"/offerings?departmentId="+r.csc.String(), nil)
	expect(t, "list", 200, st, b)
	list := items(b)
	plan := map[string]map[string]any{
		"CSC201": {"group": "G1", "capacity": 1, "slots": []any{map[string]any{"day": 1, "start": "08:00", "end": "10:00"}}},
		"CSC211": {"group": "G1", "slots": []any{map[string]any{"day": 1, "start": "09:00", "end": "11:00"}}}, // clashes with CSC201 G1
		"CSC221": {"group": "G1", "slots": []any{map[string]any{"day": 4, "start": "14:00", "end": "16:00"}}},
	}
	ids := map[string]string{}
	for code, p := range plan {
		o := byCode(list, code, "G1")
		p["version"], p["lecturers"] = version(o), []string{r.lecturerID}
		st, b = r.hod.Do("PUT", "/v1/offerings/"+o["id"].(string), p)
		expect(t, "plan "+code, 200, st, b)
		ids[code+" G1"] = o["id"].(string)
	}
	st, b = r.hod.Do("PUT", "/v1/offerings/"+ids["CSC221 G1"], map[string]any{"version": 99, "group": "G1", "lecturers": []string{}, "slots": []any{}})
	expect(t, "stale offering", 409, st, b)
	st, b = r.hod.Do("POST", "/v1/semesters/"+r.semester+"/offerings", map[string]any{"courseId": byCode(list, "CSC201", "")["courseId"],
		"group": "G1", "lecturers": []string{}, "slots": []any{}})
	expect(t, "group taken", 409, st, b)
	st, b = r.hod.Do("POST", "/v1/semesters/"+r.semester+"/offerings", map[string]any{"courseId": byCode(list, "CSC201", "")["courseId"],
		"group": "G2", "lecturers": []string{r.lecturerID}, "slots": []any{map[string]any{"day": 2, "start": "08:00", "end": "10:00"}}})
	expect(t, "CSC201 G2", 201, st, b)
	ids["CSC201 G2"] = b["id"].(string)

	st, b = r.hodMat.Do("GET", "/v1/semesters/"+r.semester+"/offerings?departmentId="+r.mat.String(), nil)
	expect(t, "list MAT", 200, st, b)
	mat := byCode(items(b), "MAT201", "G1")
	st, b = r.hodMat.Do("PUT", "/v1/offerings/"+mat["id"].(string), map[string]any{"version": version(mat), "group": "G1",
		"lecturers": []string{r.lecturerID}, "slots": []any{map[string]any{"day": 3, "start": "08:00", "end": "10:00"}}})
	expect(t, "plan MAT201", 200, st, b)
	ids["MAT201 G1"] = mat["id"].(string)

	for _, h := range []servertest.Caller{r.hod, r.hodMat} {
		dept := r.csc
		if h == r.hodMat {
			dept = r.mat
		}
		st, b = h.Do("POST", "/v1/semesters/"+r.semester+"/offerings/submit", map[string]any{"departmentId": dept.String()})
		expect(t, "submit", 200, st, b)
	}
	return ids
}

func (r *regSchool) approve(dept uuid.UUID) {
	st, b := r.dean.Do("POST", "/v1/semesters/"+r.semester+"/offerings/decision", map[string]any{"departmentId": dept.String(), "approve": true})
	expect(r.t, "approve", 200, st, b)
}

func lines(b map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, l := range b["lines"].([]any) {
		m := l.(map[string]any)
		out[m["courseCode"].(string)] = m
	}
	return out
}

func regOf(b map[string]any) (string, int) {
	reg, _ := b["registration"].(map[string]any)
	if reg == nil {
		return "", 0
	}
	return reg["id"].(string), version(reg)
}

func TestCourseRegistration(t *testing.T) {
	r := newRegSchool(t)
	ids := r.offerings()
	stu1 := r.stu["stu1"]

	// before the Dean approves: the draft opens, with nothing to register yet
	st, b := stu1.Do("GET", "/v1/me/registration", nil)
	expect(t, "draft before approval", 200, st, b)
	if b["phase"] != "registration" || len(b["lines"].([]any)) != 0 || len(b["missingRequired"].([]any)) != 2 {
		t.Fatalf("%v", b)
	}
	st, b = r.dean.Do("POST", "/v1/semesters/"+r.semester+"/offerings/decision", map[string]any{"departmentId": r.csc.String(), "approve": false})
	expect(t, "return without a comment", 422, st, b)
	r.approve(r.csc)
	r.approve(r.mat)

	// the required courses arrive on the next visit, locked, first group
	st, b = stu1.Do("GET", "/v1/me/registration", nil)
	expect(t, "prefilled", 200, st, b)
	ls := lines(b)
	if len(ls) != 2 || ls["CSC201"]["group"] != "G1" || ls["MAT201"]["locked"] != true || b["totalCredits"].(float64) != 12 {
		t.Fatalf("%v", b)
	}
	id, v := regOf(b)
	st, b = stu1.Do("GET", "/v1/me/registration/snapshot", nil)
	expect(t, "snapshot", 200, st, b)
	if n := len(b["offerings"].([]any)); n != 5 || b["creditMax"].(float64) != 18 {
		t.Fatalf("snapshot: %d offerings %v", n, b)
	}

	st, b = stu1.Do("POST", "/v1/me/registrations/"+id+"/lines", map[string]any{"offeringId": ids["CSC211 G1"], "version": v})
	expect(t, "clash", 422, st, b)
	if errCode(b) != "registration.clash" {
		t.Fatalf("%v", b)
	}
	st, b = stu1.Do("POST", "/v1/me/registrations/"+id+"/lines", map[string]any{"offeringId": ids["CSC201 G2"], "version": v})
	expect(t, "switch group", 200, st, b)
	_, v = regOf(b)
	st, b = stu1.Do("POST", "/v1/me/registrations/"+id+"/lines", map[string]any{"offeringId": ids["CSC211 G1"], "version": v})
	expect(t, "add elective", 200, st, b)
	_, v = regOf(b)
	if lines(b)["CSC201"]["group"] != "G2" || b["totalCredits"].(float64) != 17 {
		t.Fatalf("%v", b)
	}
	st, b = stu1.Do("DELETE", fmt.Sprintf("/v1/me/registrations/%s/lines/%s?version=%d", id, ids["MAT201 G1"], v), nil)
	expect(t, "remove required", 422, st, b)
	st, b = stu1.Do("POST", "/v1/me/registrations/"+id+"/lines", map[string]any{"offeringId": ids["CSC221 G1"], "version": v})
	expect(t, "add a second elective", 200, st, b)
	_, v = regOf(b)

	// over the 18-credit maximum: submit refuses and keeps the draft
	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/submit", "stu1-submit-1", map[string]any{"version": v})
	expect(t, "over max", 422, st, b)
	if errCode(b) != "registration.credits_out_of_range" {
		t.Fatalf("%v", b)
	}
	st, b = stu1.Do("DELETE", fmt.Sprintf("/v1/me/registrations/%s/lines/%s?version=%d", id, ids["CSC221 G1"], v), nil)
	expect(t, "remove elective", 200, st, b)
	_, v = regOf(b)

	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/submit", "stu1-submit-2", map[string]any{"version": v})
	expect(t, "submit", 200, st, b)
	reg := b["registration"].(map[string]any)
	ref := reg["reference"].(string)
	if reg["status"] != "registered" || ref != "REG-2026S1-000001" {
		t.Fatalf("%v", reg)
	}
	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/submit", "stu1-submit-2", map[string]any{"version": v})
	expect(t, "replay", 200, st, b)
	if b["registration"].(map[string]any)["reference"] != ref {
		t.Fatalf("replay: %v", b)
	}
	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/submit", "stu1-submit-3", map[string]any{"version": version(reg)})
	expect(t, "submit twice", 409, st, b)

	// CSC201 G1 holds one student: stu2 takes it, then it's full
	stu2 := r.stu["stu2"]
	st, b = stu2.Do("GET", "/v1/me/registration", nil)
	expect(t, "stu2 draft", 200, st, b)
	id2, v2 := regOf(b)
	if lines(b)["CSC201"]["offeringId"] != ids["CSC201 G1"] {
		t.Fatalf("stu2 prefill: %v", b)
	}
	st, b = r.keyed(stu2, "/v1/me/registrations/"+id2+"/submit", "stu2-submit-0", map[string]any{"version": v2 + 5})
	expect(t, "stale", 409, st, b)
	st, b = r.keyed(stu2, "/v1/me/registrations/"+id2+"/submit", "stu2-submit-1", map[string]any{"version": v2})
	expect(t, "stu2 submit", 200, st, b)
	st, b = r.hod.Do("GET", "/v1/offerings/"+ids["CSC201 G1"], nil)
	expect(t, "CSC201 G1", 200, st, b)
	if b["seatsLeft"].(float64) != 0 {
		t.Fatalf("seats: %v", b)
	}
	st, b = r.stu["stu4"].Do("GET", "/v1/me/registration", nil)
	expect(t, "stu4 draft", 200, st, b)
	if lines(b)["CSC201"]["offeringId"] != ids["CSC201 G2"] {
		t.Fatalf("stu4 should get G2, G1 is full: %v", b)
	}

	// stu3 has a fee hold: the draft opens but submit is blocked
	st, b = r.stu["stu3"].Do("GET", "/v1/me/registration", nil)
	expect(t, "stu3 draft", 200, st, b)
	id3, v3 := regOf(b)
	if b["eligibility"].(map[string]any)["allowed"] != false {
		t.Fatalf("stu3 eligibility: %v", b)
	}
	st, b = r.keyed(r.stu["stu3"], "/v1/me/registrations/"+id3+"/submit", "stu3-submit-1", map[string]any{"version": v3})
	expect(t, "hold", 409, st, b)
	if c := gateCodes(b); len(c) != 1 || c[0] != "hold.registration" {
		t.Fatalf("gates: %v", c)
	}

	// the lecturer reads the class list; another HOD can't
	st, b = r.lecturer.Do("GET", "/v1/offerings/"+ids["CSC201 G2"]+"/class-list", nil)
	expect(t, "class list", 200, st, b)
	if cl := items(b); len(cl) != 1 || cl[0]["matricule"] != "25SC0001" {
		t.Fatalf("%v", b)
	}
	st, _ = r.hodMat.Do("GET", "/v1/offerings/"+ids["CSC201 G2"]+"/class-list", nil)
	expect(t, "MAT HOD on a CSC class list", 403, st, nil)

	// the board
	st, b = r.registrar.Do("GET", "/v1/semesters/"+r.semester+"/registration/progress", nil)
	expect(t, "board", 200, st, b)
	tot := b["totals"].(map[string]any)
	if tot["enrolled"].(float64) != 4 || tot["registered"].(float64) != 2 || tot["draft"].(float64) != 2 || tot["notStarted"].(float64) != 0 {
		t.Fatalf("totals: %v", tot)
	}
	st, b = r.hod.Do("GET", "/v1/semesters/"+r.semester+"/registration/not-registered?programmeId="+r.programme, nil)
	expect(t, "not registered", 200, st, b)
	nr := items(b)
	if len(nr) != 2 || nr[0]["matricule"] != "25SC0003" || len(nr[0]["blocked"].([]any)) != 1 {
		t.Fatalf("%v", nr)
	}
	st, _ = r.stu["stu1"].Do("GET", "/v1/semesters/"+r.semester+"/registration/progress", nil)
	expect(t, "a student on the board", 403, st, nil)

	// add/drop: closed until its window opens
	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/changes", "stu1-change-1", map[string]any{"drop": []string{ids["CSC211 G1"]}, "version": version(reg) + 1})
	expect(t, "add/drop closed", 409, st, b)
	if c := gateCodes(b); c[0] != "window.closed" {
		t.Fatalf("%v", c)
	}
	r.windows(-20, -1, 0, 10)
	st, b = stu1.Do("GET", "/v1/me/registration", nil)
	expect(t, "add/drop page", 200, st, b)
	_, v = regOf(b)
	if b["phase"] != "add_drop" {
		t.Fatalf("%v", b)
	}
	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/changes", "stu1-change-2", map[string]any{"drop": []string{ids["MAT201 G1"]}, "version": v})
	expect(t, "drop required", 422, st, b)
	st, b = r.keyed(stu1, "/v1/me/registrations/"+id+"/changes", "stu1-change-3",
		map[string]any{"drop": []string{ids["CSC211 G1"]}, "add": []string{ids["CSC221 G1"]}, "version": v})
	expect(t, "swap electives", 200, st, b)
	if ls := lines(b); ls["CSC221"] == nil || ls["CSC211"] != nil || len(b["changes"].([]any)) != 1 {
		t.Fatalf("%v", b)
	}

	// stu4 missed the window: asks to register late, the Registrar agrees until today
	stu4 := r.stu["stu4"]
	st, b = stu4.Do("GET", "/v1/me/registration", nil)
	expect(t, "stu4 after the window", 200, st, b)
	id4, v4 := regOf(b)
	st, b = stu4.Do("POST", "/v1/me/registrations/"+id4+"/lines", map[string]any{"offeringId": ids["CSC221 G1"], "version": v4})
	expect(t, "draft closed", 409, st, b)
	st, b = stu4.Do("POST", "/v1/me/registration/exceptions", map[string]any{"kind": "late", "reason": "I was in hospital until yesterday"})
	expect(t, "ask late", 201, st, b)
	st, b = stu4.Do("POST", "/v1/me/registration/exceptions", map[string]any{"kind": "late", "reason": "Again, I was in hospital"})
	expect(t, "ask twice", 409, st, b)
	st, b = r.hod.Do("GET", "/v1/semesters/"+r.semester+"/registration/exceptions?kind=late", nil)
	expect(t, "HOD sees the queue", 200, st, b)
	st, b = r.registrar.Do("GET", "/v1/semesters/"+r.semester+"/registration/exceptions?status=pending", nil)
	expect(t, "queue", 200, st, b)
	ex := items(b)
	if len(ex) != 1 || ex[0]["student"].(map[string]any)["matricule"] != "25SC0004" {
		t.Fatalf("%v", ex)
	}
	st, b = r.hod.Do("POST", "/v1/registration-exceptions/"+ex[0]["id"].(string)+"/decision", map[string]any{"version": version(ex[0]),
		"approve": true, "untilOn": day(0).Format(time.DateOnly)})
	expect(t, "HOD can't decide late", 403, st, b)
	st, b = r.registrar.Do("POST", "/v1/registration-exceptions/"+ex[0]["id"].(string)+"/decision", map[string]any{"version": version(ex[0]),
		"approve": true, "untilOn": day(0).Format(time.DateOnly)})
	expect(t, "approve late", 200, st, b)
	st, b = stu4.Do("GET", "/v1/me/registration", nil)
	expect(t, "stu4 late", 200, st, b)
	if b["lateUntil"] == nil || b["eligibility"].(map[string]any)["allowed"] != true {
		t.Fatalf("late: %v", b)
	}

	// and wants 20 credits: the HOD raises the maximum
	st, b = stu4.Do("POST", "/v1/me/registration/exceptions", map[string]any{"kind": "over_credit", "credits": 16, "reason": "Final year"})
	expect(t, "not above max", 422, st, b)
	st, b = stu4.Do("POST", "/v1/me/registration/exceptions", map[string]any{"kind": "over_credit", "credits": 20, "reason": "Catching up a year"})
	expect(t, "ask over-credit", 201, st, b)
	exID, exV := b["id"].(string), version(b)
	st, b = r.registrar.Do("POST", "/v1/registration-exceptions/"+exID+"/decision", map[string]any{"version": exV, "approve": true})
	expect(t, "registrar can't decide credits", 403, st, b)
	st, b = r.hod.Do("POST", "/v1/registration-exceptions/"+exID+"/decision", map[string]any{"version": exV, "approve": true})
	expect(t, "HOD approves", 200, st, b)
	st, b = stu4.Do("GET", "/v1/me/registration", nil) // the new maximum is on the draft (a new version)
	expect(t, "reload", 200, st, b)
	_, v4 = regOf(b)
	for _, o := range []string{"CSC211 G1", "CSC221 G1"} {
		st, b = stu4.Do("POST", "/v1/me/registrations/"+id4+"/lines", map[string]any{"offeringId": ids[o], "version": v4})
		expect(t, "add "+o, 200, st, b)
		_, v4 = regOf(b)
	}
	if b["registration"].(map[string]any)["creditMax"].(float64) != 20 || b["totalCredits"].(float64) != 22 {
		t.Fatalf("%v", b)
	}
	st, b = stu4.Do("DELETE", fmt.Sprintf("/v1/me/registrations/%s/lines/%s?version=%d", id4, ids["CSC211 G1"], v4), nil)
	expect(t, "remove CSC211", 200, st, b)
	_, v4 = regOf(b)
	st, b = r.keyed(stu4, "/v1/me/registrations/"+id4+"/submit", "stu4-submit-1", map[string]any{"version": v4})
	expect(t, "late submit", 200, st, b)
	if b["totalCredits"].(float64) != 17 {
		t.Fatalf("%v", b)
	}

	// the eligibility preview
	st, b = r.stu["stu3"].Do("GET", "/v1/me/eligibility?action=registration.submit", nil)
	expect(t, "eligibility", 200, st, b)
	if c := len(b["blocked"].([]any)); c != 2 {
		t.Fatalf("stu3 after the window: window and hold, got %v", b)
	}

	// withdrawing an offering students are on is refused
	st, b = r.hod.Do("GET", "/v1/offerings/"+ids["CSC221 G1"], nil)
	expect(t, "CSC221 G1", 200, st, b)
	st, b = r.hod.Do("POST", "/v1/offerings/"+ids["CSC221 G1"]+"/withdraw", map[string]any{"version": version(b)})
	expect(t, "withdraw with students", 409, st, b)
}

// Two first visits open one draft; two submits of the same version register once.
func TestRegistrationConcurrency(t *testing.T) {
	r := newRegSchool(t)
	r.offerings()
	r.approve(r.csc)
	r.approve(r.mat)
	stu := r.stu["stu1"]
	var wg sync.WaitGroup
	seen := make([]string, 4)
	for i := range seen {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, b := stu.Do("GET", "/v1/me/registration", nil)
			seen[i], _ = regOf(b)
		}()
	}
	wg.Wait()
	for _, s := range seen[1:] {
		if s == "" || s != seen[0] {
			t.Fatalf("drafts: %v", seen)
		}
	}
	_, b := stu.Do("GET", "/v1/me/registration", nil)
	id, v := regOf(b)
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = r.keyed(stu, "/v1/me/registrations/"+id+"/submit", fmt.Sprintf("race-%d-xxxx", i), map[string]any{"version": v})
		}()
	}
	wg.Wait()
	slices.Sort(codes)
	if codes[0] != 200 || codes[1] != 409 {
		t.Fatalf("submits: %v", codes)
	}
	var registered, events int
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		if err := tx.QueryRow(ctx, `select count(*) from registrations where tenant_id = $1 and status = 'registered'`, tid).Scan(&registered); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select count(*) from outbox_events where tenant_id = $1 and type = 'lifecycle.StudentRegistered.v1'`, tid).Scan(&events)
	})
	if registered != 1 || events != 1 {
		t.Fatalf("registered %d, events %d", registered, events)
	}
}
