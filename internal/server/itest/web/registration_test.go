//go:build integration

package web

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// day is a civil date in the school's time zone (Africa/Douala, UTC+1), offset from today.
func regDay(offset int) time.Time {
	n := time.Now().In(time.FixedZone("WAT", 3600))
	return time.Date(n.Year(), n.Month(), n.Day()+offset, 0, 0, 0, 0, time.UTC)
}

// regWebSchool is a throwaway school like the API test's (internal/server/itest/lifecycle):
// BSc CS level 200, semester 1 with CSC201 and MAT201 core, CSC211 and CSC221 electives (6 to
// 18 credits), the registration window open today and add/drop after it, four enrolled
// students (stu3 with a registration hold). The offerings are approved straight away.
type regWebSchool struct {
	slug               string
	regWindow, addDrop uuid.UUID
	offering           map[string]uuid.UUID // "CSC201 G1" → id
}

func newRegWebSchool(t *testing.T, a *App) regWebSchool {
	t.Helper()
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"stu1": "student", "stu2": "student", "stu3": "student", "stu4": "student"})
	s := regWebSchool{slug: slug, regWindow: uuid.New(), addDrop: uuid.New(), offering: map[string]uuid.UUID{}}
	faculty, csc, mat := uuid.New(), uuid.New(), uuid.New()
	prog, version, year, sem := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	type course struct {
		id      uuid.UUID
		dept    uuid.UUID
		credits int
	}
	courses := map[string]course{"CSC201": {uuid.New(), csc, 6}, "CSC211": {uuid.New(), csc, 5}, "CSC221": {uuid.New(), csc, 5},
		"MAT201": {uuid.New(), mat, 6}}
	// group → weekly slot (day, start hour); CSC211 G1 clashes with CSC201 G1
	plan := []struct {
		code, group string
		day, from   int
	}{{"CSC201", "G1", 1, 8}, {"CSC201", "G2", 2, 8}, {"CSC211", "G1", 1, 9}, {"CSC221", "G1", 4, 14}, {"MAT201", "G1", 3, 8}}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		user := func(login string) uuid.UUID { return seedID(slug, "user:"+login) }
		person := func(login string) uuid.UUID { return seedID(slug, "person:"+login) }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M07,M17}', enabled_modules = '{M06,M07,M17}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,'2026/27',$3,$4,'published',1,now())`, year, tid, regDay(-60), regDay(300))
			},
			func() error {
				return exec(`insert into semesters (id, tenant_id, year_id, number, name_en, name_fr, starts_on, ends_on)
					values ($1,$2,$3,1,'First semester','Premier semestre',$4,$5)`, sem, tid, year, regDay(-30), regDay(120))
			},
			func() error {
				return exec(`insert into calendar_windows (id, tenant_id, semester_id, type, starts_on, ends_on) values
					($1,$3,$4,'course_registration',$5,$6),($2,$3,$4,'add_drop',$7,$8)`,
					s.regWindow, s.addDrop, tid, sem, regDay(-5), regDay(5), regDay(6), regDay(20))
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
				for _, p := range plan {
					c, id := courses[p.code], uuid.New()
					s.offering[p.code+" "+p.group] = id
					if err := exec(`insert into offerings (id, tenant_id, semester_id, course_id, department_id, group_code, course_code, title_en,
						title_fr, credits, status, decided_at) values ($1,$2,$3,$4,$5,$6,$7,$7,$7,$8,'approved',now())`,
						id, tid, sem, c.id, c.dept, p.group, p.code, c.credits); err != nil {
						return err
					}
					if err := exec(`insert into offering_slots (tenant_id, offering_id, day, starts_at, ends_at) values ($1,$2,$3,$4,$5)`,
						tid, id, p.day, fmt.Sprintf("%02d:00", p.from), fmt.Sprintf("%02d:00", p.from+2)); err != nil {
						return err
					}
				}
				return nil
			},
			func() error {
				for i, u := range []string{"stu1", "stu2", "stu3", "stu4"} {
					id := seedID(slug, "student:"+u)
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
					values ($1,$2,$3,'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment','x:1','active',now())`, uuid.New(), tid, seedID(slug, "student:stu3"))
			},
		}
		for _, st := range steps {
			if err := st(); err != nil {
				return err
			}
		}
		return nil
	})
	return s
}

