//go:build integration

package assessment

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server"
	"unisys/internal/server/servertest"
)

// marksSchool is a throwaway school: faculty SC with department CSC (HOD "hod", Dean "dean"),
// a published year and semester, CSC301 (CA 30 / exam 70) with an approved offering G1 taught
// by "lect", three students registered on it, and the academic rules approved (LMD defaults).
// Marks (M13), deliberations (M15), transcripts (M16) and holds (M17) are on.
type marksSchool struct {
	slug                         string
	semester, offering           string
	students                     []string
	lect, hod, dean, other, regr servertest.Caller
}

func newMarksSchool(t *testing.T, hodTeaches bool) (*marksSchool, *server.App) {
	t.Helper()
	a := servertest.Start(t)
	slug := servertest.ThrowawaySchool(t)
	servertest.AddPeople(t, a, slug, map[string]string{"hod": "", "dean": "", "lect": "", "other": "",
		"stu1": "student", "stu2": "student", "stu3": "student"})
	m := &marksSchool{slug: slug}
	faculty, csc, prog, cv, year, sem, course, off := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		user := func(l string) uuid.UUID { return servertest.SeedID(slug, "user:"+l) }
		person := func(l string) uuid.UUID { return servertest.SeedID(slug, "person:"+l) }
		lecturers := []uuid.UUID{person("lect")}
		if hodTeaches {
			lecturers = append(lecturers, person("hod"))
		}
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M07,M13,M15,M16,M17}', enabled_modules = '{M06,M07,M13,M15,M16,M17}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,$3,$4,$5,'published',1,now())`, year, tid, fmt.Sprintf("%d/%02d", now.Year(), (now.Year()+1)%100),
					now.AddDate(0, -2, 0), now.AddDate(0, 8, 0))
			},
			func() error {
				return exec(`insert into semesters (id, tenant_id, year_id, number, name_en, name_fr, starts_on, ends_on)
					values ($1,$2,$3,1,'First semester','Premier semestre',$4,$5)`, sem, tid, year, now.AddDate(0, -1, 0), now.AddDate(0, 3, 0))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$3,'faculty','SC','Science','Sciences',null),($2,$3,'department','CSC','CS','Info',$1)`, faculty, csc, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$2,0),($1,$3,$3,0),($1,$2,$3,1)`,
					tid, faculty, csc)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, min_semester_credits, max_semester_credits, status, activated_at) values
					($1,$2,$3,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time',6,18,'active',now())`, prog, tid, csc)
			},
			func() error {
				return exec(`insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status,
					submitted_at, approved_at, version) values ($1,$2,$3,$4,1,2020,'x','approved',now(),now(),2)`, cv, tid, prog, csc)
			},
			func() error {
				return exec(`insert into courses (id, tenant_id, department_id, code, title_en, title_fr, credits, lecture_hours,
					tutorial_hours, practical_hours, ca_weight, exam_weight, language, status)
					values ($1,$2,$3,'CSC301','Data Structures','Structures de données',6,30,15,15,30,70,'en','active')`, course, tid, csc)
			},
			func() error {
				return exec(`insert into offerings (id, tenant_id, semester_id, course_id, department_id, group_code, course_code, title_en, title_fr,
					credits, status, version) values ($1,$2,$3,$4,$5,'G1','CSC301','Data Structures','Structures de données',6,'approved',1)`,
					off, tid, sem, course, csc)
			},
			func() error {
				for _, p := range lecturers {
					if err := exec(`insert into offering_lecturers (tenant_id, offering_id, person_id) values ($1,$2,$3)`, tid, off, p); err != nil {
						return err
					}
				}
				return nil
			},
			func() error {
				return exec(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by) values
					($1,$3,$4,'hod','department',$6,'2026-01-01',$4),($2,$3,$5,'dean','faculty',$7,'2026-01-01',$5)`,
					uuid.New(), uuid.New(), tid, user("hod"), user("dean"), csc, faculty)
			},
			func() error {
				for i, u := range []string{"stu1", "stu2", "stu3"} {
					id := servertest.SeedID(slug, "student:"+u)
					m.students = append(m.students, id.String())
					reg := uuid.New()
					if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, user(u)); err != nil {
						return err
					}
					if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
						faculty_id, level, category, status) values ($1,$2,$3,$4,$5,$6,$7,$8,300,'regular','active')`,
						id, tid, person(u), uuid.New(), fmt.Sprintf("25SC%04d", i+1), prog, cv, faculty); err != nil {
						return err
					}
					if err := exec(`insert into registrations (id, tenant_id, student_id, semester_id, programme_id, department_id, faculty_id, level,
						status, credit_min, credit_max, reference, registered_at) values ($1,$2,$3,$4,$5,$6,$7,300,'registered',6,18,$8,now())`,
						reg, tid, id, sem, prog, csc, faculty, fmt.Sprintf("REG-%d", i+1)); err != nil {
						return err
					}
					if err := exec(`insert into registration_lines (tenant_id, registration_id, offering_id, course_id, credits, kind, locked)
						values ($1,$2,$3,$4,6,'required',true)`, tid, reg, off, course); err != nil {
						return err
					}
				}
				return nil
			},
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	m.semester, m.offering = sem.String(), off.String()
	m.lect, m.hod, m.dean = servertest.As(t, a, slug, "lect"), servertest.As(t, a, slug, "hod"), servertest.As(t, a, slug, "dean")
	m.other, m.regr = servertest.As(t, a, slug, "other"), servertest.As(t, a, slug, "registrar")

	// The academic rules: the LMD defaults, approved at once while onboarding.
	st, r := m.regr.Do("POST", "/v1/academic-rules", map[string]any{"fromYear": now.Year(), "start": "defaults"})
	if st != 201 {
		t.Fatalf("rules: %d %v", st, r)
	}
	if st, b := m.regr.Do("POST", "/v1/academic-rules/"+r["id"].(string)+"/submit", map[string]any{"version": 1}); st != 200 || b["status"] != "approved" {
		t.Fatalf("rules submit: %d %v", st, b)
	}
	return m, a
}

