package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deterministic IDs: the Keycloak realm files in tools/keycloak use the same user ids
// as OIDC subjects, so seeded accounts can sign in.
var ns = uuid.MustParse("6f1c3c56-2f7e-4a43-9d5b-1d1a3b0f7a10")

func id(tenant, name string) uuid.UUID { return uuid.NewSHA1(ns, []byte(tenant+":"+name)) }

type login struct {
	Username string
	Note     string
}

type tenantSeed struct {
	ID       uuid.UUID
	Slug     string
	NameEN   string
	NameFR   string
	Kind     string
	Students int
	Logins   []login
	// Onboarding schools are being set up: no structure, courses or students yet,
	// just a registrar to load them. Faculties created there are active straight away.
	Onboarding bool
	// Licensed modules (M05–M29) and those switched on (A-01 step 4). Core modules need no row.
	Licensed, Enabled []string
}

// allModules are the non-core modules of the catalogue.
var allModules = []string{"M05", "M06", "M07", "M08", "M09", "M10", "M11", "M12", "M13", "M14", "M15", "M16", "M17",
	"M18", "M19", "M20", "M21", "M22", "M23", "M24", "M25", "M26", "M27", "M28", "M29"}

var tenants = []tenantSeed{
	{ID: uuid.MustParse("019a8000-0000-7000-8000-000000000001"), Slug: "uba", Kind: "university",
		NameEN: "University of Bamenda", NameFR: "Université de Bamenda", Students: 50,
		Licensed: allModules, Enabled: allModules,
		Logins: []login{
			{"student01", "paid instalment 1, no hold"},
			{"student40", "part-paid instalment 1, registration hold"},
			{"student50", "nothing paid, registration hold"},
			{"student02", "has 25 000 XAF of account credit (M17)"},
			{"student45", "part-paid, overdue, a waiver waiting for the Bursar (M17)"},
			{"cashier", "cashier: requests waivers (M17), confirms bank slips"},
			{"student05", "documents hold (transcripts) placed by the registrar"},
			{"student07", "discipline hold (exams, results) placed by dsa"},
			{"bursar", "bursar (institution)"},
			{"hod_csc", "HOD, Computer Science: manages CSC courses"},
			{"hod_mat", "HOD, Mathematics: manages MAT courses"},
			{"registrar", "registrar (institution): manages every course, proposes faculties"},
			{"vc", "Vice-Chancellor: approves or refuses proposed faculties"},
			{"dean_sc", "Dean, Faculty of Science: approves, closes and retires its programmes"},
			{"vdp_sc", "Vice-Dean for programmes, Faculty of Science: edits its programmes"},
			{"sysadmin", "system administrator: time zone, currency and default language of the institution"},
			{"daa", "Director of Academic Affairs: the academic calendar (years, semesters, windows, closures)"},
			{"dvc_teaching", "DVC teaching: approves curriculum versions for senate"},
			{"dsa", "Director of Student Affairs: places and lifts discipline holds"},
			{"superadmin", "super administrator: every permission at every scope, for manual testing (never in production)"},
			{"admissions", "admissions officer (M05): intakes, vetting, lists and offers; dean_sc approves the Science list"},
			{"applicant01", "applicant (M05) with a draft application to INT-2627-MAIN"},
			{"applicant02", "applicant (M05) whose birth certificate was rejected: upload a clearer copy"},
			{"facilities", "Facilities officer (M26): venues, booking approvals, maintenance tickets"},
			{"officer", "faculty officer, Science: answers Science students' registration requests (M27)"},
		}},
	{ID: uuid.MustParse("019a8000-0000-7000-8000-000000000002"), Slug: "inst", Kind: "affiliated_institute",
		NameEN: "Affiliated Institute", NameFR: "Institut affilié", Students: 5,
		// bought the student, registration and money modules only
		Licensed: []string{"M06", "M07", "M17", "M18", "M19"}, Enabled: []string{"M06", "M07", "M17", "M18", "M19"},
		Logins: []login{{"student01", "paid instalment 1"}}},
	{ID: uuid.MustParse("019a8000-0000-7000-8000-000000000003"), Slug: "newu", Kind: "university",
		NameEN: "New University", NameFR: "Nouvelle Université", Onboarding: true,
		Licensed: allModules, // bought everything; its system administrator switches modules on during set-up
		Logins: []login{{"registrar", "registrar of a school being set up: faculties are created active"},
			{"sysadmin", "system administrator of the school being set up"},
			{"daa", "Director of Academic Affairs of the school being set up: publishes its first calendar"}}},
}

func seedGlobal(ctx context.Context, pool *pgxpool.Pool) error {
	for _, t := range tenants {
		status := "active"
		if t.Onboarding {
			status = "onboarding"
		}
		if _, err := pool.Exec(ctx, `insert into tenants (id, slug, name_en, name_fr, kind, status)
			values ($1, $2, $3, $4, $5, $6) on conflict (id) do nothing`, t.ID, t.Slug, t.NameEN, t.NameFR, t.Kind, status); err != nil {
			return err
		}
		if _, err := pool.Exec(ctx, `insert into tenant_domains (domain, tenant_id, kind)
			values ($1, $2, 'primary') on conflict (domain) do nothing`, t.Slug+".localhost", t.ID); err != nil {
			return err
		}
	}
	_, err := pool.Exec(ctx, `
		insert into tenant_supervisions (parent_tenant_id, child_tenant_id, scope, valid_from)
		select $1, $2, s, '2026-01-01' from unnest(array['programmes.read', 'results.read']) s
		on conflict do nothing`, tenants[0].ID, tenants[1].ID)
	return err
}

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

var givenNames = []string{"Ngozi", "Emmanuel", "Brenda", "Fon", "Aïcha", "Kevin", "Mireille", "Tabi", "Sandrine", "Ebai"}
var familyNames = []string{"Achu", "Nkwenti", "Tanyi", "Mbah", "Fomba", "Ngwa", "Eyong", "Bate", "Njoh", "Tambe"}