// hidden reads a hidden form field's value from a page.
func hidden(t *testing.T, body, name string) string {
	t.Helper()
	m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no %s field", name)
	}
	return m[1]
}

// S-10 then S-11 through the real router: the prefilled draft, a clash next to the course, an
// elective added, review and submit, the reference; then add/drop switching a group, with the
// diff and the history. A hold shows "Pay instalment"; requests go to the window's queue.
func TestWebCourseRegistration(t *testing.T) {
	a := integrationApp(t)
	s := newRegWebSchool(t, a)
	stu := webSession(t, a, s.slug, "stu1")

	// the draft opens prefilled with the required courses, locked
	st, body, _ := stu.get("/courses/registration")
	if st != 200 || !strings.Contains(body, "Register your courses") || !strings.Contains(body, "CSC201") ||
		!strings.Contains(body, "MAT201") || !strings.Contains(body, "Locked") || !strings.Contains(body, "Courses you can add") ||
		!strings.Contains(body, `href="/courses/registration" aria-current="page"`) {
		t.Fatalf("draft: %d %s", st, body)
	}
	reg, ver := hidden(t, body, "registration"), hidden(t, body, "version")
	form := func(off string) url.Values {
		return url.Values{"registration": {reg}, "version": {ver}, "offering": {off}}
	}

	// a clash shows next to the course, and nothing changes
	st, body, _ = stu.post("/courses/registration/lines", form(s.offering["CSC211 G1"].String()))
	if st != 422 || !strings.Contains(body, "CSC211 clashes with CSC201 on Mon at 08:00") ||
		!strings.Contains(body, `id="offering-`+s.offering["CSC211 G1"].String()+`-error"`) {
		t.Fatalf("clash: %d %s", st, body)
	}
	// an elective goes in; the counter follows
	st, _, to := stu.post("/courses/registration/lines", form(s.offering["CSC221 G1"].String()))
	if st != 303 || to != "/courses/registration?saved=1" {
		t.Fatalf("add: %d %s", st, to)
	}
	_, body, _ = stu.get("/courses/registration?saved=1")
	if !strings.Contains(body, "Saved.") || !strings.Contains(body, "<strong>17</strong>") || !strings.Contains(body, "Within the range allowed") {
		t.Fatalf("after add: %s", body)
	}
	// a stale version is refused and the page shows the draft as it is now
	if st, body, _ := stu.post("/courses/registration/lines/remove", form(s.offering["CSC221 G1"].String())); st != 409 ||
		!strings.Contains(body, "changed in another window") {
		t.Fatalf("stale: %d %s", st, body)
	}

	// review: the final-on-submit notice and a key per page; submit; the reference
	st, body, _ = stu.get("/courses/registration/review")
	if st != 200 || !strings.Contains(body, "Final on submit") {
		t.Fatalf("review: %d %s", st, body)
	}
	submit := url.Values{"registration": {reg}, "version": {hidden(t, body, "version")}, "key": {hidden(t, body, "key")}}
	if st, _, to := stu.post("/courses/registration/submit", submit); st != 303 || to != "/courses/registration/done" {
		t.Fatalf("submit: %d %s", st, to)
	}
	st, body, _ = stu.get("/courses/registration/done")
	if st != 200 || !regexp.MustCompile(`REG-\d{4}S1-\d{6}`).MatchString(body) {
		t.Fatalf("done: %d %s", st, body)
	}
	// submitting again with the same key replays: still registered
	if st, _, to := stu.post("/courses/registration/submit", submit); st != 303 || to != "/courses/registration/done" {
		t.Fatalf("replay: %d %s", st, to)
	}
	if st, _, to := stu.get("/courses/registration/review"); st != 303 || to != "/courses/registration" {
		t.Fatalf("review once registered: %d %s", st, to)
	}

	// a registration hold: the draft is there, and Pay instalment leads to the fees
	if st, body, _ := webSession(t, a, s.slug, "stu3").get("/courses/registration"); st != 200 ||
		!strings.Contains(body, "A registration hold stops you submitting") || !strings.Contains(body, `href="/fees"`) {
		t.Fatalf("hold: %d %s", st, body)
	}

	// add/drop: the registration window closes, add/drop opens
	owner(t, a, s.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		if _, err := tx.Exec(ctx, `update calendar_windows set starts_on = $2, ends_on = $3 where id = $1`, s.regWindow, regDay(-20), regDay(-10)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update calendar_windows set starts_on = $2, ends_on = $3 where id = $1`, s.addDrop, regDay(-2), regDay(5))
		return err
	})
	st, body, _ = stu.get("/courses/registration")
	if st != 200 || !strings.Contains(body, `href="/courses/registration/change"`) || !strings.Contains(body, "No changes yet") {
		t.Fatalf("registered: %d %s", st, body)
	}
	st, body, _ = stu.get("/courses/registration/change")
	if st != 200 || !strings.Contains(body, `name="drop" value="`+s.offering["CSC221 G1"].String()+`"`) ||
		strings.Contains(body, `name="drop" value="`+s.offering["CSC201 G1"].String()+`"`) {
		t.Fatalf("change: %d %s", st, body)
	}
	// switching CSC201 to G2 drops G1 in the same change; the diff shows both
	st, body, _ = stu.get("/courses/registration/change/review?add=" + s.offering["CSC201 G2"].String())
	if st != 200 || !strings.Contains(body, "x-reg__added") || !strings.Contains(body, "x-reg__dropped") ||
		!strings.Contains(body, "Credits: 17 now, 17 after the change") {
		t.Fatalf("diff: %d %s", st, body)
	}
	change := url.Values{"registration": {reg}, "version": {hidden(t, body, "version")}, "key": {hidden(t, body, "key")},
		"add": {s.offering["CSC201 G2"].String()}, "drop": {s.offering["CSC201 G1"].String()}}
	if st, _, to := stu.post("/courses/registration/change", change); st != 303 || to != "/courses/registration?changed=1" {
		t.Fatalf("confirm: %d %s", st, to)
	}
	_, body, _ = stu.get("/courses/registration?changed=1")
	if !strings.Contains(body, "Your changes are registered.") || !strings.Contains(body, "+ CSC201 G2") || !strings.Contains(body, "− CSC201 G1") {
		t.Fatalf("history: %s", body)
	}
	// the history pages in memory: one page has no pager; a page past the end shows the last
	if _, body, _ := stu.get("/courses/registration?page=3"); !strings.Contains(body, "+ CSC201 G2") || strings.Contains(body, `class="c-pager"`) {
		t.Fatalf("history page: %s", body)
	}
	// dropping MAT201 (required) can't even be ticked; forcing it shows the reason next to it
	_, body, _ = stu.get("/courses/registration/change/review?drop=" + s.offering["MAT201 G1"].String())
	bad := url.Values{"registration": {reg}, "version": {hidden(t, body, "version")}, "key": {hidden(t, body, "key")},
		"drop": {s.offering["MAT201 G1"].String()}}
	if st, body, _ := stu.post("/courses/registration/change", bad); st != 422 || !strings.Contains(body, "MAT201 is required") {
		t.Fatalf("locked drop: %d %s", st, body)
	}

	// requests: more credits, with a reason; my requests list it
	stu2 := webSession(t, a, s.slug, "stu2")
	if st, body, _ := stu2.post("/courses/registration/requests", url.Values{"kind": {"over_credit"}, "credits": {"24"}, "reason": {"x"}}); st != 422 ||
		!strings.Contains(body, "Give a reason of 5 to 1000 characters.") {
		t.Fatalf("short reason: %d %s", st, body)
	}
	if st, _, to := stu2.post("/courses/registration/requests", url.Values{"kind": {"over_credit"}, "credits": {"24"},
		"reason": {"Final year project needs one more course"}}); st != 303 || to != "/courses/registration/requests?sent=over_credit" {
		t.Fatalf("ask: %d %s", st, to)
	}
	if st, body, _ := stu2.get("/courses/registration/requests?sent=over_credit"); st != 200 || !strings.Contains(body, "Your request for more credits is sent.") ||
		!strings.Contains(body, "Final year project") || !strings.Contains(body, "Up to 24 credits") || !strings.Contains(body, "Waiting") {
		t.Fatalf("requests: %d %s", st, body)
	}
}
