//go:build integration

package web

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server/servertest"
)

// termSchool is a throwaway school with one faculty (CSC and MAT departments), BSc CS with an
// approved curriculum for level 200 semester 1 (CSC201 core, CSC211 and CSC221 electives), a
// current semester whose registration window is open today, a lecturer on the staff, and four
// enrolled level-200 students; stu3 has a registration hold. Like the lifecycle itests' regSchool.
type termSchool struct {
	t          *testing.T
	a          *App
	slug       string
	semester   string
	programme  string
	csc        uuid.UUID
	regWindow  uuid.UUID
	addDrop    uuid.UUID
	courses    map[string]uuid.UUID
	lecturerID string
	students   map[string]uuid.UUID
}

// civil is a date in the school's time zone (Africa/Douala, UTC+1), offset from today.
func civil(offset int) time.Time {
	n := time.Now().In(time.FixedZone("WAT", 3600))
	return time.Date(n.Year(), n.Month(), n.Day()+offset, 0, 0, 0, 0, time.UTC)
}

func newTermSchool(t *testing.T) *termSchool {
	t.Helper()
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"hod": "", "dean": "", "lect": "",
		"stu1": "student", "stu2": "student", "stu3": "student", "stu4": "student"})
	s := &termSchool{t: t, a: a, slug: slug, courses: map[string]uuid.UUID{}, students: map[string]uuid.UUID{}}
	faculty, csc, mat := uuid.New(), uuid.New(), uuid.New()
	prog, version, year, sem := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s.csc, s.regWindow, s.addDrop = csc, uuid.New(), uuid.New()
	type courseRow struct {
		dept    uuid.UUID
		credits int
		kind    string
	}
	rows := map[string]courseRow{"CSC201": {csc, 6, "core"}, "CSC211": {csc, 5, "elective"}, "CSC221": {csc, 5, "elective"}}
	for code := range rows {
		s.courses[code] = uuid.New()
	}
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
		user := func(login string) uuid.UUID { return seedID(slug, "user:"+login) }
		person := func(login string) uuid.UUID { return seedID(slug, "person:"+login) }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M07,M17,M28}', enabled_modules = '{M06,M07,M17,M28}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
					values ($1,$2,'2026/27',$3,$4,'published',1,now())`, year, tid, civil(-60), civil(300))
			},
			func() error {
				return exec(`insert into semesters (id, tenant_id, year_id, number, name_en, name_fr, starts_on, ends_on)
					values ($1,$2,$3,1,'First semester','Premier semestre',$4,$5)`, sem, tid, year, civil(-30), civil(120))
			},
			func() error {
				return exec(`insert into calendar_windows (id, tenant_id, semester_id, type, starts_on, ends_on) values
					($1,$3,$4,'course_registration',$5,$6),($2,$3,$4,'add_drop',$7,$8)`,
					s.regWindow, s.addDrop, tid, sem, civil(-5), civil(5), civil(6), civil(20))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$4,'faculty','SC','Science','Sciences',null),($2,$4,'department','CSC','Computer Science','Informatique',$1),
					($3,$4,'department','MAT','Maths','Maths',$1)`, faculty, csc, mat, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values
					($1,$2,$2,0),($1,$3,$3,0),($1,$4,$4,0),($1,$2,$3,1),($1,$2,$4,1)`, tid, faculty, csc, mat)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, min_semester_credits, max_semester_credits, status, activated_at) values
					($1,$2,$3,'BSC-CSC','Computer Science','Informatique','licence','BSc','Licence',3,180,'full_time',6,18,'active',now())`, prog, tid, csc)
			},
			func() error {
				for code, c := range rows {
					if err := exec(`insert into courses (id, tenant_id, department_id, code, title_en, title_fr, credits, lecture_hours,
						tutorial_hours, practical_hours, ca_weight, exam_weight, language, status)
						values ($1,$2,$3,$4,$4,$4,$5,30,15,15,30,70,'en','active')`, s.courses[code], tid, c.dept, code, c.credits); err != nil {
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
				for code, c := range rows {
					var group *string
					if c.kind == "elective" {
						g := "A"
						group = &g
					}
					if err := exec(`insert into curriculum_entries (tenant_id, version_id, course_id, level, semester, kind, group_code, course_code, credits)
						values ($1,$2,$3,2,1,$4,$5,$6,$7)`, tid, version, s.courses[code], c.kind, group, code, c.credits); err != nil {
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
				return exec(`insert into staff_members (tenant_id, person_id, staff_number, contract, email) values ($1,$2,'ST001','permanent','lect@test.localhost')`,
					tid, person("lect"))
			},
			func() error {
				for i, u := range []string{"stu1", "stu2", "stu3", "stu4"} {
					id := seedID(slug, "student:"+u)
					s.students[u] = id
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
					values ($1,$2,$3,'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment','x:1','active',now())`, uuid.New(), tid, s.students["stu3"])
			},
		}
		for _, step := range steps {
			if err := step(); err != nil {
				return err
			}
		}
		return nil
	})
	s.semester, s.programme = sem.String(), prog.String()
	s.lecturerID = seedID(slug, "person:lect").String()
	return s
}

// closeWindow moves the registration window into the past, so a student can ask to register late.
func (s *termSchool) closeWindow() {
	owner(s.t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `update calendar_windows set starts_on = $2, ends_on = $3 where id = $1`, s.regWindow, civil(-20), civil(-10))
		return err
	})
}

func (s *termSchool) page(more ...string) string {
	q := url.Values{"semester": {s.semester}, "dept": {s.csc.String()}}
	for i := 0; i+1 < len(more); i += 2 {
		q.Set(more[i], more[i+1])
	}
	return "/admin/offerings?" + q.Encode()
}

func (s *termSchool) form(kv ...string) url.Values {
	f := url.Values{"semester": {s.semester}, "dept": {s.csc.String()}}
	for i := 0; i+1 < len(kv); i += 2 {
		f.Add(kv[i], kv[i+1])
	}
	return f
}

// offeringIDs reads the department's offerings through the API: id and version by "CODE GROUP".
func (s *termSchool) offeringIDs() map[string][2]string {
	st, b := servertest.As(s.t, s.a, s.slug, "hod").Do("GET", "/v1/semesters/"+s.semester+"/offerings?departmentId="+s.csc.String(), nil)
	if st != 200 {
		s.t.Fatalf("list offerings: %d %v", st, b)
	}
	out := map[string][2]string{}
	list, _ := b["items"].([]any)
	for _, x := range list {
		o := x.(map[string]any)
		out[o["courseCode"].(string)+" "+o["group"].(string)] = [2]string{o["id"].(string), strconv.Itoa(int(o["version"].(float64)))}
	}
	return out
}

func mustStatus(t *testing.T, what string, st, want int, body string) {
	t.Helper()
	if st != want {
		t.Fatalf("%s: %d, want %d\n%s", what, st, want, clip(body))
	}
}

func contains(t *testing.T, what, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Fatalf("%s: missing %q\n%s", what, w, clip(body))
		}
	}
}

func clip(s string) string {
	if i := strings.Index(s, `<main`); i > 0 {
		s = s[i:]
	}
	if len(s) > 3000 {
		return s[:3000]
	}
	return s
}

// A-15 in the web app (Paper P4-15): the HOD starts from the curriculum, assigns lecturers and
// slots in the drawer, adds a group and submits; the Dean returns, then approves; the class list.
// Then A-17 (P4-17): the board shows the counts, who hasn't registered and why, and the
// Registrar approves a late registration from the exceptions queue.
func TestWebOfferingsAndWindow(t *testing.T) {
	s := newTermSchool(t)
	hod, dean, registrar := webSession(t, s.a, s.slug, "hod"), webSession(t, s.a, s.slug, "dean"), webSession(t, s.a, s.slug, "registrar")

	// Nothing yet: the HOD can start from the curriculum; the Dean can't.
	st, body, _ := hod.get(s.page())
	mustStatus(t, "hod page", st, 200, body)
	contains(t, "hod page", body, "Course offerings", "Start from curriculum", "No offerings yet")
	_, body, _ = dean.get(s.page())
	if strings.Contains(body, "Start from curriculum") {
		t.Fatal("the Dean doesn't draft offerings")
	}

	st, _, to := hod.post("/admin/offerings/start", s.form())
	if st != 303 || !strings.Contains(to, "done=started") || !strings.Contains(to, "n=3") {
		t.Fatalf("start: %d %s", st, to)
	}
	_, body, _ = hod.get(to)
	contains(t, "drafted", body, "3 offerings drafted from the curriculum", "CSC201", "Needs lecturer", "Submit to the Dean")

	// Submitting without lecturers stays on the page with the reason.
	st, body, _ = hod.post("/admin/offerings/submit", s.form())
	mustStatus(t, "submit without lecturers", st, 422, body)
	contains(t, "submit without lecturers", body, "Every offering needs a lecturer")

	// The drawer: find a lecturer (keeps what was typed), then save lecturer, capacity and slots.
	ids := s.offeringIDs()
	csc201 := ids["CSC201 G1"]
	st, body, _ = hod.get(s.page("edit", csc201[0]))
	mustStatus(t, "edit drawer", st, 200, body)
	contains(t, "edit drawer", body, "CSC201 · CSC201 · G1", `name="slotStart"`)
	search := s.form("id", csc201[0], "version", csc201[1], "group", "G1", "capacity", "40", "who", "lect", "do", "search",
		"slotDay", "1", "slotStart", "08:00", "slotEnd", "10:00")
	st, body, _ = hod.post("/admin/offerings/save", search)
	mustStatus(t, "find lecturer", st, 200, body)
	contains(t, "find lecturer", body, "lect Test", `value="40"`, `value="08:00"`)
	bad := s.form("id", csc201[0], "version", csc201[1], "group", "G1", "capacity", "lots", "do", "save")
	st, body, _ = hod.post("/admin/offerings/save", bad)
	mustStatus(t, "bad capacity", st, 422, body)
	contains(t, "bad capacity", body, "A whole number from 1 to 5000")
	for _, key := range []string{"CSC201 G1", "CSC211 G1", "CSC221 G1"} {
		o := ids[key]
		f := s.form("id", o[0], "version", o[1], "group", "G1", "capacity", "40", "lecturer", s.lecturerID, "do", "save",
			"slotDay", "1", "slotStart", "08:00", "slotEnd", "10:00", "slotDay", "3", "slotStart", "", "slotEnd", "")
		if key == "CSC211 G1" {
			f.Set("slotDay", "2")
		}
		if st, body, to := hod.post("/admin/offerings/save", f); st != 303 || !strings.Contains(to, "done=saved") {
			t.Fatalf("save %s: %d %s\n%s", key, st, to, clip(body))
		}
	}
	// A second group of CSC201.
	add := s.form("course", s.courses["CSC201"].String(), "group", "G2", "lecturer", s.lecturerID, "do", "save",
		"slotDay", "4", "slotStart", "14:00", "slotEnd", "16:00")
	if st, body, to := hod.post("/admin/offerings/save", add); st != 303 || !strings.Contains(to, "done=created") {
		t.Fatalf("add group: %d %s\n%s", st, to, clip(body))
	}
	again := s.form("course", s.courses["CSC201"].String(), "group", "G2", "lecturer", s.lecturerID, "do", "save")
	st, body, _ = hod.post("/admin/offerings/save", again)
	mustStatus(t, "same group twice", st, 422, body)

	st, _, to = hod.post("/admin/offerings/submit", s.form())
	if st != 303 || !strings.Contains(to, "done=submitted") || !strings.Contains(to, "n=4") {
		t.Fatalf("submit: %d %s", st, to)
	}

	// The Dean: four waiting; a return needs a comment; then approve.
	_, body, _ = dean.get(s.page())
	contains(t, "dean", body, "4 offerings are waiting for your approval", "Approve 4")
	_, body, _ = hod.get(s.page())
	if strings.Contains(body, "Approve 4") {
		t.Fatal("the HOD doesn't approve")
	}
	st, body, _ = dean.post("/admin/offerings/decision", s.form("decision", "return"))
	mustStatus(t, "return without comment", st, 422, body)
	contains(t, "return without comment", body, "Say what needs to change")
	if st, _, to := dean.post("/admin/offerings/decision", s.form("decision", "return", "comment", "Split CSC201 differently")); st != 303 || !strings.Contains(to, "done=returned") {
		t.Fatalf("return: %d %s", st, to)
	}
	_, body, _ = hod.get(s.page())
	contains(t, "returned", body, "Returned by the Dean", "Split CSC201 differently")
	if st, _, to := hod.post("/admin/offerings/submit", s.form()); st != 303 || !strings.Contains(to, "done=submitted") {
		t.Fatalf("submit again: %d %s", st, to)
	}
	if st, _, to := dean.post("/admin/offerings/decision", s.form("decision", "approve")); st != 303 || !strings.Contains(to, "done=approved") {
		t.Fatalf("approve: %d %s", st, to)
	}
	_, body, _ = hod.get(s.page("show", "approved"))
	contains(t, "approved", body, "Approved", "Class list", "Withdraw", "4 offerings match", "1–4 of 4", `class="c-dropdown c-filterbtn"`, "Tuesday")
	// The records table: a day filter is a chip; the tabs and the search keep it.
	_, body, _ = hod.get(s.page("show", "approved", "day", "2"))
	contains(t, "day filter", body, "Day is", "Tuesday", "1 offering matches", "CSC211", "1–1 of 1",
		`href="/admin/offerings?dept=`+s.csc.String()+`&amp;semester=`+s.semester+`&amp;show=approved"`,
		`href="/admin/offerings?day=2&amp;dept=`+s.csc.String()+`&amp;semester=`+s.semester+`"`,
		`name="day" value="2"`)
	if strings.Contains(body, "CSC221") {
		t.Fatal("CSC221 isn't on Tuesday")
	}
	_, body, _ = hod.get(s.page("q", "CSC22", "lecturer", s.lecturerID))
	contains(t, "search and lecturer", body, "CSC221", "Lecturer is", "lect Test", "1 offering matches")
	_, body, _ = hod.get(s.page("lecturer", "none"))
	contains(t, "no lecturer", body, "Lecturer is", "No lecturer", "No offering matches")

	// An approved offering keeps its group and slots: the drawer shows them read-only.
	ids = s.offeringIDs()
	_, body, _ = hod.get(s.page("edit", ids["CSC201 G1"][0]))
	contains(t, "approved drawer", body, "only the lecturers and the capacity can change", `type="hidden" name="slotStart" value="08:00"`)
	f := s.form("id", ids["CSC201 G1"][0], "version", ids["CSC201 G1"][1], "published", "1", "group", "G1", "capacity", "60",
		"lecturer", s.lecturerID, "slotDay", "1", "slotStart", "08:00", "slotEnd", "10:00", "do", "save")
	if st, body, to := hod.post("/admin/offerings/save", f); st != 303 {
		t.Fatalf("approved capacity: %d %s\n%s", st, to, clip(body))
	}

	// The class list: nobody registered yet.
	st, body, _ = dean.get("/admin/offerings/" + ids["CSC201 G1"][0] + "/class-list")
	mustStatus(t, "class list", st, 200, body)
	contains(t, "class list", body, "Class list", "Nobody registered yet", `type="search" name="q"`, "0 students match", "0–0 of 0")

	// Withdraw the second group (nobody on it).
	g2 := ids["CSC201 G2"]
	_, body, _ = hod.get(s.page("withdraw", g2[0]))
	contains(t, "withdraw dialog", body, "Withdraw CSC201 G2?")
	if st, _, to := hod.post("/admin/offerings/"+g2[0]+"/withdraw", s.form("version", g2[1])); st != 303 || !strings.Contains(to, "done=withdrawn") {
		t.Fatalf("withdraw: %d %s", st, to)
	}

	// A-17: one student registers through the API, so the board has every kind of count.
	stu1 := servertest.As(t, s.a, s.slug, "stu1")
	if st, b := stu1.Do("GET", "/v1/me/registration", nil); st != 200 {
		t.Fatalf("open draft: %d %v", st, b)
	}
	board := "/admin/registration?semester=" + s.semester
	for _, who := range []browser{registrar, hod, dean} {
		st, body, _ = who.get(board)
		mustStatus(t, "board", st, 200, body)
		contains(t, "board", body, "Registration at a glance", "BSC-CSC", "Level 200", "Who hasn&#39;t registered", "Open")
	}
	if st, _, _ := webSession(t, s.a, s.slug, "stu2").get(board); st != 403 {
		t.Fatalf("a student on the board: %d", st)
	}
	nr := "/admin/registration/not-registered?semester=" + s.semester + "&programme=" + s.programme + "&level=200"
	st, body, _ = registrar.get(nr)
	mustStatus(t, "not registered", st, 200, body)
	contains(t, "not registered", body, "25SC0001", "25SC0003", "In draft", "Not started",
		"4 students match", "1–4 of 4", "Level is", ">Level 200<",
		`href="/admin/registration/not-registered?programme=`+s.programme+`&amp;semester=`+s.semester+`"`, // the level chip
		`href="/admin/registration/not-registered?level=200&amp;programme=`+s.programme+`&amp;semester=`+s.semester+`&amp;state=started"`)
	// Paged in the query: the draft tab, a search, a page past the end.
	_, body, _ = registrar.get(nr + "&state=started")
	contains(t, "in draft", body, "25SC0001", "1 student matches", "1–1 of 1", `name="state" value="started"`)
	if strings.Contains(body, "25SC0002") {
		t.Fatal("stu2 hasn't started")
	}
	_, body, _ = registrar.get(nr + "&state=not_started&q=25SC0003")
	contains(t, "search", body, "25SC0003", "1 student matches")
	if strings.Contains(body, "25SC0004") {
		t.Fatal("search")
	}
	_, body, _ = registrar.get(nr + "&q=nobody")
	contains(t, "no match", body, "No student matches", "0 students match")
	_, body, _ = registrar.get(nr + "&page=7")
	contains(t, "past the end", body, "25SC0004", "1–4 of 4")

	// The Registrar approves a late registration, with its last day.
	s.closeWindow()
	st, b := servertest.As(t, s.a, s.slug, "stu2").Do("POST", "/v1/me/registration/exceptions", map[string]any{"kind": "late", "reason": "I was in hospital"})
	if st != 201 {
		t.Fatalf("ask late: %d %v", st, b)
	}
	exc := b["id"].(string)
	ex := "/admin/registration/exceptions?semester=" + s.semester
	_, body, _ = hod.get(ex)
	contains(t, "hod queue", body, "I was in hospital")
	if strings.Contains(body, "?decide=") {
		t.Fatal("the HOD doesn't decide late registrations")
	}
	_, body, _ = registrar.get(ex + "&decide=" + exc)
	contains(t, "decide dialog", body, "Last day to register", "I was in hospital")
	st, body, _ = registrar.post("/admin/registration/exceptions/"+exc+"/decide", url.Values{"semester": {s.semester}, "version": {"1"}, "decision": {"refuse"}})
	mustStatus(t, "refuse without note", st, 422, body)
	contains(t, "refuse without note", body, "Say why you refuse")
	st, _, to = registrar.post("/admin/registration/exceptions/"+exc+"/decide", url.Values{"semester": {s.semester}, "version": {"1"},
		"decision": {"approve"}, "until": {civil(3).Format(time.DateOnly)}})
	if st != 303 || !strings.Contains(to, "done=decided") {
		t.Fatalf("approve late: %d %s", st, to)
	}
	_, body, _ = registrar.get(ex + "&status=approved")
	contains(t, "approved queue", body, "I was in hospital", "Approved", "1 request matches", "1–1 of 1")
	_, body, _ = registrar.get(ex + "&status=approved&kind=late&q=hospital")
	contains(t, "filtered queue", body, "I was in hospital", "Request is", "Late registration",
		`href="/admin/registration/exceptions?q=hospital&amp;semester=`+s.semester+`&amp;status=approved"`, // the chip
		`href="/admin/registration/exceptions?kind=late&amp;q=hospital&amp;semester=`+s.semester+`"`)       // the Waiting tab keeps both
	_, body, _ = registrar.get(ex + "&kind=over_credit")
	contains(t, "nothing over-credit", body, "No request matches")
}

// Announcements in the web app (US-M28-06, 08): the HOD's audiences are their department and
// its programmes; send one, see its reach, then retract it.
func TestWebAnnouncements(t *testing.T) {
	s := newTermSchool(t)
	hod, registrar := webSession(t, s.a, s.slug, "hod"), webSession(t, s.a, s.slug, "registrar")

	st, body, _ := hod.get("/admin/announcements/new")
	mustStatus(t, "compose", st, 200, body)
	contains(t, "compose", body, "Department · Computer Science", "Programme · BSC-CSC")
	if strings.Contains(body, "Every student") || strings.Contains(body, "Department · Maths") {
		t.Fatal("the HOD only reaches their department")
	}
	_, body, _ = registrar.get("/admin/announcements/new")
	contains(t, "registrar compose", body, "Every student", "Department · Maths")

	// Outside the HOD's scope: refused on the audience.
	st, body, _ = hod.post("/admin/announcements", url.Values{"audience": {"institution"}, "titleEn": {"Hello"}, "bodyEn": {"Everyone"}})
	mustStatus(t, "outside scope", st, 422, body)
	st, body, _ = hod.post("/admin/announcements", url.Values{"audience": {"department:" + s.csc.String()}, "titleEn": {"Hello"}})
	mustStatus(t, "title without body", st, 422, body)
	contains(t, "title without body", body, "Each language used needs a title")

	st, _, to := hod.post("/admin/announcements", url.Values{"audience": {"department:" + s.csc.String()}, "level": {"200"},
		"titleEn": {"Lab closed Friday"}, "bodyEn": {"The CSC lab is closed on Friday."}, "titleFr": {"Labo fermé vendredi"},
		"bodyFr": {"Le labo est fermé vendredi."}})
	if st != 303 || to != "/admin/announcements?done=sent" {
		t.Fatalf("send: %d %s", st, to)
	}
	_, body, _ = hod.get(to)
	contains(t, "sent", body, "Announcement sent", "Lab closed Friday", "Department · Computer Science · Level 200", `<td class="c-num">4</td>`)

	id := regexp.MustCompile(`retract=([0-9a-f-]{36})`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal("no retract link")
	}
	_, body, _ = hod.get("/admin/announcements?retract=" + id[1])
	contains(t, "retract dialog", body, "Retract “Lab closed Friday”?")
	if st, _, to := hod.post("/admin/announcements/"+id[1]+"/retract", url.Values{"version": {"1"}}); st != 303 || to != "/admin/announcements?done=retracted" {
		t.Fatalf("retract: %d %s", st, to)
	}
	_, body, _ = hod.get("/admin/announcements")
	contains(t, "retracted", body, "Retracted", "1 announcement matches", "1–1 of 1", `class="c-dropdown c-filterbtn"`)
	_, body, _ = hod.get("/admin/announcements?status=published")
	contains(t, "published tab", body, "No announcement matches")
	_, body, _ = hod.get("/admin/announcements?status=retracted&audience=department&q=lab")
	contains(t, "filtered sent", body, "Lab closed Friday", "Audience is", "Department",
		`href="/admin/announcements?q=lab&amp;status=retracted"`, // the chip
		`href="/admin/announcements?audience=department&amp;q=lab&amp;status=published"`, `name="audience" value="department"`)
	if st, _, _ := hod.post("/admin/announcements/"+id[1]+"/retract", url.Values{"version": {"2"}}); st != 422 {
		t.Fatalf("retract twice: %d", st)
	}
}

// Bulk actions on the offerings (Paper "09 Tables"): the HOD deletes drafts and withdraws approved
// offerings for many rows at once; a stale row is reported by course and group, not changed; the
// Dean, who doesn't manage offerings, gets no bar and can't apply one.
func TestWebOfferingsBulk(t *testing.T) {
	s := newTermSchool(t)
	hod, dean := webSession(t, s.a, s.slug, "hod"), webSession(t, s.a, s.slug, "dean")
	if st, _, to := hod.post("/admin/offerings/start", s.form()); st != 303 || !strings.Contains(to, "n=3") {
		t.Fatalf("start: %d %s", st, to)
	}
	box := func(o [2]string, version string) string { return o[0] + ":" + version }
	ids := s.offeringIDs()

	st, body, _ := hod.get(s.page("done", "started", "n", "3"))
	mustStatus(t, "hod page", st, 200, body)
	contains(t, "hod page", body, `<form class="c-bulk" id="offerings-bulk" method="post" action="/admin/offerings/bulk"`,
		`value="`+box(ids["CSC211 G1"], ids["CSC211 G1"][1])+`" form="offerings-bulk"`, "Delete selected",
		`name="back" value="/admin/offerings?dept=`+s.csc.String()+`&amp;semester=`+s.semester+`"`)
	if _, body, _ := dean.get(s.page()); strings.Contains(body, `id="offerings-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatal("the Dean sees the offerings bulk bar")
	}
	// the Dean can't delete in bulk either
	st, body, _ = dean.post("/admin/offerings/bulk", url.Values{"do": {"delete"}, "back": {s.page()}, "id": {box(ids["CSC211 G1"], ids["CSC211 G1"][1])}})
	mustStatus(t, "dean bulk", st, 200, body)
	contains(t, "dean bulk", body, "1 couldn&#39;t be done", "CSC211 G1")
	if _, ok := s.offeringIDs()["CSC211 G1"]; !ok {
		t.Fatal("the Dean deleted an offering")
	}

	// delete CSC211 and CSC221; CSC221's version is stale
	st, body, _ = hod.post("/admin/offerings/bulk", url.Values{"do": {"delete"}, "back": {s.page()},
		"id": {box(ids["CSC211 G1"], ids["CSC211 G1"][1]), box(ids["CSC221 G1"], "9"), "nonsense"}})
	mustStatus(t, "bulk delete", st, 200, body)
	contains(t, "bulk delete", body, "1 deleted", "1 couldn&#39;t be done", "CSC221 G1", "It changed since you loaded the page")
	ids = s.offeringIDs()
	if _, ok := ids["CSC211 G1"]; ok {
		t.Fatal("CSC211 not deleted")
	}
	if _, ok := ids["CSC221 G1"]; !ok {
		t.Fatal("CSC221 deleted with a stale version")
	}

	// lecturers, a second group, submit, approve: then withdraw in bulk
	for _, key := range []string{"CSC201 G1", "CSC221 G1"} {
		o := ids[key]
		f := s.form("id", o[0], "version", o[1], "group", "G1", "lecturer", s.lecturerID, "do", "save", "slotDay", "1", "slotStart", "08:00", "slotEnd", "10:00")
		if st, body, _ := hod.post("/admin/offerings/save", f); st != 303 {
			t.Fatalf("save %s: %d\n%s", key, st, clip(body))
		}
	}
	add := s.form("course", s.courses["CSC201"].String(), "group", "G2", "lecturer", s.lecturerID, "do", "save")
	if st, body, _ := hod.post("/admin/offerings/save", add); st != 303 {
		t.Fatalf("add group: %d\n%s", st, clip(body))
	}
	if st, _, to := hod.post("/admin/offerings/submit", s.form()); st != 303 || !strings.Contains(to, "n=3") {
		t.Fatalf("submit: %d %s", st, to)
	}
	if st, _, to := dean.post("/admin/offerings/decision", s.form("decision", "approve")); st != 303 || !strings.Contains(to, "done=approved") {
		t.Fatalf("approve: %d %s", st, to)
	}
	ids = s.offeringIDs()
	approved := s.page("show", "approved")
	_, body, _ = hod.get(approved)
	contains(t, "approved tab", body, "Withdraw selected", `value="`+box(ids["CSC201 G2"], ids["CSC201 G2"][1])+`" form="offerings-bulk"`)
	st, body, _ = hod.post("/admin/offerings/bulk", url.Values{"do": {"withdraw"}, "back": {approved},
		"id": {box(ids["CSC201 G2"], ids["CSC201 G2"][1]), box(ids["CSC221 G1"], "1")}})
	mustStatus(t, "bulk withdraw", st, 200, body)
	contains(t, "bulk withdraw", body, "1 withdrawn", "1 couldn&#39;t be done", "CSC221 G1", "It changed since you loaded the page",
		"2 offerings match") // still the approved tab: CSC201 G1 and CSC221 G1
	_, body, _ = hod.get(s.page("show", "withdrawn"))
	contains(t, "withdrawn tab", body, "CSC201", "1 offering matches")
}

// Bulk decisions in the exceptions queue: the Registrar approves late registrations with one last
// day, or refuses them with one note; a missing day or note and a stale request are reported by
// student; the HOD, who doesn't decide late registrations, gets no bar and can't decide them.
func TestWebExceptionsBulk(t *testing.T) {
	s := newTermSchool(t)
	hod, registrar := webSession(t, s.a, s.slug, "hod"), webSession(t, s.a, s.slug, "registrar")
	s.closeWindow()
	exc := map[string]string{}
	for _, who := range []string{"stu1", "stu2", "stu4"} {
		st, b := servertest.As(t, s.a, s.slug, who).Do("POST", "/v1/me/registration/exceptions", map[string]any{"kind": "late", "reason": "Late " + who})
		if st != 201 {
			t.Fatalf("ask late %s: %d %v", who, st, b)
		}
		exc[who] = b["id"].(string)
	}
	ex := "/admin/registration/exceptions?semester=" + s.semester
	if _, body, _ := hod.get(ex); strings.Contains(body, `id="exceptions-bulk"`) || strings.Contains(body, "c-bulk__check") {
		t.Fatal("the HOD sees the exceptions bulk bar")
	}
	st, body, _ := registrar.get(ex + "&done=decided")
	mustStatus(t, "queue", st, 200, body)
	contains(t, "queue", body, `id="exceptions-bulk" method="post" action="/admin/registration/exceptions/bulk"`,
		`value="`+exc["stu1"]+`:1" form="exceptions-bulk"`, `name="until"`, "Approve selected", "Refuse selected",
		`name="back" value="/admin/registration/exceptions?semester=`+s.semester+`"`)

	// the HOD can't approve them in bulk
	st, body, _ = hod.post("/admin/registration/exceptions/bulk", url.Values{"do": {"approve"}, "back": {ex}, "until": {civil(3).Format(time.DateOnly)},
		"id": {exc["stu1"] + ":1"}})
	mustStatus(t, "hod bulk", st, 200, body)
	contains(t, "hod bulk", body, "1 couldn&#39;t be done", "25SC0001")
	// no last day, no note: nothing decided
	_, body, _ = registrar.post("/admin/registration/exceptions/bulk", url.Values{"do": {"approve"}, "back": {ex}, "until": {""}, "id": {exc["stu1"] + ":1"}})
	contains(t, "no last day", body, "Give the last day to register.", "25SC0001")
	_, body, _ = registrar.post("/admin/registration/exceptions/bulk", url.Values{"do": {"refuse"}, "back": {ex}, "id": {exc["stu1"] + ":1"}})
	contains(t, "no note", body, "Say why you refuse.")

	// approve stu1 and stu2; stu2's version is stale
	st, body, _ = registrar.post("/admin/registration/exceptions/bulk", url.Values{"do": {"approve"}, "back": {ex}, "until": {civil(3).Format(time.DateOnly)},
		"id": {exc["stu1"] + ":1", exc["stu2"] + ":7"}})
	mustStatus(t, "bulk approve", st, 200, body)
	contains(t, "bulk approve", body, "1 approved", "1 couldn&#39;t be done", "25SC0002", "It changed since you loaded the page")
	// refuse stu2 and stu4 with one note
	st, body, _ = registrar.post("/admin/registration/exceptions/bulk", url.Values{"do": {"refuse"}, "back": {ex}, "reason": {"The deadline was clear"},
		"id": {exc["stu2"] + ":1", exc["stu4"] + ":1"}})
	mustStatus(t, "bulk refuse", st, 200, body)
	contains(t, "bulk refuse", body, "2 refused")
	_, body, _ = registrar.get(ex + "&status=approved")
	contains(t, "approved", body, "Late stu1", "1 request matches")
	_, body, _ = registrar.get(ex + "&status=refused")
	contains(t, "refused", body, "Late stu2", "Late stu4", "2 requests match")
}

// Bulk retract of sent announcements: a stale one is reported by title and stays; one already
// retracted says so; someone else's are ignored; a user who sent nothing gets no bar.
func TestWebAnnouncementsBulk(t *testing.T) {
	s := newTermSchool(t)
	hod, registrar, lect := webSession(t, s.a, s.slug, "hod"), webSession(t, s.a, s.slug, "registrar"), webSession(t, s.a, s.slug, "lect")
	for _, title := range []string{"Lab closed", "Exam room", "New timetable"} {
		if st, body, _ := hod.post("/admin/announcements", url.Values{"audience": {"department:" + s.csc.String()}, "titleEn": {title}, "bodyEn": {title + "."}}); st != 303 {
			t.Fatalf("send %s: %d\n%s", title, st, clip(body))
		}
	}
	if st, _, _ := registrar.post("/admin/announcements", url.Values{"audience": {"institution"}, "titleEn": {"Registrar note"}, "bodyEn": {"Hi."}}); st != 303 {
		t.Fatalf("registrar send: %d", st)
	}
	st, body, _ := hod.get("/admin/announcements?done=sent")
	mustStatus(t, "sent", st, 200, body)
	contains(t, "sent", body, `id="announcements-bulk" method="post" action="/admin/announcements/bulk"`, "Retract selected",
		`name="back" value="/admin/announcements"`)
	ids := map[string]string{}
	for _, m := range regexp.MustCompile(`value="([0-9a-f-]{36}):1" form="announcements-bulk" aria-label="Select ([^"]+)"`).FindAllStringSubmatch(body, -1) {
		ids[m[2]] = m[1]
	}
	if len(ids) != 3 {
		t.Fatalf("tick boxes: %v", ids)
	}
	_, rbody, _ := registrar.get("/admin/announcements")
	theirs := regexp.MustCompile(`value="([0-9a-f-]{36}):1" form="announcements-bulk"`).FindStringSubmatch(rbody)
	if theirs == nil {
		t.Fatal("the registrar's tick box")
	}
	// a user who sent nothing: no bar; and they can't retract the HOD's
	if _, body, _ := lect.get("/admin/announcements"); strings.Contains(body, `id="announcements-bulk"`) {
		t.Fatal("bulk bar with nothing to retract")
	}
	lect.post("/admin/announcements/bulk", url.Values{"do": {"retract"}, "id": {ids["Lab closed"] + ":1"}})

	// retract two (one stale), plus the registrar's (ignored)
	st, body, _ = hod.post("/admin/announcements/bulk", url.Values{"do": {"retract"}, "back": {"/admin/announcements?status=published"},
		"id": {ids["Lab closed"] + ":1", ids["Exam room"] + ":4", theirs[1] + ":1"}})
	mustStatus(t, "bulk retract", st, 200, body)
	contains(t, "bulk retract", body, "1 retracted", "1 couldn&#39;t be done", "Exam room", "It changed since you loaded the page",
		"2 announcements match") // the Published tab: Exam room and New timetable
	_, body, _ = hod.post("/admin/announcements/bulk", url.Values{"do": {"retract"}, "id": {ids["Lab closed"] + ":2"}})
	contains(t, "retract twice", body, "It was already retracted.", "Lab closed")
	if _, body, _ := registrar.get("/admin/announcements?status=published"); !strings.Contains(body, "Registrar note") {
		t.Fatal("the HOD retracted the registrar's announcement")
	}
}