// seedTenant writes one tenant's data inside a transaction with app.tenant_id set:
// RLS is forced even for the table owner, so this also exercises the policies.
func seedTenant(ctx context.Context, pool *pgxpool.Pool, t tenantSeed) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, t.ID.String()); err != nil {
			return err
		}
		b := &pgx.Batch{}
		q := func(sql string, args ...any) { b.Queue(sql, args...) }
		s := t.Slug

		// modules (migration 00015), only while none are set, so switches made since are kept
		q(`update tenants set licensed_modules = $2, enabled_modules = $3 where id = $1 and licensed_modules = '{}'`,
			t.ID, t.Licensed, append([]string{}, t.Enabled...))

		if t.Onboarding { // only the registrar who will load the structure
			pid, uid := id(s, "person:registrar"), id(s, "user:registrar")
			q(`insert into persons (id, tenant_id, family_name, given_names, date_of_birth) values ($1,$2,'Ewane','Clarisse','1979-02-11') on conflict do nothing`, pid, t.ID)
			q(`insert into users (id, tenant_id, person_id, oidc_subject) values ($1,$2,$3,$4) on conflict do nothing`, uid, t.ID, pid, uid.String())
			q(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by)
			   values ($1,$2,$3,'registrar','institution','2026-01-01',$3) on conflict do nothing`, id(s, "grant:registrar"), t.ID, uid)
			// and the system administrator who sets the technical settings (M01 A)
			spid, suid := id(s, "person:sysadmin"), id(s, "user:sysadmin")
			q(`insert into persons (id, tenant_id, family_name, given_names, date_of_birth) values ($1,$2,'Mua','Joel','1988-04-03') on conflict do nothing`, spid, t.ID)
			q(`insert into users (id, tenant_id, person_id, oidc_subject) values ($1,$2,$3,$4) on conflict do nothing`, suid, t.ID, spid, suid.String())
			q(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by)
			   values ($1,$2,$3,'system_admin','institution','2026-01-01',$3) on conflict do nothing`, id(s, "grant:sysadmin"), t.ID, suid)
			// and the Director of Academic Affairs, who publishes the first calendar before go-live
			dpid, duid := id(s, "person:daa"), id(s, "user:daa")
			q(`insert into persons (id, tenant_id, family_name, given_names, date_of_birth) values ($1,$2,'Fomba','Lydia','1975-10-08') on conflict do nothing`, dpid, t.ID)
			q(`insert into users (id, tenant_id, person_id, oidc_subject) values ($1,$2,$3,$4) on conflict do nothing`, duid, t.ID, dpid, duid.String())
			q(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by)
			   values ($1,$2,$3,'director_academic_affairs','institution','2026-01-01',$3) on conflict do nothing`, id(s, "grant:daa"), t.ID, duid)
			// staff records (A-04), so they appear in GET /v1/staff
			for _, st := range []struct {
				person uuid.UUID
				number string
				key    string
			}{{pid, "NEWU/0001", "registrar"}, {spid, "NEWU/0002", "sysadmin"}, {dpid, "NEWU/0003", "daa"}} {
				q(`insert into staff_members (tenant_id, person_id, staff_number, contract, email) values ($1,$2,$3,'permanent',$4)
				   on conflict do nothing`, t.ID, st.person, st.number, st.key+"@"+s+".localhost")
			}
			return tx.SendBatch(ctx, b).Close()
		}

		// calendar + org tree (foundation stubs)
		year := id(s, "year:2026/27")
		q(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, version, published_at)
		   values ($1,$2,'2026/27',$3,$4,'published',1,'2026-08-01T08:00:00Z') on conflict do nothing`,
			year, t.ID, d(2026, 9, 1), d(2027, 7, 31))
		faculty, dept, mat := id(s, "faculty:SC"), id(s, "dept:CSC"), id(s, "dept:MAT")
		arts, his := id(s, "faculty:FA"), id(s, "dept:HIS")
		// org units (M01): two faculties, three departments. HIS owns no courses, so it can be archived.
		units := []struct {
			id     uuid.UUID
			typ    string
			code   string
			en, fr string
			parent *uuid.UUID
		}{
			{faculty, "faculty", "SC", "Faculty of Science", "Faculté des Sciences", nil},
			{arts, "faculty", "FA", "Faculty of Arts", "Faculté des Arts", nil},
			{dept, "department", "CSC", "Computer Science", "Informatique", &faculty},
			{mat, "department", "MAT", "Mathematics", "Mathématiques", &faculty},
			{his, "department", "HIS", "History", "Histoire", &arts},
		}
		for _, u := range units {
			q(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values ($1,$2,$3,$4,$5,$6,$7)
			   on conflict do nothing`, u.id, t.ID, u.typ, u.code, u.en, u.fr, u.parent)
		}
		// campuses (A-01 step 2): Science and its departments at Bambili, Arts on both campuses
		bambili, bamenda := id(s, "campus:BAMBILI"), id(s, "campus:BAMENDA")
		for _, c := range []struct {
			id           uuid.UUID
			code, en, fr string
			town         string
		}{{bambili, "BAMBILI", "Bambili campus", "Campus de Bambili", "Bambili"},
			{bamenda, "BAMENDA", "Bamenda town campus", "Campus de Bamenda-ville", "Bamenda"}} {
			q(`insert into campuses (id, tenant_id, code, name_en, name_fr, town, time_zone, status, version, created_at, updated_at)
			   values ($1,$2,$3,$4,$5,$6,'Africa/Douala','active',1,'2026-01-01T08:00:00Z','2026-01-01T08:00:00Z') on conflict do nothing`,
				c.id, t.ID, c.code, c.en, c.fr, c.town)
		}
		for _, uc := range [][2]uuid.UUID{{faculty, bambili}, {dept, bambili}, {mat, bambili}, {arts, bambili}, {arts, bamenda}, {his, bamenda}} {
			q(`insert into unit_campuses (tenant_id, unit_id, campus_id) values ($1,$2,$3) on conflict do nothing`, t.ID, uc[0], uc[1])
		}

		// A faculty the registrar proposed, waiting for the VC (State Machines §2.3).
		med := id(s, "faculty:MED")
		q(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, status, proposed_by)
		   values ($1,$2,'faculty','MED','Faculty of Medicine','Faculté de Médecine','proposed',$3) on conflict do nothing`,
			med, t.ID, id(s, "user:registrar"))
		q(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$2,0) on conflict do nothing`, t.ID, med)
		for _, row := range [][3]any{{faculty, faculty, 0}, {dept, dept, 0}, {faculty, dept, 1}, {mat, mat, 0}, {faculty, mat, 1},
			{arts, arts, 0}, {his, his, 0}, {arts, his, 1}} {
			q(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$3,$4) on conflict do nothing`,
				t.ID, row[0], row[1], row[2])
		}
		programme, curriculum := id(s, "programme:BSc-CSC"), id(s, "curriculum:BSc-CSC-2024")
		// programmes (M02): the one the seeded students follow (active, MAT contributes), and a draft for the Dean.
		q(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
		     levels, total_credits, mode, max_semester_credits, status, activated_at)
		   values ($1,$2,$3,'BSC-CSC','BSc Computer Science','Licence en Informatique','licence','Bachelor of Science',
		     'Licence en Sciences',3,180,'full_time',36,'active','2024-06-01') on conflict do nothing`, programme, t.ID, dept)
		q(`insert into programme_contributors (tenant_id, programme_id, department_id) values ($1,$2,$3) on conflict do nothing`,
			t.ID, programme, mat)
		msc := id(s, "programme:MSc-CSC")
		q(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
		     levels, total_credits, mode, status)
		   values ($1,$2,$3,'MSC-CSC','MSc Computer Science','Master en Informatique','master','Master of Science',
		     'Master en Sciences',2,120,'full_time','draft') on conflict do nothing`, msc, t.ID, dept)
		q(`insert into programme_options (tenant_id, programme_id, code, name_en, name_fr, from_level)
		   values ($1,$2,'AI','Artificial Intelligence','Intelligence artificielle',2) on conflict do nothing`, t.ID, msc)

		// fee structure: tuition 300 000 + medical 50 000, two instalments, the first blocks registration
		structure := id(s, "structure:BSc-CSC-200-regular")
		q(`insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at)
		   values ($1,$2,$3,$4,200,'regular',1,'published','2026-08-01') on conflict do nothing`, structure, t.ID, year, programme)
		items := []struct {
			code   string
			amount int64
		}{{"tuition", 300000}, {"medical", 50000}}
		for _, it := range items {
			q(`insert into fee_structure_items (tenant_id, structure_id, item_code, amount) values ($1,$2,$3,$4) on conflict do nothing`,
				t.ID, structure, it.code, it.amount)
		}
		inst := []struct {
			seq    int
			amount int64
			due    time.Time
			blocks bool
		}{{1, 150000, d(2026, 10, 15), true}, {2, 200000, d(2027, 1, 15), false}}
		for _, in := range inst {
			pct := math.Round(float64(in.amount)/350000*10000) / 100
			q(`insert into fee_structure_instalments (tenant_id, structure_id, seq, percent, due_on, blocks_registration)
			   values ($1,$2,$3,$4,$5,$6) on conflict do nothing`, t.ID, structure, in.seq, pct, in.due, in.blocks)
		}

		person := func(key, given, family string, dob time.Time) uuid.UUID {
			pid := id(s, "person:"+key)
			q(`insert into persons (id, tenant_id, family_name, given_names, date_of_birth) values ($1,$2,$3,$4,$5) on conflict do nothing`,
				pid, t.ID, family, given, dob)
			return pid
		}
		user := func(key string, personID uuid.UUID) uuid.UUID {
			uid := id(s, "user:"+key)
			q(`insert into users (id, tenant_id, person_id, oidc_subject) values ($1,$2,$3,$4) on conflict do nothing`,
				uid, t.ID, personID, uid.String())
			return uid
		}
		staffNo := 0
		// staffMember gives a seeded staff user a staff record (A-04), so they appear in GET /v1/staff.
		staffMember := func(key string) {
			staffNo++
			q(`insert into staff_members (tenant_id, person_id, staff_number, contract, email) values ($1,$2,$3,'permanent',$4)
			   on conflict do nothing`, t.ID, id(s, "person:"+key), fmt.Sprintf("%s/%04d", strings.ToUpper(s), staffNo), key+"@"+s+".localhost")
		}
		grant := func(userID uuid.UUID, role, scope string, scopeID *uuid.UUID) {
			q(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
			   values ($1,$2,$3,$4,$5,$6,'2026-01-01',$3) on conflict do nothing`,
				id(s, fmt.Sprintf("grant:%s:%s:%s", userID, role, scope)), t.ID, userID, role, scope, scopeID)
		}

		// staff
		bursar := user("bursar", person("bursar", "Grace", "Mbuh", d(1980, 3, 2)))
		grant(bursar, "bursar", "institution", nil)
		cashier := user("cashier", person("cashier", "Peter", "Ayuk", d(1985, 6, 9)))
		grant(cashier, "cashier", "institution", nil)
		officer := user("officer", person("officer", "Delphine", "Nchang", d(1978, 11, 21)))
		grant(officer, "faculty_officer", "faculty", &faculty)
		hodCSC := user("hod_csc", person("hod_csc", "Emmanuel", "Fon", d(1975, 4, 14)))
		grant(hodCSC, "hod", "department", &dept)
		hodMAT := user("hod_mat", person("hod_mat", "Judith", "Ngwa", d(1977, 8, 30)))
		grant(hodMAT, "hod", "department", &mat)
		registrar := user("registrar", person("registrar", "Samuel", "Tanyi", d(1970, 1, 5)))
		grant(registrar, "registrar", "institution", nil)
		vc := user("vc", person("vc", "Theresia", "Nkuo", d(1962, 9, 18)))
		grant(vc, "vice_chancellor", "institution", nil)
		dean := user("dean_sc", person("dean_sc", "Ernest", "Tita", d(1968, 5, 27)))
		grant(dean, "dean", "faculty", &faculty)
		vdp := user("vdp_sc", person("vdp_sc", "Pauline", "Asong", d(1974, 12, 3)))
		grant(vdp, "vice_dean_programmes", "faculty", &faculty)
		sysadmin := user("sysadmin", person("sysadmin", "Brice", "Ndifor", d(1986, 7, 22)))
		daa := user("daa", person("daa", "Comfort", "Achu", d(1972, 2, 16)))
		grant(daa, "director_academic_affairs", "institution", nil)
		dvc := user("dvc_teaching", person("dvc_teaching", "Victor", "Ngwa", d(1965, 10, 8)))
		grant(dvc, "dvc_teaching", "institution", nil)
		dsa := user("dsa", person("dsa", "Julius", "Akem", d(1971, 3, 25)))
		grant(dsa, "director_student_affairs", "institution", nil)
		// One account that can do everything (access.RoleSuperAdmin): for testing every flow by hand.
		superadmin := user("superadmin", person("superadmin", "Sandra", "Fombe", d(1984, 4, 11)))
		grant(superadmin, "superadmin", "institution", nil)
		for _, key := range []string{"bursar", "cashier", "officer", "hod_csc", "hod_mat", "registrar", "vc", "dean_sc", "vdp_sc", "sysadmin", "daa", "dvc_teaching", "dsa", "superadmin"} {
			staffMember(key)
		}
		grant(sysadmin, "system_admin", "institution", nil)

		// academic calendar (M01 C) for 2026/27, published. Relative to 17 Nov 2026: registration and
		// add/drop are over, lectures and CA entry are open (the Faculty of Science has a week more of
		// CA entry, a Dean's override), exams and semester 2 are scheduled.
		s1, s2 := id(s, "semester:2026/27:1"), id(s, "semester:2026/27:2")
		for _, sem := range []struct {
			id         uuid.UUID
			n          int
			en, fr     string
			start, end time.Time
		}{{s1, 1, "First semester", "Premier semestre", d(2026, 9, 1), d(2027, 1, 31)},
			{s2, 2, "Second semester", "Second semestre", d(2027, 2, 1), d(2027, 7, 31)}} {
			q(`insert into semesters (id, tenant_id, year_id, number, name_en, name_fr, starts_on, ends_on)
			   values ($1,$2,$3,$4,$5,$6,$7,$8) on conflict do nothing`, sem.id, t.ID, year, sem.n, sem.en, sem.fr, sem.start, sem.end)
		}
		for _, w := range []struct {
			sem        uuid.UUID
			typ        string
			fac        *uuid.UUID
			start, end time.Time
		}{
			{s1, "course_registration", nil, d(2026, 9, 1), d(2026, 9, 30)},
			{s1, "add_drop", nil, d(2026, 10, 1), d(2026, 10, 14)},
			{s1, "lectures", nil, d(2026, 9, 14), d(2026, 12, 18)},
			{s1, "ca_entry", nil, d(2026, 11, 2), d(2026, 11, 30)},
			{s1, "ca_entry", &faculty, d(2026, 11, 2), d(2026, 12, 7)},
			{s1, "exam_period", nil, d(2027, 1, 4), d(2027, 1, 22)},
			{s1, "marks_deadline", nil, d(2027, 1, 29), d(2027, 1, 29)},
			{s2, "course_registration", nil, d(2027, 2, 1), d(2027, 2, 21)},
			{s2, "lectures", nil, d(2027, 2, 15), d(2027, 5, 28)},
			{s2, "exam_period", nil, d(2027, 6, 7), d(2027, 6, 25)},
		} {
			key := "window:" + w.typ + ":" + w.sem.String()
			if w.fac != nil {
				key += ":" + w.fac.String()
			}
			q(`insert into calendar_windows (id, tenant_id, semester_id, type, faculty_id, starts_on, ends_on)
			   values ($1,$2,$3,$4,$5,$6,$7) on conflict do nothing`, id(s, key), t.ID, w.sem, w.typ, w.fac, w.start, w.end)
		}
		for _, c := range []struct {
			key, kind, en, fr string
			start, end        time.Time
		}{
			{"christmas", "closure", "Christmas break", "Vacances de Noël", d(2026, 12, 21), d(2027, 1, 1)},
			{"youth", "public_holiday", "Youth Day", "Fête de la Jeunesse", d(2027, 2, 11), d(2027, 2, 11)},
			{"national", "public_holiday", "National Day", "Fête nationale", d(2027, 5, 20), d(2027, 5, 20)},
		} {
			q(`insert into calendar_closures (id, tenant_id, year_id, kind, name_en, name_fr, starts_on, ends_on)
			   values ($1,$2,$3,$4,$5,$6,$7,$8) on conflict do nothing`, id(s, "closure:"+c.key), t.ID, year, c.kind, c.en, c.fr, c.start, c.end)
		}

		// institution profile (M01 A): the format the seeded matricules (24SC0001…) follow. Students
		// exist, so it is locked (BR-FND-007).
		q(`insert into institution_profiles (id, tenant_id, acronym, email, website, matricule_format)
		   values ($1,$2,upper($3),$4,$5,'{YY}{FAC}{SEQ:4}') on conflict do nothing`,
			id(s, "institution-profile"), t.ID, s, "registrar@"+s+".localhost", "https://"+s+".localhost")

		// course bank (M03): three active CSC courses, one retired, one MAT course
		courses := []struct {
			code, en, fr string
			dept         uuid.UUID
			credits      int
			status       string
		}{
			{"CSC201", "Data Structures", "Structures de données", dept, 6, "active"},
			{"CSC202", "Object-Oriented Programming", "Programmation orientée objet", dept, 6, "active"},
			{"CSC301", "Databases", "Bases de données", dept, 5, "active"},
			{"CSC199", "Introduction to Pascal", "Introduction au Pascal", dept, 4, "retired"},
			{"MAT101", "Calculus I", "Analyse I", mat, 6, "active"},
		}
		for _, c := range courses {
			q(`insert into courses (id, tenant_id, department_id, code, title_en, title_fr, credits,
			     lecture_hours, tutorial_hours, practical_hours, ca_weight, exam_weight, language, status, retired_at)
			   values ($1,$2,$3,$4,$5,$6,$7,30,15,15,30,70,'en',$8, case when $8 = 'retired' then now() end)
			   on conflict do nothing`,
				id(s, "course:"+c.code), t.ID, c.dept, c.code, c.en, c.fr, c.credits, c.status)
		}

		// curriculum (M02, A-07): v1 of BSC-CSC for the 2024 intake, the version the seeded students
		// follow. Approved during set-up, so its courses are in use (BR-FND-015). It is a sample: it
		// doesn't reach 180 credits, so a copy of it fails the submission checks until it is completed.
		q(`insert into curriculum_versions (id, tenant_id, programme_id, department_id, number, from_year, notes, status,
		     submitted_at, approved_at, version)
		   values ($1,$2,$3,$4,1,2024,'Loaded at set-up','approved','2024-06-01','2024-06-01',2) on conflict do nothing`,
			curriculum, t.ID, programme, dept)
		q(`insert into curriculum_decisions (id, tenant_id, version_id, stage, outcome, decided_at, reference)
		   values ($1,$2,$3,'onboarding','approved','2024-06-01','Senate resolution 2024/07') on conflict do nothing`,
			id(s, "curriculum-decision:BSc-CSC-2024"), t.ID, curriculum)
		for _, e := range []struct {
			code            string
			level, semester int
			credits         int
		}{{"MAT101", 1, 1, 6}, {"CSC201", 2, 1, 6}, {"CSC202", 2, 2, 6}, {"CSC301", 3, 1, 5}} {
			q(`insert into curriculum_entries (tenant_id, version_id, course_id, level, semester, kind, course_code, credits)
			   values ($1,$2,$3,$4,$5,'core',$6,$7) on conflict do nothing`,
				t.ID, curriculum, id(s, "course:"+e.code), e.level, e.semester, e.code, e.credits)
		}

		for n := 1; n <= t.Students; n++ {
			key := fmt.Sprintf("student%02d", n)
			given, family := givenNames[n%len(givenNames)], familyNames[(n/len(givenNames))%len(familyNames)]
			pid := person(key, given, family, d(2004, time.Month(1+n%12), 1+n%28))
			uid := user(key, pid)
			grant(uid, "student", "self", nil)

			sid := id(s, "student:"+key)
			q(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
			     faculty_id, level, category, status, email)
			   values ($1,$2,$3,$4,$5,$6,$7,$8,200,'regular','active',$9) on conflict do nothing`,
				sid, t.ID, pid, id(s, "application:"+key), fmt.Sprintf("24SC%04d", n), programme, curriculum, faculty,
				fmt.Sprintf("%s@%s.localhost", key, s))
			if n <= t.Students-2 || t.Students < 10 { // the last two of a big tenant are not enrolled this year
				q(`insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at)
				   values ($1,$2,$3,200,'2026-09-05') on conflict do nothing`, t.ID, sid, year)
			}

			inv := id(s, "invoice:"+key)
			q(`insert into invoices (id, tenant_id, student_id, academic_year_id, kind, structure_id, status, total, issued_at)
			   values ($1,$2,$3,$4,'tuition',$5,$6,350000,'2026-09-05') on conflict do nothing`,
				inv, t.ID, sid, year, structure, invoiceStatus(n, t.Students))
			for _, it := range items {
				q(`insert into invoice_lines (tenant_id, invoice_id, item_code, amount) values ($1,$2,$3,$4) on conflict do nothing`,
					t.ID, inv, it.code, it.amount)
			}
			for _, in := range inst {
				q(`insert into invoice_instalments (tenant_id, invoice_id, seq, amount, due_on, blocks_registration)
				   values ($1,$2,$3,$4,$5,$6) on conflict do nothing`, t.ID, inv, in.seq, in.amount, in.due, in.blocks)
			}
			if paid := paidOnFirst(n, t.Students); paid > 0 {
				q(`insert into invoice_allocations (tenant_id, invoice_id, payment_id, seq, amount, allocated_at)
				   values ($1,$2,$3,1,$4,'2026-10-01') on conflict do nothing`, t.ID, inv, id(s, "payment:"+key), paid)
			}
			if paidOnFirst(n, t.Students) < 150000 {
				q(`insert into holds (id, tenant_id, student_id, kind, blocks, lift_roles, reason, source_type, source_ref, status, placed_at)
				   values ($1,$2,$3,'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment',$4,'active','2026-10-16T00:05:00Z') on conflict do nothing`,
					id(s, "hold:"+key), t.ID, sid, inv.String()+":1")
			}
		}
		if t.Students >= 50 {
			seedFeeRelief(q, s, t.ID, structure, faculty, year, bursar, cashier, vc, dean)
		}
		if s == "uba" {
			seedManualHolds(q, s, t.ID)
			fo := user("facilities", person("facilities", "Rose", "Mbong", d(1982, 6, 4)))
			grant(fo, "facilities_officer", "institution", nil)
			staffMember("facilities")
			seedOperations(q, s, t.ID, bambili, bamenda, dept)
		}
		if slices.Contains(t.Enabled, "M05") {
			seedAdmissions(q, s, t.ID, mat, programme, year, user, person, grant, staffMember)
		}
		return tx.SendBatch(ctx, b).Close()
	})
}

