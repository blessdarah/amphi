//go:build integration

package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// scholSchool is a throwaway school with Money on: a faculty (SC), a programme with a published
// structure (tuition 300 000, medical 50 000) for level 200 regular, four students of the
// faculty enrolled this year (stu4 in the evening category) with their invoices issued, and the
// Bursar, the VC, the Dean of SC and a lecturer.
func scholSchool(t *testing.T, a *App) (slug string, faculty uuid.UUID, students map[string]uuid.UUID) {
	t.Helper()
	slug = throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"vc": "vice_chancellor", "dean": "dean", "lect": "lecturer",
		"stu1": "student", "stu2": "student", "stu3": "student", "stu4": "student"})
	faculty, year, programme, structure := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	students = map[string]uuid.UUID{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		start := today.AddDate(0, -2, 0)
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M17,M18}', enabled_modules = '{M06,M17,M18}' where id = $1`, tid)
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr) values ($1, $2, 'faculty', 'SC', 'Science', 'Sciences')`, faculty, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1, $2, $2, 0)`, tid, faculty)
			},
			func() error {
				return exec(`update role_assignments set scope_type = 'faculty', scope_id = $3 where tenant_id = $1 and user_id = $2`,
					tid, seedID(slug, "user:dean"), faculty)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, published_at) values ($1, $2, $3, $4, $5, 'published', now())`,
					year, tid, fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100), start, today.AddDate(0, 8, 0))
			},
			func() error {
				return exec(`insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at)
					values ($1, $2, $3, $4, 200, 'regular', 1, 'published', now())`, structure, tid, year, programme)
			},
			func() error {
				return exec(`insert into fee_structure_items (tenant_id, structure_id, item_code, amount) values ($1, $2, 'tuition', 300000), ($1, $2, 'medical', 50000)`,
					tid, structure)
			},
			func() error {
				return exec(`insert into fee_structure_instalments (tenant_id, structure_id, seq, percent, due_on, blocks_registration)
					values ($1, $2, 1, 40, $3, true), ($1, $2, 2, 60, $4, false)`, tid, structure, today.AddDate(0, 1, 0), today.AddDate(0, 3, 0))
			},
		}
		for i, u := range []string{"stu1", "stu2", "stu3", "stu4"} {
			id, category := seedID(slug, "student:"+u), "regular"
			if u == "stu4" {
				category = "evening"
			}
			students[u] = id
			steps = append(steps, func() error {
				if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, seedID(slug, "user:"+u)); err != nil {
					return err
				}
				if err := exec(`update persons set sex = 'female' where tenant_id = $1 and id = $2`, tid, seedID(slug, "person:"+u)); err != nil {
					return err
				}
				if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
					faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, $9, 'active')`,
					id, tid, seedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26SC%04d", i+1), programme, uuid.New(), faculty, category); err != nil {
					return err
				}
				return exec(`insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at) values ($1, $2, $3, 200, now())`,
					tid, id, year)
			})
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	// Issue stu1's and stu2's invoices as enrolment does.
	tenant := tenantBySlug(t, a, slug)
	sys := actor.With(tenancy.With(context.Background(), tenant), actor.System(actor.KindSystem))
	for _, u := range []string{"stu1", "stu2"} {
		payload, _ := json.Marshal(map[string]any{"studentId": students[u], "programmeId": programme, "level": 200,
			"category": "regular", "academicYearId": year, "origin": "matriculated"})
		e := outbox.Envelope{ID: uuid.New(), TenantID: tenant.ID, Type: "lifecycle.StudentEnrolled.v1", AggregateID: students[u], Seq: 1,
			Payload: payload, OccurredAt: time.Now()}
		if err := a.DB().Tx(sys, func(ctx context.Context) error { return a.Fees().OnStudentEnrolled(ctx, e) }); err != nil {
			t.Fatalf("enrol %s: %v", u, err)
		}
	}
	return slug, faculty, students
}

var (
	schemeLink     = regexp.MustCompile(`/admin/fees/scholarships/([0-9a-f-]{36})\?done=created`)
	nominationLink = regexp.MustCompile(`/admin/fees/scholarships/nominations/([0-9a-f-]{36})`)
	tickValue      = regexp.MustCompile(`name="id" value="([0-9a-f-]{36}):(\d+)"`)
	awardVersion   = regexp.MustCompile(`name="award" value="[0-9a-f-]{36}"[^<]*<input type="hidden" name="version" value="(\d+)"`)
)

// rowWith is the table row of body that holds text.
func rowWith(t *testing.T, body, text string) string {
	t.Helper()
	for _, row := range strings.Split(body, "<tr") {
		if strings.Contains(row, text) {
			return row
		}
	}
	t.Fatalf("no row with %s", text)
	return ""
}

func discounts(t *testing.T, a *App, slug string, student uuid.UUID) int64 {
	t.Helper()
	st, b := servertest.As(t, a, slug, "bursar").Do("GET", "/v1/students/"+student.String()+"/fees", nil)
	if st != 200 {
		t.Fatalf("fees: %d %v", st, b)
	}
	f, _ := b["invoice"].(map[string]any)["summary"].(map[string]any)["discounts"].(float64)
	return int64(f)
}

