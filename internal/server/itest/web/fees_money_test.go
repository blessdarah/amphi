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

	"unisys/internal/server/servertest"
)

// feesSchool is a throwaway school with Money on: one programme (BSC-CSC), a current year, a
// cashier, and three enrolled students the enrolment found no fee structure for (two at level
// 200, one at level 300).
func feesSchool(t *testing.T, a *App) (slug string, year, programme uuid.UUID, today time.Time) {
	t.Helper()
	slug = throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"cashier": "cashier", "stu1": "student", "stu2": "student", "stu3": "student"})
	today = time.Now().UTC().Truncate(24 * time.Hour)
	start := today.AddDate(0, -2, 0)
	year, programme = uuid.New(), uuid.New()
	faculty, dept := uuid.New(), uuid.New()
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		steps := []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M17,M18}', enabled_modules = '{M06,M17,M18}' where id = $1`, tid)
			},
			func() error {
				return exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = any($2)`, tid,
					[]uuid.UUID{servertest.SeedID(slug, "user:stu1"), servertest.SeedID(slug, "user:stu2"), servertest.SeedID(slug, "user:stu3")})
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, published_at) values ($1, $2, $3, $4, $5, 'published', now())`,
					year, tid, fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100), start, today.AddDate(0, 8, 0))
			},
			func() error {
				return exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr, parent_id) values
					($1,$3,'faculty','SC','Science','Sciences',null),($2,$3,'department','CSC','CS','Info',$1)`, faculty, dept, tid)
			},
			func() error {
				return exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1,$2,$2,0),($1,$3,$3,0),($1,$2,$3,1)`, tid, faculty, dept)
			},
			func() error {
				return exec(`insert into programmes (id, tenant_id, department_id, code, name_en, name_fr, cycle, qualification_en, qualification_fr,
					levels, total_credits, mode, min_semester_credits, max_semester_credits, status, activated_at) values
					($1,$2,$3,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time',6,18,'active',now())`, programme, tid, dept)
			},
		}
		for i, u := range []string{"stu1", "stu2", "stu3"} {
			level := 200
			if u == "stu3" {
				level = 300
			}
			student := servertest.SeedID(slug, "student:"+u)
			steps = append(steps, func() error {
				if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
					faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'regular', 'active')`,
					student, tid, servertest.SeedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26SC%04d", i+1), programme, uuid.New(), faculty, level); err != nil {
					return err
				}
				return exec(`insert into fee_invoice_gaps (tenant_id, student_id, academic_year_id, programme_id, level, category, reason, recorded_at)
					values ($1, $2, $3, $4, $5, 'regular', 'no_structure', now())`, tid, student, year, programme, level)
			})
		}
		for _, s := range steps {
			if err := s(); err != nil {
				return err
			}
		}
		return nil
	})
	return slug, year, programme, today
}

var waiverVersion = regexp.MustCompile(`/admin/fees/waivers/([0-9a-f-]{36})/approve" class="x-inline"><input type="hidden" name="_csrf" value="[^"]*"><input type="hidden" name="version" value="(\d+)"`)

// M17 second slice in the web app: the Bursar sets a draft structure's penalty and hold
// settings, publishes it and issues the missing invoices; the invoices list filters and counts;
// a cashier requests a waiver from a student's fees page and can't approve it; the Bursar
// approves it and the balance drops; the pages render in French.
func TestWebFeesMoney(t *testing.T) {
	a := integrationApp(t)
	slug, year, programme, today := feesSchool(t, a)
	bursar, cashier := webSession(t, a, slug, "bursar"), webSession(t, a, slug, "cashier")
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	stu1 := servertest.SeedID(slug, "student:stu1")
	y := year.String()

	// A draft for level 200, priced: the first instalment was due ten days ago.
	st, _, page := bursar.post("/admin/fees/structures", url.Values{"year": {y}, "programme": {programme.String()}, "level": {"200"}, "category": {"regular"}})
	if st != 303 {
		t.Fatalf("start: %d", st)
	}
	_, body, _ := bursar.get(page)
	if st, _, _ := bursar.post(page, url.Values{"version": {versionIn(t, body)}, "item.tuition": {"300000"}, "item.registration": {"50000"},
		"inst0.percent": {"60"}, "inst0.due": {day(-10)}, "inst0.blocks": {"1"}, "inst1.percent": {"40"}, "inst1.due": {day(60)}}); st != 303 {
		t.Fatalf("price: %d", st)
	}

	// Instalments and penalties: a cap below one penalty is refused on its field, then saved.
	st, body, _ = bursar.get(page + "?tab=penalties")
	if st != 200 || !strings.Contains(body, "Late payment penalty") || !strings.Contains(body, `name="inst0.percent"`) || !strings.Contains(body, "No late penalty") {
		t.Fatalf("penalties tab: %d", st)
	}
	pen := url.Values{"version": {versionIn(t, body)}, "part": {"penalty"}, "penalty.on": {"1"}, "penalty.amount": {"10 000"}, "penalty.type": {"flat"},
		"penalty.after": {"5"}, "penalty.mode": {"per_instalment"}, "penalty.cap": {"5000"}}
	if st, body, _ := bursar.post(page+"/rules", pen); st != 422 || !strings.Contains(body, "The cap must cover at least one penalty") ||
		!strings.Contains(body, `value="10 000"`) {
		t.Fatalf("bad penalty: %d", st)
	}
	pen.Set("penalty.cap", "15000")
	if st, _, back := bursar.post(page+"/rules", pen); st != 303 || back != page+"?tab=penalties&done=saved" {
		t.Fatalf("penalty: %d %s", st, back)
	}
	if _, body, _ := bursar.get(page + "?tab=penalties"); !strings.Contains(body, "pays at most 15,000 XAF in penalties") {
		t.Fatal("penalty saved")
	}

	// Fee holds: nothing blocked is refused; then grace, blocks, who lifts and reasons.
	_, body, _ = bursar.get(page + "?tab=holds")
	holds := url.Values{"version": {versionIn(t, body)}, "part": {"holds"}, "holds.grace": {"3"}, "holds.ignore": {"1000"},
		"holds.lift": {"registrar"}, "holds.reasons": {"Payment promise signed\nScholarship pending"}}
	if st, body, _ := bursar.post(page+"/rules", holds); st != 422 || !strings.Contains(body, "Tick at least one thing a hold blocks") {
		t.Fatalf("no blocks: %d", st)
	}
	holds["holds.block"] = []string{"registration", "results"}
	if st, _, back := bursar.post(page+"/rules", holds); st != 303 || back != page+"?tab=holds&done=saved" {
		t.Fatalf("holds: %d %s", st, back)
	}
	_, body, _ = bursar.get(page + "?tab=holds")
	if !strings.Contains(body, `name="holds.block" value="results" checked`) || !strings.Contains(body, `name="holds.lift" value="registrar" checked`) ||
		!strings.Contains(body, "2 of 5 blocked") || !strings.Contains(body, "You owe 140,000 XAF") {
		t.Fatal("holds saved")
	}
	if st, _, _ := bursar.post(page+"/publish", url.Values{"version": {versionIn(t, body)}}); st != 303 {
		t.Fatalf("publish: %d", st)
	}
	if _, body, _ := bursar.get(page + "?tab=holds"); !strings.Contains(body, "Invoices keep the penalty and hold settings") || strings.Contains(body, `id="rules-form"`) {
		t.Fatal("published settings are read-only")
	}

	// Students without an invoice: two ready, one waiting for a level 300 structure.
	missing := "/admin/fees/invoices/missing?year=" + y
	st, body, _ = bursar.get(missing)
	if st != 200 || !strings.Contains(body, "26SC0001") || !strings.Contains(body, "Structure published") || !strings.Contains(body, "No structure yet") ||
		!strings.Contains(body, "Issue all 2 ready") {
		t.Fatalf("missing: %d", st)
	}
	if st, body, _ := cashier.get(missing); st != 200 || strings.Contains(body, "Issue now") {
		t.Fatalf("a cashier sees the list but doesn't issue: %d", st)
	}
	if st, _, back := bursar.post("/admin/fees/invoices/missing/issue", url.Values{"student": {stu1.String()}, "year": {y}}); st != 303 || back != missing+"&done=issued" {
		t.Fatalf("issue one: %d %s", st, back)
	}
	if st, body, _ := bursar.post("/admin/fees/invoices/missing/issue-all", url.Values{"year": {y}}); st != 200 ||
		!strings.Contains(body, "1 invoice issued") || !strings.Contains(body, "1 student still without an invoice") || !strings.Contains(body, "26SC0003") {
		t.Fatalf("issue all: %d", st)
	}

	// The invoices: both overdue (grace 3 days), filtered by tab and search.
	inv := "/admin/fees/invoices?year=" + y
	st, body, _ = bursar.get(inv)
	if st != 200 || !strings.Contains(body, "26SC0001") || !strings.Contains(body, "26SC0002") || !strings.Contains(body, "2 invoices match") ||
		!strings.Contains(body, "700,000") || !strings.Contains(body, "Without an invoice · 1") || !strings.Contains(body, "210,000 XAF overdue") {
		t.Fatalf("invoices: %d", st)
	}
	if _, body, _ := bursar.get(inv + "&tab=paid"); !strings.Contains(body, "No invoice matches") {
		t.Fatal("paid tab")
	}
	if _, body, _ := bursar.get(inv + "&tab=overdue&q=26SC0002"); !strings.Contains(body, "1 invoice matches") || strings.Contains(body, ">26SC0001<") {
		t.Fatal("overdue tab with a search")
	}
	if _, body, _ := bursar.get("/admin/fees/structures"); !strings.Contains(body, `href="/admin/fees/invoices"`) || !strings.Contains(body, `href="/admin/fees/waivers"`) {
		t.Fatal("the Money panel links invoices and waivers")
	}

	// A cashier requests a waiver from the student's fees page; too much is refused.
	fees := "/admin/fees/students/" + stu1.String() + "?year=" + y
	st, body, _ = cashier.get(fees)
	if st != 200 || !strings.Contains(body, "Request a waiver") || !strings.Contains(body, "350,000 XAF") || !strings.Contains(body, "Fee lines") {
		t.Fatalf("student fees: %d", st)
	}
	_, body, _ = cashier.get(fees + "&waiver=1")
	invoice := regexp.MustCompile(`name="invoice" value="([0-9a-f-]{36})"`).FindStringSubmatch(body)
	if invoice == nil {
		t.Fatal("waiver drawer")
	}
	w := url.Values{"invoice": {invoice[1]}, "year": {y}, "line": {"tuition"}, "mode": {"amount"}, "value": {"400000"}, "sponsor": {"Mayor of Buea"}, "reason": {"Council bursary"}}
	if st, body, _ := cashier.post("/admin/fees/students/"+stu1.String()+"/waivers", w); st != 422 || !strings.Contains(body, "at most 300,000 XAF") {
		t.Fatalf("too much: %d", st)
	}
	w.Set("value", "50 000")
	if st, _, back := cashier.post("/admin/fees/students/"+stu1.String()+"/waivers", w); st != 303 || back != fees+"&done=waiver" {
		t.Fatalf("request: %d %s", st, back)
	}
	st, body, _ = cashier.get("/admin/fees/waivers")
	if st != 200 || !strings.Contains(body, "Mayor of Buea") || !strings.Contains(body, "Waiting for the Bursar") || waiverVersion.MatchString(body) {
		t.Fatalf("a cashier's waivers: %d", st)
	}

	// The Bursar approves it: the balance drops by 50,000.
	st, body, _ = bursar.get("/admin/fees/waivers")
	m := waiverVersion.FindStringSubmatch(body)
	if st != 200 || m == nil || !strings.Contains(body, "300,000 XAF") {
		t.Fatalf("the Bursar's waivers: %d", st)
	}
	if st, _, _ := cashier.post("/admin/fees/waivers/"+m[1]+"/approve", url.Values{"version": {m[2]}}); st != 403 {
		t.Fatalf("a cashier can't approve: %d", st)
	}
	if st, _, back := bursar.post("/admin/fees/waivers/"+m[1]+"/approve", url.Values{"version": {m[2]}, "back": {"/admin/fees/waivers"}}); st != 303 ||
		back != "/admin/fees/waivers?done=approved" {
		t.Fatalf("approve: %d %s", st, back)
	}
	if _, body, _ := bursar.get(fees); !strings.Contains(body, "300,000 XAF") || !strings.Contains(body, "Approved") || !strings.Contains(body, "-50,000 XAF") {
		t.Fatal("balance after the waiver")
	}
	if _, body, _ := bursar.get("/admin/fees/waivers?tab=approved"); !strings.Contains(body, "Mayor of Buea") {
		t.Fatal("approved tab")
	}

	// French.
	if st, _, _ := bursar.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/"}}); st != 303 {
		t.Fatalf("language: %d", st)
	}
	if _, body, _ := bursar.get(inv); !strings.Contains(body, "Factures") || !strings.Contains(body, "Payées en partie") || !strings.Contains(body, "Sans facture") {
		t.Fatal("French invoices")
	}
	if _, body, _ := bursar.get(page + "?tab=holds"); !strings.Contains(body, "Blocages financiers") || !strings.Contains(body, "Qui peut lever un blocage") {
		t.Fatal("French holds tab")
	}
	if _, body, _ := bursar.get(fees); !strings.Contains(body, "Reste à payer") || !strings.Contains(body, "300 000 XAF") && !strings.Contains(body, "300 000 XAF") {
		t.Fatal("French student fees")
	}
}