// seedAdmissions is a small M05 demo: an admissions officer, an open intake for BSC-CSC and
// BSC-MAT, and applications in different states (draft, needs info, submitted, in vetting,
// shortlisted, waitlisted, not admitted). The superadmin gets nothing new: it passes every check.
func seedAdmissions(q func(string, ...any), s string, tid, mat, csc, year uuid.UUID,
	user func(string, uuid.UUID) uuid.UUID, person func(string, string, string, time.Time) uuid.UUID,
	grant func(uuid.UUID, string, string, *uuid.UUID), staffMember func(string)) {
	officer := user("admissions", person("admissions", "Rose", "Mbinglo", d(1983, 6, 17)))
	grant(officer, "admissions_officer", "institution", nil)
	staffMember("admissions")

	// a second active programme in the Faculty of Science, so the intake offers two
	bscMat := id(s, "programme:BSc-MAT")
	q(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
	     levels, total_credits, mode, status, activated_at)
	   values ($1,$2,$3,'BSC-MAT','BSc Mathematics','Licence en Mathématiques','licence','Bachelor of Science',
	     'Licence en Sciences',3,180,'full_time','active','2024-06-01') on conflict do nothing`, bscMat, tid, mat)

	intake := id(s, "intake:INT-2627-MAIN")
	q(`insert into admission_intakes (id, tenant_id, code, name_en, name_fr, academic_year_id, opens_on, closes_on, list_due_on,
	     letters_by, accept_by, form_fee, acceptance_fee, documents, status, created_by, version, created_at, updated_at)
	   values ($1,$2,'INT-2627-MAIN','2026/27 · Main intake','2026/27 · Campagne principale',$3,'2026-11-01','2027-01-31','2027-02-15',
	     '2027-02-28','2027-03-31',10000,50000,$4,'open',$5,3,'2026-10-20T08:00:00Z','2026-11-01T08:00:00Z') on conflict do nothing`,
		intake, tid, year, `[{"key":"birth_certificate","labelEn":"Birth certificate","labelFr":"Acte de naissance","required":true},`+
			`{"key":"gce_certificate","labelEn":"GCE A level certificate","labelFr":"Relevé du GCE A level","required":true},`+
			`{"key":"photo","labelEn":"Passport photo","labelFr":"Photo d'identité","required":false}]`, officer)
	for _, p := range []struct {
		id     uuid.UUID
		places int
	}{{csc, 60}, {bscMat, 40}} {
		q(`insert into admission_intake_programmes (tenant_id, intake_id, programme_id, places, route, requirement_en, requirement_fr)
		   values ($1,$2,$3,$4,'on_file','GCE A level: 2 papers including Mathematics','GCE A level : 2 matières dont les mathématiques')
		   on conflict do nothing`, tid, intake, p.id, p.places)
	}

	type seeded struct {
		key, given, family, status string
		choices                    []uuid.UUID
		fee                        bool
		score                      *float64
		decision                   *uuid.UUID
		reason                     string
		docs                       string // uploaded, verified, rejected, or "" for none
	}
	sc := func(v float64) *float64 { return &v }
	apps := []seeded{
		{"applicant01", "Clarisse", "Ndum", "draft", []uuid.UUID{csc}, false, nil, nil, "", ""},
		{"applicant02", "Bertrand", "Fru", "needs_info", []uuid.UUID{csc, bscMat}, true, nil, nil, "", "rejected"},
		{"applicant03", "Glory", "Ambe", "submitted", []uuid.UUID{bscMat}, false, nil, nil, "", "uploaded"},
		{"applicant04", "Yannick", "Tchoua", "in_vetting", []uuid.UUID{csc}, true, sc(13.5), nil, "", "uploaded"},
		{"applicant05", "Precious", "Akum", "shortlisted", []uuid.UUID{csc, bscMat}, true, sc(16.25), &csc, "", "verified"},
		{"applicant06", "Hervé", "Kamga", "waitlisted", []uuid.UUID{bscMat}, true, sc(12), &bscMat, "", "verified"},
		{"applicant07", "Esther", "Nfor", "not_admitted", []uuid.UUID{csc}, true, sc(8.5), nil, "below the cut-off", "verified"},
	}
	for n, a := range apps {
		pid := person(a.key, a.given, a.family, d(2007, time.Month(1+n), 10+n))
		uid := user(a.key, pid)
		grant(uid, "applicant", "self", nil)
		email := a.key + "@" + s + ".localhost"
		q(`insert into applicants (tenant_id, person_id, user_id, email, locale, created_at, updated_at)
		   values ($1,$2,$3,$4,'en','2026-11-02T09:00:00Z','2026-11-02T09:00:00Z') on conflict do nothing`, tid, pid, uid, email)
		app := id(s, "application:"+a.key)
		var submitted, feeOn, decidedAt, infoDeadline *time.Time
		feeRef := ""
		if a.status != "draft" {
			t := time.Date(2026, 11, 5+n, 10, 0, 0, 0, time.UTC)
			submitted = &t
		}
		if a.fee {
			t := d(2026, 11, 6+n)
			feeOn, feeRef = &t, fmt.Sprintf("MOMO-2026-%04d", n+1)
		}
		if a.decision != nil || a.reason != "" {
			t := time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)
			decidedAt = &t
		}
		if a.status == "needs_info" {
			t := time.Date(2026, 12, 15, 23, 59, 0, 0, time.UTC)
			infoDeadline = &t
		}
		var exam any
		if a.status != "draft" {
			exam = `{"kind":"gce","series":"Science","session":"2026","centre":"Bamenda","subjects":[{"name":"Mathematics","grade":"A"},{"name":"Physics","grade":"B"}]}`
		}
		var decider *uuid.UUID
		if decidedAt != nil {
			decider = &officer
		}
		q(`insert into applications (id, tenant_id, intake_id, number, person_id, user_id, status, family_name, given_names, date_of_birth,
		     sex, nationality, email, phone, exam, route, score, fee_ref, fee_paid_on, fee_recorded_by, decision_programme_id, decision_reason,
		     decided_by, decided_at, info_deadline, submitted_at, version, created_at, updated_at)
		   values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'',  'Cameroonian',$11,$12,$13::jsonb,'on_file',$14,$15,$16,
		     case when $15 <> '' then $17::uuid end,$18,$19,$20,$21,$22,$23,2,'2026-11-02T09:00:00Z','2026-11-20T15:00:00Z') on conflict do nothing`,
			app, tid, intake, fmt.Sprintf("APP-2026-%05d", n+1), pid, uid, a.status, a.family, a.given, d(2007, time.Month(1+n), 10+n),
			email, fmt.Sprintf("+2376700001%02d", n), exam, a.score, feeRef, feeOn, officer, a.decision, a.reason, decider, decidedAt, infoDeadline, submitted)
		for rank, p := range a.choices {
			q(`insert into application_choices (tenant_id, application_id, rank, programme_id) values ($1,$2,$3,$4) on conflict do nothing`,
				tid, app, rank+1, p)
		}
		if a.docs == "" {
			continue
		}
		for _, doc := range []string{"birth_certificate", "gce_certificate"} {
			file := id(s, "file:"+a.key+":"+doc)
			q(`insert into files (id, tenant_id, owner_id, purpose, object_key, file_name, content_type, size_bytes, status, created_at, uploaded_at)
			   values ($1,$2,$3,'document',$4,$5,'application/pdf',120000,'clean','2026-11-04T10:00:00Z','2026-11-04T10:00:00Z') on conflict do nothing`,
				file, tid, uid, tid.String()+"/document/"+uid.String()+"/"+file.String(), doc+".pdf")
			status, reason := a.docs, ""
			var deadline *time.Time
			if status == "rejected" && doc == "gce_certificate" {
				status = "verified" // only the birth certificate was rejected
			}
			if status == "rejected" {
				reason, deadline = "The scan is blurred: upload a clearer copy", infoDeadline
			}
			var reviewer *uuid.UUID
			if status != "uploaded" {
				reviewer = &officer
			}
			q(`insert into application_documents (tenant_id, application_id, key, file_id, status, reason, deadline, reviewed_by, reviewed_at, uploaded_at)
			   values ($1,$2,$3,$4,$5,$6,$7,$8,case when $8::uuid is not null then '2026-11-18T10:00:00Z'::timestamptz end,'2026-11-04T10:00:00Z')
			   on conflict do nothing`, tid, app, doc, file, status, reason, deadline, reviewer)
		}
	}
	q(`insert into admission_number_sequences (tenant_id, year, next_value) values ($1, 2026, $2) on conflict do nothing`, tid, len(apps)+1)
}

// Students 1–35 paid instalment 1, 36–45 paid part of it, 46–50 paid nothing (small tenants: all paid).
func paidOnFirst(n, total int) int64 {
	switch {
	case total < 10 || n <= 35:
		return 150000
	case n <= 45:
		return 50000
	default:
		return 0
	}
}

func invoiceStatus(n, total int) string {
	if paidOnFirst(n, total) > 0 {
		return "partially_paid"
	}
	return "issued"
}

// seedFeeRelief is the M17 second slice demo (LLD M17 §10.1): a late penalty and fee-hold
// settings on the published structure (invoices already issued keep their own snapshot), an
// active scholarship scheme with a nomination waiting for the Bursar, a scheme waiting for the
// Vice-Chancellor, a waiver waiting for the Bursar, and a student with credit. Students 36–50
// have an overdue first instalment already.
func seedFeeRelief(q func(string, ...any), s string, tid, structure, faculty, year, bursar, cashier, vc, dean uuid.UUID) {
	q(`update fee_structures set penalty_amount = 10000, penalty_type = 'flat', penalty_after_days = 15, penalty_mode = 'per_instalment',
	     penalty_cap = 20000, hold_grace_days = 15, hold_ignore_below = 5000, hold_blocks = '{registration,results,transcripts}',
	     hold_lift_roles = '{bursar,director_student_affairs}',
	     hold_reasons = '{"Payment promise signed","Scholarship pending","Payment not yet matched"}'
	   where tenant_id = $1 and id = $2 and penalty_amount is null`, tid, structure)

	vcm, wis := id(s, "scheme:VCM"), id(s, "scheme:WIS")
	q(`insert into scholarship_schemes (id, tenant_id, code, name, type, value, items, min_level, faculty_ids, renewal, budget_cap,
	     funded_by, status, created_by, submitted_by, submitted_at, approved_by, approved_at, version, created_at, updated_at)
	   values ($1,$2,'VCM','Vice-Chancellor''s Merit Award','full',0,'{tuition}',200,$3,'yearly_cgpa',2500000,'','active',$4,$4,
	     '2026-08-20',$5,'2026-09-02',3,'2026-08-18','2026-09-02') on conflict do nothing`,
		vcm, tid, []uuid.UUID{faculty}, bursar, vc)
	q(`insert into scholarship_schemes (id, tenant_id, code, name, type, value, items, faculty_ids, sex, budget_cap, funded_by, status,
	     created_by, submitted_by, submitted_at, version, created_at, updated_at)
	   values ($1,$2,'WIS','Women in STEM Bursary','fixed',75000,'{tuition}',$3,'female',2250000,'MTN Foundation','pending',$4,$4,
	     '2026-11-20',2,'2026-11-18','2026-11-20') on conflict do nothing`, wis, tid, []uuid.UUID{faculty}, bursar)
	nom := id(s, "nomination:VCM:1")
	q(`insert into scholarship_nominations (id, tenant_id, scheme_id, academic_year_id, faculty_id, note, nominated_by, nominated_at)
	   values ($1,$2,$3,$4,$5,'Top of the 200 level after the first sitting.',$6,'2026-11-12T09:40:00Z') on conflict do nothing`,
		nom, tid, vcm, year, faculty, dean)
	for _, key := range []string{"student05", "student07"} {
		q(`insert into scholarship_awards (id, tenant_id, scheme_id, nomination_id, academic_year_id, student_id, amount, status,
		     nominated_by, created_at)
		   values ($1,$2,$3,$4,$5,$6,300000,'nominated',$7,'2026-11-12T09:40:00Z') on conflict do nothing`,
			id(s, "award:VCM:"+key), tid, vcm, nom, year, id(s, "student:"+key), dean)
	}

	q(`insert into waivers (id, tenant_id, invoice_id, student_id, sponsor, reason, amount, status, requested_by, requested_at, lines)
	   values ($1,$2,$3,$4,'Bamenda Diocese','Orphan support, letter on file',50000,'requested',$5,'2026-11-20T10:15:00Z','{tuition}')
	   on conflict do nothing`, id(s, "waiver:student45"), tid, id(s, "invoice:student45"), id(s, "student:student45"), cashier)

	q(`insert into student_credits (id, tenant_id, student_id, amount, kind, source_ref, created_at)
	   values ($1,$2,$3,25000,'overpayment',$4,'2026-10-02T11:00:00Z') on conflict do nothing`,
		id(s, "credit:student02"), tid, id(s, "student:student02"), id(s, "payment:student02:extra").String())
}

// seedManualHolds is the M17 second slice: holds staff placed by hand, besides the fee holds the
// students loop places. student05 has a documents hold, student07 a discipline hold, and student08
// a library hold the registrar lifted.
func seedManualHolds(q func(string, ...any), s string, tid uuid.UUID) {
	registrar, dsa := id(s, "user:registrar"), id(s, "user:dsa")
	for _, h := range []struct {
		key, student, kind, blocks, reason, note, liftRoles string
		by                                                  uuid.UUID
		placed                                              string
		liftedAt, liftReason                                string
	}{
		{"documents:student05", "student05", "documents", "{transcripts}", "missing_document",
			"Medical certificate not submitted at matriculation. Reminder sent by SMS.", "{registrar}", registrar, "2026-11-02T09:00:00Z", "", ""},
		{"discipline:student07", "student07", "discipline", "{exams,results}", "disciplinary_case",
			"Case DSA/2026/014 before the disciplinary council.", "{director_student_affairs}", dsa, "2026-11-10T14:30:00Z", "", ""},
		{"library:student08", "student08", "library", "{transcripts}", "unreturned_books",
			"Three books overdue since June.", "{registrar,director_student_affairs}", registrar, "2026-10-20T10:00:00Z",
			"2026-11-05T11:00:00Z", "Books returned on 5 November."},
	} {
		hid := id(s, "hold:"+h.key)
		status, liftedAt, liftedBy, version := "active", (*string)(nil), (*uuid.UUID)(nil), 1
		if h.liftedAt != "" {
			status, liftedAt, liftedBy, version = "lifted", &h.liftedAt, &h.by, 2
		}
		q(`insert into holds (id, tenant_id, student_id, kind, blocks, source_type, source_ref, reason, note, placed_by, lift_roles,
		     status, placed_at, lifted_at, lifted_by, lift_reason, version)
		   values ($1,$2,$3,$4,$5,'manual',$16,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) on conflict do nothing`,
			hid, tid, id(s, "student:"+h.student), h.kind, h.blocks, h.reason, h.note, h.by, h.liftRoles,
			status, h.placed, liftedAt, liftedBy, h.liftReason, version, hid.String())
	}
}

// seedOperations is a small M26 and M27 demo for uba: venues on both campuses (the conference
// hall needs approval, the CS lab is the CS department's), two technicians, a booking waiting for
// the Facilities office and a reported ticket; request categories for the offices, and one open
// request from student01 to the Science faculty officer.
func seedOperations(q func(string, ...any), s string, tid, bambili, bamenda, csc uuid.UUID) {
	now := time.Now().UTC()
	for _, v := range []struct {
		code, en, fr, kind, building string
		campus                       uuid.UUID
		seats                        int
		equipment                    string
		approval                     bool
		owner                        *uuid.UUID
	}{
		{"AMPHI-A", "Amphitheatre A", "Amphithéâtre A", "lecture_hall", "Main block", bambili, 400, "{projector,pa}", false, nil},
		{"ROOM-101", "Room 101", "Salle 101", "classroom", "Block B", bambili, 60, "{whiteboard}", false, nil},
		{"LAB-CS-1", "Computer lab 1", "Salle informatique 1", "lab", "CS block · level 2", bambili, 40, "{pcs,projector,ac}", true, &csc},
		{"HALL-CONF", "Conference hall", "Salle de conférence", "hall", "Administration", bamenda, 150, "{projector,pa,stage,ac}", true, nil},
	} {
		q(`insert into venues (id, tenant_id, code, name_en, name_fr, kind, campus_id, building, seats, equipment, needs_approval, owner_unit_id,
		     owner_books_freely, status, created_at, updated_at)
		   values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,'in_use',$14,$14) on conflict do nothing`,
			id(s, "venue:"+v.code), tid, v.code, v.en, v.fr, v.kind, v.campus, v.building, v.seats, v.equipment, v.approval, v.owner, v.owner != nil, now)
	}
	for _, tc := range []struct{ key, name, trade string }{{"electric", "Paul Ndi", "Electrician"}, {"av", "Mary Ambe", "Audio-visual"}} {
		q(`insert into technicians (id, tenant_id, name, trade, active, created_at) values ($1,$2,$3,$4,true,$5) on conflict do nothing`,
			id(s, "technician:"+tc.key), tid, tc.name, tc.trade, now)
	}
	start := time.Date(now.Year(), now.Month(), now.Day()+5, 9, 0, 0, 0, time.UTC)
	q(`insert into venue_bookings (id, tenant_id, venue_id, reference, starts_at, ends_at, purpose, people, status, booked_by, booked_at)
	   values ($1,$2,$3,'BK-2026-000001',$4,$5,'Senate meeting',60,'requested',$6,$7) on conflict do nothing`,
		id(s, "booking:senate"), tid, id(s, "venue:HALL-CONF"), start, start.Add(3*time.Hour), id(s, "user:registrar"), now)
	q(`insert into maintenance_tickets (id, tenant_id, reference, venue_id, problem, detail, priority, status, reported_by, reported_at)
	   values ($1,$2,'MNT-2026-000001',$3,'Projector won''t turn on','The lamp light blinks red.','urgent','reported',$4,$5) on conflict do nothing`,
		id(s, "ticket:projector"), tid, id(s, "venue:AMPHI-A"), id(s, "user:hod_csc"), now)
	q(`insert into facility_counters (tenant_id, prefix, year, next_value) values ($1,'BK',2026,2),($1,'MNT',2026,2) on conflict do nothing`, tid)

	for i, c := range []struct {
		key, en, fr, office, handler, head, scope, gate string
		target, reopen                                  int
	}{
		{"registration", "Registration problems", "Problèmes d'inscription", "faculty", "faculty_officer", "dean", "faculty", "registration", 3, 7},
		{"fees", "Fees and payments", "Frais et paiements", "bursary", "bursar", "bursar", "institution", "fees", 5, 7},
		{"letters", "Letters and attestations", "Lettres et attestations", "registry", "registrar", "registrar", "institution", "transcripts", 5, 7},
		{"facilities", "Something broken on campus", "Un problème sur le campus", "facilities", "facilities_officer", "facilities_officer", "institution", "", 7, 7},
	} {
		q(`insert into helpdesk_categories (id, tenant_id, name_en, name_fr, office, handler_role, head_role, scope, target_days, reopen_days, gate,
		     position, active, created_at, updated_at)
		   values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,true,$13,$13) on conflict do nothing`,
			id(s, "help-category:"+c.key), tid, c.en, c.fr, c.office, c.handler, c.head, c.scope, c.target, c.reopen, c.gate, i+1, now)
	}
	raised := now.Add(-26 * time.Hour)
	req := id(s, "help-request:student01")
	q(`insert into helpdesk_requests (id, tenant_id, reference, student_id, category_id, subject, faculty_id, department_id, status, context,
	     raised_by, raised_at, target_at)
	   values ($1,$2,'HLP-2026-000001',$3,$4,'I paid but registration says fee hold',$5,$6,'open','{"gate":"registration","reason":"hold.registration"}',$7,$8,$9)
	   on conflict do nothing`,
		req, tid, id(s, "student:student01"), id(s, "help-category:registration"), id(s, "faculty:SC"), csc, id(s, "user:student01"), raised,
		raised.Add(3*24*time.Hour))
	q(`insert into helpdesk_messages (id, tenant_id, request_id, kind, author_id, from_staff, body, event, at) values
	   ($1,$2,$3,'event',null,false,'','raised',$5),($4,$2,$3,'message',$6,false,'I paid instalment 1 on 28 November at the bank (slip 0042) but the registration page still says I have a fee hold.','',$5)
	   on conflict do nothing`,
		id(s, "help-message:student01:1"), tid, req, id(s, "help-message:student01:2"), raised, id(s, "user:student01"))
	q(`insert into helpdesk_counters (tenant_id, year, next_value) values ($1,2026,2) on conflict do nothing`, tid)
}