func ver(b map[string]any) int { n, _ := b["version"].(float64); return int(n) }

func problems(b map[string]any) []string {
	var out []string
	for _, p := range b["problems"].([]any) {
		out = append(out, p.(map[string]any)["code"].(string))
	}
	return out
}

func row(b map[string]any, student string) map[string]any {
	for _, r := range b["rows"].([]any) {
		if m := r.(map[string]any); m["studentId"] == student {
			return m
		}
	}
	return nil
}

// M13 and A-19: the lecturer opens the sheet, sets CA items, enters marks (ABS, EXC, out of
// range), submits once complete; the HOD returns then approves; the Dean approves; nobody else
// enters or decides; the sheets show in the right Inboxes.
func TestMarksSheetChain(t *testing.T) {
	m, _ := newMarksSchool(t, false)
	s1, s2, s3 := m.students[0], m.students[1], m.students[2]

	// Before its lecturer opens it, the HOD sees "not started"; someone outside sees nothing.
	if st, b := m.hod.Do("GET", "/v1/offerings/"+m.offering+"/marks", nil); st != 404 || b["code"] != "marks.not_found" {
		t.Fatalf("hod before open: %d %v", st, b)
	}
	if st, b := m.other.Do("GET", "/v1/offerings/"+m.offering+"/marks", nil); st != 403 {
		t.Fatalf("outsider: %d %v", st, b)
	}
	st, b := m.hod.Do("GET", "/v1/marks-sheets?semesterId="+m.semester, nil)
	if st != 200 || b["counts"].(map[string]any)["not_started"] != 1.0 {
		t.Fatalf("progress before: %d %v", st, b)
	}

	// The lecturer opens it: CA 30 / exam 70 from the course, one row per registered student.
	st, sheet := m.lect.Do("GET", "/v1/offerings/"+m.offering+"/marks", nil)
	if st != 200 || sheet["caWeight"] != 30.0 || sheet["examWeight"] != 70.0 || len(sheet["rows"].([]any)) != 3 ||
		sheet["rights"].(map[string]any)["enter"] != true || sheet["graded"] != true {
		t.Fatalf("open: %d %v", st, sheet)
	}
	id := sheet["id"].(string)
	items := []map[string]any{{"code": "TEST", "name": "Test", "max": "10"}, {"code": "TP", "name": "Practical", "max": "10"}}
	if st, b = m.lect.Do("PUT", "/v1/marks-sheets/"+id+"/items", map[string]any{"version": 1, "items": items}); st != 200 {
		t.Fatalf("items: %d %v", st, b)
	}
	if got := problems(b); len(got) != 2 || got[0] != "ca_items_total" || got[1] != "missing_marks" {
		t.Fatalf("problems: %v", got)
	}
	if st, b := m.hod.Do("POST", "/v1/marks-sheets/"+id+"/marks", map[string]any{"entries": []any{map[string]any{"studentId": s1, "item": "TEST", "score": "5"}}}); st != 403 {
		t.Fatalf("HOD entering marks: %d %v", st, b)
	}
	items = append(items, map[string]any{"code": "PROJ", "name": "Project", "max": "10"})
	if st, b := m.lect.Do("PUT", "/v1/marks-sheets/"+id+"/items", map[string]any{"version": 2, "items": items}); st != 200 || len(b["items"].([]any)) != 3 {
		t.Fatalf("three items: %d %v", st, b)
	}

	enter := func(entries ...map[string]any) (int, map[string]any) {
		list := make([]any, 0, len(entries))
		for _, e := range entries {
			list = append(list, e)
		}
		return m.lect.Do("POST", "/v1/marks-sheets/"+id+"/marks", map[string]any{"entries": list})
	}
	cell := func(student, item, score string) map[string]any {
		return map[string]any{"studentId": student, "item": item, "score": score}
	}
	if st, b := enter(cell(s1, "TP", "14")); st != 422 || b["code"] != "marks.out_of_range" {
		t.Fatalf("out of range: %d %v", st, b)
	}
	if st, b := enter(cell(s1, "", "75")); st != 422 || b["code"] != "marks.out_of_range" {
		t.Fatalf("exam over 70: %d %v", st, b)
	}
	if st, b := enter(cell(uuid.NewString(), "TP", "5")); st != 422 || b["code"] != "marks.not_registered" {
		t.Fatalf("not registered: %d %v", st, b)
	}
	st, b = enter(cell(s1, "TEST", "7.5"), cell(s1, "TP", "7"), cell(s1, "PROJ", "6.5"), cell(s1, "", "41.5"),
		cell(s2, "TEST", "8"), map[string]any{"studentId": s2, "item": "TP", "flag": "ABS"}, cell(s2, "PROJ", "9"), cell(s2, "", "52"),
		cell(s3, "TEST", "3"), cell(s3, "TP", "4"), cell(s3, "PROJ", "2"))
	if st != 200 {
		t.Fatalf("enter: %d %v", st, b)
	}
	if r := row(b, s1); r["ca"] != "21" || r["total"] != "62.5" || r["grade"] != "B" || r["outcome"] != "passed" {
		t.Fatalf("s1: %v", r)
	}
	if r := row(b, s2); r["ca"] != "17" || r["total"] != "69" || r["grade"] != "B" {
		t.Fatalf("s2 (TP absent counts 0): %v", r)
	}
	if got := problems(b); len(got) != 1 || got[0] != "missing_marks" {
		t.Fatalf("one exam missing: %v", got)
	}
	if st, b := m.lect.Do("POST", "/v1/marks-sheets/"+id+"/submit", map[string]any{"version": ver(b)}); st != 409 || b["code"] != "marks.checks_failed" {
		t.Fatalf("submit incomplete: %d %v", st, b)
	}
	if st, b = enter(map[string]any{"studentId": s3, "item": "", "flag": "EXC"}); st != 200 || len(problems(b)) != 0 ||
		b["summary"].(map[string]any)["excused"] != 1.0 || b["summary"].(map[string]any)["complete"] != 2.0 {
		t.Fatalf("complete: %d %v", st, b)
	}

	// Submit: to the HOD (who didn't enter marks). Locked for the lecturer.
	if st, b = m.lect.Do("POST", "/v1/marks-sheets/"+id+"/submit", map[string]any{"version": ver(b)}); st != 200 || b["status"] != "at_hod" {
		t.Fatalf("submit: %d %v", st, b)
	}
	if st, b2 := enter(cell(s1, "TEST", "8")); st != 409 || b2["code"] != "marks.locked" {
		t.Fatalf("enter after submit: %d %v", st, b2)
	}
	if !inInbox(t, m.hod, id) || inInbox(t, m.dean, id) || inInbox(t, m.lect, id) {
		t.Fatal("inbox at the HOD step")
	}
	if st, b2 := m.dean.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)}); st != 403 {
		t.Fatalf("Dean before the HOD: %d %v", st, b2)
	}

	// The HOD returns it with a comment; the lecturer resubmits; the HOD then the Dean approve.
	if st, b2 := m.hod.Do("POST", "/v1/marks-sheets/"+id+"/return", map[string]any{"version": ver(b)}); st != 422 {
		t.Fatalf("return without comment: %d %v", st, b2)
	}
	if st, b = m.hod.Do("POST", "/v1/marks-sheets/"+id+"/return", map[string]any{"version": ver(b), "comment": "Check s3's TP"}); st != 200 ||
		b["status"] != "draft" || b["returnComment"] != "Check s3's TP" {
		t.Fatalf("return: %d %v", st, b)
	}
	_, b = m.lect.Do("POST", "/v1/marks-sheets/"+id+"/submit", map[string]any{"version": ver(b)})
	if st, b = m.hod.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)}); st != 200 || b["status"] != "at_dean" {
		t.Fatalf("HOD approves: %d %v", st, b)
	}
	if !inInbox(t, m.dean, id) || inInbox(t, m.hod, id) {
		t.Fatal("inbox at the Dean step")
	}
	if st, b = m.dean.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)}); st != 200 || b["status"] != "approved" ||
		len(b["decisions"].([]any)) != 5 {
		t.Fatalf("Dean approves: %d %v", st, b)
	}
	if st, b = m.hod.Do("GET", "/v1/marks-sheets?semesterId="+m.semester, nil); st != 200 || b["counts"].(map[string]any)["approved"] != 1.0 {
		t.Fatalf("progress after: %d %v", st, b)
	}
	if st, b = m.lect.Do("GET", "/v1/marks-sheets?semesterId="+m.semester+"&mine=true", nil); st != 200 || len(b["items"].([]any)) != 1 {
		t.Fatalf("my sheets: %d %v", st, b)
	}
}

