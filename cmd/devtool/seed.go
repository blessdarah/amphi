package main

import (
	"context"
	"fmt"
	"math"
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
}

var tenants = []tenantSeed{
	{ID: uuid.MustParse("019a8000-0000-7000-8000-000000000001"), Slug: "uba", Kind: "university",
		NameEN: "University of Bamenda", NameFR: "Université de Bamenda", Students: 50,
		Logins: []login{
			{"student01", "paid instalment 1, no hold"},
			{"student40", "part-paid instalment 1, registration hold"},
			{"student50", "nothing paid, registration hold"},
			{"bursar", "bursar (institution)"},
			{"hod_csc", "HOD, Computer Science: manages CSC courses"},
			{"hod_mat", "HOD, Mathematics: manages MAT courses"},
			{"registrar", "registrar (institution): manages every course, proposes faculties"},
			{"vc", "Vice-Chancellor: approves or refuses proposed faculties"},
			{"dean_sc", "Dean, Faculty of Science: approves, closes and retires its programmes"},
			{"vdp_sc", "Vice-Dean for programmes, Faculty of Science: edits its programmes"},
			{"sysadmin", "system administrator: time zone, currency and default language of the institution"},
		}},
	{ID: uuid.MustParse("019a8000-0000-7000-8000-000000000002"), Slug: "inst", Kind: "affiliated_institute",
		NameEN: "Affiliated Institute", NameFR: "Institut affilié", Students: 5,
		Logins: []login{{"student01", "paid instalment 1"}}},
	{ID: uuid.MustParse("019a8000-0000-7000-8000-000000000003"), Slug: "newu", Kind: "university",
		NameEN: "New University", NameFR: "Nouvelle Université", Onboarding: true,
		Logins: []login{{"registrar", "registrar of a school being set up: faculties are created active"},
			{"sysadmin", "system administrator of the school being set up"}}},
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
			// staff records (A-04), so both appear in GET /v1/staff
			for _, st := range []struct {
				person uuid.UUID
				number string
				key    string
			}{{pid, "NEWU/0001", "registrar"}, {spid, "NEWU/0002", "sysadmin"}} {
				q(`insert into staff_members (tenant_id, person_id, staff_number, contract, email) values ($1,$2,$3,'permanent',$4)
				   on conflict do nothing`, t.ID, st.person, st.number, st.key+"@"+s+".localhost")
			}
			return tx.SendBatch(ctx, b).Close()
		}

		// calendar + org tree (foundation stubs)
		year := id(s, "year:2026/27")
		q(`insert into academic_years (id, tenant_id, code, starts_on, ends_on) values ($1,$2,'2026/27',$3,$4) on conflict do nothing`,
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
		for _, key := range []string{"bursar", "cashier", "officer", "hod_csc", "hod_mat", "registrar", "vc", "dean_sc", "vdp_sc", "sysadmin"} {
			staffMember(key)
		}
		grant(sysadmin, "system_admin", "institution", nil)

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
				q(`insert into holds (id, tenant_id, student_id, kind, source_type, source_ref, status, placed_at)
				   values ($1,$2,$3,'registration','invoice_instalment',$4,'active','2026-10-16T00:05:00Z') on conflict do nothing`,
					id(s, "hold:"+key), t.ID, sid, inv.String()+":1")
			}
		}
		return tx.SendBatch(ctx, b).Close()
	})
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