// P2-11 in the web app: the Bursar drafts a scheme with conditions and its match count and
// submits it; the VC approves; the Dean nominates two students (over budget, flagged); the
// Bursar approves one and rejects the other; the award is a discount on the invoice; the Dean
// asks for a revocation and the Bursar revokes; a lecturer has no access; French renders.
func TestWebScholarships(t *testing.T) {
	a := integrationApp(t)
	slug, faculty, students := scholSchool(t, a)
	bursar, vc, dean := webSession(t, a, slug, "bursar"), webSession(t, a, slug, "vc"), webSession(t, a, slug, "dean")

	// No scheme yet: the first-scheme state; a lecturer gets the no-access page.
	if st, body, _ := bursar.get("/admin/fees/scholarships"); st != 200 || !strings.Contains(body, "No scholarship schemes yet") ||
		!strings.Contains(body, "/admin/fees/scholarships/new?preset=merit") {
		t.Fatalf("empty state: %d", st)
	}
	if st, body, _ := webSession(t, a, slug, "lect").get("/admin/fees/scholarships"); st != 403 || !strings.Contains(body, "Who can do what") ||
		!strings.Contains(body, "Own faculty") {
		t.Fatalf("lecturer: %d", st)
	}
	if st, _, _ := dean.get("/admin/fees/scholarships/new"); st != 403 {
		t.Fatalf("a Dean doesn't draft schemes: %d", st)
	}

	// The drawer: conditions as rows, the match count, the "below one award" check.
	form := url.Values{"name": {"Science Excellence Award"}, "code": {"SEA"}, "type": {"fixed"}, "value": {"75000"}, "items": {"tuition"},
		"renewal": {"none"}, "funded": {"university"}, "cap": {"50000"}, "conds": {"3"},
		"cond.0.field": {"level"}, "cond.0.op": {"ge"}, "cond.0.value": {"200"},
		"cond.1.field": {"faculty"}, "cond.1.op": {"eq"}, "cond.1.value": {faculty.String()},
		"cond.2.field": {"category"}, "cond.2.op": {"eq"}, "cond.2.value": {"regular"}}
	check := url.Values{}
	for k, v := range form {
		check[k] = v
	}
	check.Set("do", "check")
	if st, body, _ := bursar.post("/admin/fees/scholarships", check); st != 200 || !strings.Contains(body, "3 students match now") ||
		!strings.Contains(body, "New scholarship scheme") {
		t.Fatalf("match count: %d", st)
	}
	add := url.Values{}
	for k, v := range form {
		add[k] = v
	}
	add.Set("do", "add")
	add.Set("add", "cgpa")
	if st, body, _ := bursar.post("/admin/fees/scholarships", add); st != 200 || !strings.Contains(body, `name="cond.3.field" value="cgpa"`) ||
		!strings.Contains(body, "checked after each results release") {
		t.Fatalf("add a CGPA row: %d", st)
	}
	form.Set("do", "save")
	if st, body, _ := bursar.post("/admin/fees/scholarships", form); st != 422 || !strings.Contains(body, "Below one award (75,000 XAF)") {
		t.Fatalf("below one award: %d", st)
	}
	form.Set("cap", "100000")
	st, _, to := bursar.post("/admin/fees/scholarships", form)
	m := schemeLink.FindStringSubmatch(to)
	if st != 303 || m == nil {
		t.Fatalf("save draft: %d %s", st, to)
	}
	scheme := "/admin/fees/scholarships/" + m[1]
	st, body, _ := bursar.get(scheme + "?done=created")
	if st != 200 || !strings.Contains(body, "Scheme saved as a draft") || !strings.Contains(body, "Level ≥ 200") || !strings.Contains(body, "Faculty = Science") ||
		!strings.Contains(body, "3 students match today") || !strings.Contains(body, "Submit for approval") {
		t.Fatalf("draft record: %d", st)
	}
	if st, _, to := bursar.post(scheme+"/submit", url.Values{"version": {"1"}}); st != 303 || !strings.HasSuffix(to, "done=submitted") {
		t.Fatalf("submit: %d %s", st, to)
	}

	// Only the VC approves: the Bursar who submitted it can't.
	if st, _, _ := bursar.post(scheme+"/approve", url.Values{"version": {"2"}}); st != 403 {
		t.Fatalf("bursar approves: %d", st)
	}
	st, body, _ = vc.get("/admin/fees/scholarships")
	if st != 200 || !strings.Contains(body, "Science Excellence Award") || !strings.Contains(body, `action="`+scheme+`/approve"`) {
		t.Fatalf("VC sees the pending scheme: %d", st)
	}
	if st, body, _ := vc.get(scheme); st != 200 || !strings.Contains(body, "Waiting for your approval") {
		t.Fatalf("VC record: %d", st)
	}
	if st, _, to := vc.post(scheme+"/approve", url.Values{"version": {"2"}, "from": {"list"}}); st != 303 || !strings.Contains(to, "done=approved") {
		t.Fatalf("approve: %d %s", st, to)
	}

	// The Dean nominates two students; 150 000 > the cap of 100 000: flagged.
	st, body, _ = dean.get(scheme + "/nominate")
	if st != 200 || !strings.Contains(body, "26SC0001") || !strings.Contains(body, "26SC0003") || strings.Contains(body, "26SC0004") ||
		!strings.Contains(body, "75,000 XAF") {
		t.Fatalf("eligible students: %d", st)
	}
	pick := func(body, matricule string) string {
		m := tickValue.FindStringSubmatch(rowWith(t, body, matricule))
		if m == nil {
			t.Fatalf("no tick box for %s", matricule)
		}
		return m[1] + ":" + m[2]
	}
	st, _, to = dean.post(scheme+"/nominate", url.Values{"do": {"nominate"}, "reason": {"Top of level 200"},
		"id": {pick(body, "26SC0001"), pick(body, "26SC0002")}})
	if st != 303 || !strings.Contains(to, "n=2") || !strings.Contains(to, "over=1") {
		t.Fatalf("nominate: %d %s", st, to)
	}
	if _, body, _ := dean.get(to); !strings.Contains(body, "2 students nominated") || !strings.Contains(body, "flagged for the Bursar") {
		t.Fatal("nominated notice")
	}

	// The Bursar's queue, then the batch: approve stu1, reject stu2.
	st, body, _ = bursar.get("/admin/fees/scholarships/nominations")
	m = nominationLink.FindStringSubmatch(body)
	if st != 200 || m == nil || !strings.Contains(body, "Science Excellence Award") {
		t.Fatalf("queue: %d", st)
	}
	batch := "/admin/fees/scholarships/nominations/" + m[1]
	st, body, _ = bursar.get(batch)
	if st != 200 || !strings.Contains(body, "Dean&#39;s note: Top of level 200") || !strings.Contains(body, "Approve selected") {
		t.Fatalf("batch: %d", st)
	}
	award1, award2 := pick(body, "26SC0001"), pick(body, "26SC0002")
	if st, body, _ := bursar.post(batch, url.Values{"do": {"approve"}, "id": {award1}, "back": {batch}}); st != 200 || !strings.Contains(body, "1 award approved") {
		t.Fatalf("approve one: %d", st)
	}
	if st, body, _ := bursar.post(batch, url.Values{"do": {"reject"}, "id": {award2}, "reason": {"Not this year"}}); st != 200 || !strings.Contains(body, "1 nomination not selected") {
		t.Fatalf("reject one: %d", st)
	}
	if _, body, _ := bursar.get(scheme); !strings.Contains(rowWith(t, body, "26SC0001"), "Awarded") || strings.Contains(body, "26SC0002") {
		t.Fatal("recipients: stu1 awarded")
	}
	if d := discounts(t, a, slug, students["stu1"]); d != -75000 {
		t.Fatalf("discount on the invoice: %d", d)
	}

	// The Dean asks for a revocation; the Bursar revokes with the Dean's reason.
	awardID := strings.Split(award1, ":")[0]
	st, body, _ = dean.get(scheme + "?revoke=" + awardID)
	if st != 200 || !strings.Contains(body, "Send revoke request") {
		t.Fatalf("revoke request dialog: %d", st)
	}
	vm := awardVersion.FindStringSubmatch(body)
	if vm == nil {
		t.Fatal("no award version")
	}
	if st, _, _ := dean.post(scheme+"/request-revoke", url.Values{"award": {awardID}, "version": {vm[1]}}); st != 422 {
		t.Fatalf("a request needs a reason: %d", st)
	}
	if st, _, to := dean.post(scheme+"/request-revoke", url.Values{"award": {awardID}, "version": {vm[1]}, "reason": {"Left the programme"}}); st != 303 || !strings.Contains(to, "revoke_asked") {
		t.Fatalf("request revoke: %d %s", st, to)
	}
	st, body, _ = bursar.get(scheme + "?revoke=" + awardID)
	if st != 200 || !strings.Contains(body, "The Dean asked for this") || !strings.Contains(body, "Left the programme") {
		t.Fatalf("revoke dialog: %d", st)
	}
	vm = awardVersion.FindStringSubmatch(body)
	if st, _, to := bursar.post(scheme+"/revoke", url.Values{"award": {awardID}, "version": {vm[1]}}); st != 303 || !strings.Contains(to, "done=revoked") {
		t.Fatalf("revoke: %d %s", st, to)
	}
	if d := discounts(t, a, slug, students["stu1"]); d != 0 {
		t.Fatalf("discount given back: %d", d)
	}

	// French.
	if st, _, _ := bursar.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/"}}); st != 303 {
		t.Fatalf("language: %d", st)
	}
	if _, body, _ := bursar.get("/admin/fees/scholarships"); !strings.Contains(body, `lang="fr"`) || !strings.Contains(body, "Bourses et exonérations") ||
		!strings.Contains(body, "Les bourses en bref") {
		t.Fatal("French list")
	}
	if _, body, _ := bursar.get(scheme + "?tab=revoked"); !strings.Contains(body, "Paramètres du programme") || !strings.Contains(body, "Révoquée") {
		t.Fatal("French record")
	}
}