// The HOD who taught the group entered marks on it: it goes straight to the Dean, the HOD can't
// decide it, and it never shows in their Inbox (BR-ACCESS-001, BR-ASSESS-010).
func TestMarksRoutedToDean(t *testing.T) {
	m, _ := newMarksSchool(t, true)
	_, sheet := m.hod.Do("GET", "/v1/offerings/"+m.offering+"/marks", nil)
	id := sheet["id"].(string)
	_, b := m.hod.Do("PUT", "/v1/marks-sheets/"+id+"/items", map[string]any{"version": 1, "items": []any{map[string]any{"code": "CA", "name": "CA", "max": "30"}}})
	var entries []any
	for _, s := range m.students {
		entries = append(entries, map[string]any{"studentId": s, "item": "CA", "score": "20"}, map[string]any{"studentId": s, "item": "", "score": "40"})
	}
	if st, b2 := m.hod.Do("POST", "/v1/marks-sheets/"+id+"/marks", map[string]any{"entries": entries}); st != 200 || len(problems(b2)) != 0 {
		t.Fatalf("hod enters: %d %v", st, b2)
	}
	st, b := m.lect.Do("POST", "/v1/marks-sheets/"+id+"/submit", map[string]any{"version": ver(b)})
	if st != 200 || b["status"] != "at_dean" || b["decisions"].([]any)[1].(map[string]any)["outcome"] != "routed" {
		t.Fatalf("routed: %d %v", st, b)
	}
	_, view := m.hod.Do("GET", "/v1/marks-sheets/"+id, nil)
	if r := view["rights"].(map[string]any); r["approve"] != false || r["why"] != "own_marks" {
		t.Fatalf("hod rights: %v", r)
	}
	if inInbox(t, m.hod, id) || !inInbox(t, m.dean, id) {
		t.Fatal("inbox")
	}
	if st, b := m.dean.Do("POST", "/v1/marks-sheets/"+id+"/approve", map[string]any{"version": ver(b)}); st != 200 || b["status"] != "approved" {
		t.Fatalf("dean: %d %v", st, b)
	}
}

func inInbox(t *testing.T, c servertest.Caller, id string) bool {
	t.Helper()
	st, b := c.Do("GET", "/v1/inbox?kind=marks_sheet", nil)
	if st != 200 {
		t.Fatalf("inbox: %d %v", st, b)
	}
	for _, it := range b["items"].([]any) {
		if it.(map[string]any)["id"] == id {
			return true
		}
	}
	return false
}
