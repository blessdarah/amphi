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

// M17 holds through the real router: the Registrar places a documents hold from a student's
// record (and can't place a fee hold), the holds list's tabs, filters and counts, the Students
// panel and the All students Holds column, a cashier and the Registrar told why they can't lift a
// system fee hold, a bulk lift that reports its refusal, the student's banners on /fees and Home
// and their /holds page (in French too), the Bursar lifting the fee hold with a reason, and the
// lifted holds gone from the student's pages.
func TestWebHolds(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"stu1": "student", "stu2": "student", "cashier": "cashier"})
	today := time.Now().UTC().Truncate(24 * time.Hour)
	stu1, stu2 := seedID(slug, "student:stu1"), seedID(slug, "student:stu2")
	feeHold := uuid.New()
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		faculty, dept, prog, year, structure := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		start := today.AddDate(0, -2, 0)
		for _, step := range []func() error{
			func() error {
				return exec(`update tenants set licensed_modules = '{M06,M07,M17}', enabled_modules = '{M06,M07,M17}' where id = $1`, tid)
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
					levels, total_credits, mode, status, activated_at) values ($1,$2,$3,'BSC-CSC','CS','Info','licence','BSc','Licence',3,180,'full_time','active',now())`,
					prog, tid, dept)
			},
			func() error {
				return exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, published_at) values ($1, $2, $3, $4, $5, 'published', now())`,
					year, tid, fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100), start, today.AddDate(0, 8, 0))
			},
			func() error {
				return exec(`insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at)
					values ($1, $2, $3, $4, 200, 'regular', 1, 'published', now())`, structure, tid, year, prog)
			},
		} {
			if err := step(); err != nil {
				return err
			}
		}
		for i, u := range []string{"stu1", "stu2"} {
			if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, seedID(slug, "user:"+u)); err != nil {
				return err
			}
			student, invoice := seedID(slug, "student:"+u), seedID(slug, "invoice:"+u)
			if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, 'regular', 'active')`,
				student, tid, seedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26HW%04d", i+1), prog, uuid.New(), faculty); err != nil {
				return err
			}
			if err := exec(`insert into invoices (id, tenant_id, student_id, academic_year_id, structure_id, status, total, issued_at)
				values ($1, $2, $3, $4, $5, 'issued', 350000, now())`, invoice, tid, student, year, structure); err != nil {
				return err
			}
			if err := exec(`insert into invoice_lines (tenant_id, invoice_id, item_code, amount) values ($1, $2, 'tuition', 350000)`, tid, invoice); err != nil {
				return err
			}
			if err := exec(`insert into invoice_instalments (tenant_id, invoice_id, seq, amount, due_on, blocks_registration) values
				($1, $2, 1, 150000, $3, true), ($1, $2, 2, 200000, $4, false)`, tid, invoice, today.AddDate(0, 0, -5+i*10), today.AddDate(0, 2, 0)); err != nil {
				return err
			}
		}
		// stu1's instalment 1 is overdue: the system's fee hold, lifted by hand only by the Bursar
		return exec(`insert into holds (id, tenant_id, student_id, kind, blocks, lift_roles, reason, source_type, source_ref, status, placed_at)
			values ($1, $2, $3, 'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment', $4, 'active', now())`,
			feeHold, tid, stu1, seedID(slug, "invoice:stu1").String()+":1")
	})
	registrar, bursar, cashier := webSession(t, a, slug, "registrar"), webSession(t, a, slug, "bursar"), webSession(t, a, slug, "cashier")
	s1, s2 := webSession(t, a, slug, "stu1"), webSession(t, a, slug, "stu2")
	record := "/admin/students/" + stu2.String()

	// The record's Holds panel: nothing yet, and Place hold for the Registrar.
	st, body, _ := registrar.get(record)
	must(t, "record panel", st == 200 && strings.Contains(body, `id="holds"`) && strings.Contains(body, "No hold in force") &&
		strings.Contains(body, `href="`+record+`?place=1#holds"`), body)
	// The drawer offers only the kinds the Registrar places: documents, library, other; not fee.
	st, body, _ = registrar.get(record + "?place=1")
	must(t, "place drawer", st == 200 && strings.Contains(body, `id="place-drawer"`) && strings.Contains(body, `name="kind" value="documents"`) &&
		!strings.Contains(body, `name="kind" value="fee"`) && strings.Contains(body, "Missing document") && strings.Contains(body, "26HW0002"), body)
	place := func(kind, reason string, blocks ...string) (int, string, string) {
		return registrar.post("/admin/students/holds/place", url.Values{"back": {record}, "kind": {kind}, "reason": {reason},
			"blocks": blocks, "note": {"Medical certificate missing since matriculation"}})
	}
	st, body, _ = place("fee", "unpaid_balance", "registration")
	must(t, "registrar can't place a fee hold", st == 422 && strings.Contains(body, "Your role doesn&#39;t place this kind of hold") &&
		strings.Contains(body, `id="place-drawer"`), body)
	st, body, _ = place("documents", "missing_document")
	must(t, "blocks needed", st == 422 && strings.Contains(body, "Choose at least one thing the hold blocks"), body)
	st, _, to := place("documents", "missing_document", "registration", "transcripts")
	must(t, "placed", st == 303 && to == record+"?held=placed", to)
	st, body, _ = registrar.get(to)
	must(t, "record after placing", st == 200 && strings.Contains(body, "Hold placed") && strings.Contains(body, "Documents hold") &&
		strings.Contains(body, "Missing document") && strings.Contains(body, "Get transcripts and attestations") &&
		strings.Contains(body, "Medical certificate missing") && strings.Contains(body, "Lifted by Registrar"), body)

	// The list: tabs with counts, filters, the Students panel's entry and the All students column.
	st, body, _ = registrar.get("/admin/students/holds")
	must(t, "list", st == 200 && strings.Contains(body, "Fee hold") && strings.Contains(body, "Documents hold") &&
		strings.Contains(body, "2 holds match") && strings.Contains(body, `href="/admin/students/holds"`), body)
	_, body, _ = registrar.get("/admin/students/holds?kind=documents")
	docHold := first(t, `/admin/students/holds\?kind=documents&amp;lift=([0-9a-f-]{36})`, body)
	must(t, "kind filter", strings.Contains(body, "1 hold matches") && strings.Contains(body, "26HW0002") && !strings.Contains(body, "26HW0001"), body)
	_, body, _ = registrar.get("/admin/students/holds?by=system")
	must(t, "placed by the system", strings.Contains(body, "1 hold matches") && strings.Contains(body, "26HW0001") &&
		!strings.Contains(body, "26HW0002") && strings.Contains(body, "System"), body)
	_, body, _ = registrar.get("/admin/students/holds?status=lifted")
	must(t, "lifted tab empty", strings.Contains(body, "No holds here"), body)
	_, body, _ = registrar.get("/admin/students")
	must(t, "holds column", strings.Contains(body, `href="/admin/students/holds?student=`+stu2.String()+`"`) && strings.Contains(body, "1 hold"), body)

	// Who can't lift the system fee hold sees why, and who can.
	_, body, _ = cashier.get("/admin/students/holds?lift=" + feeHold.String())
	must(t, "cashier can't lift", strings.Contains(body, `id="lift-drawer"`) && strings.Contains(body, "You don&#39;t have access to this") &&
		strings.Contains(body, "Ask someone who can: Bursar") && !strings.Contains(body, `id="lift-form"`), body)
	_, body, _ = registrar.get("/admin/students/holds?lift=" + feeHold.String())
	must(t, "registrar can't lift a fee hold", strings.Contains(body, "Your role can&#39;t lift this hold"), body)
	if st, _, _ := registrar.post("/admin/students/holds/"+feeHold.String()+"/lift", url.Values{"reason": {"resolved"}, "version": {"1"}}); st != 403 {
		t.Fatalf("registrar lift post: %d", st)
	}

	// The students' banners: the fee hold with what is owed and Pay; the documents hold with its
	// reason, what lifts it and /holds.
	st, body, _ = s1.get("/fees")
	must(t, "fee banner on /fees", st == 200 && strings.Contains(body, "Your registration is on hold") &&
		strings.Contains(body, "You owe 150,000 XAF") && strings.Contains(body, `href="/fees/pay?seq=1"`), body)
	_, body, _ = s1.get("/")
	must(t, "fee banner on Home", strings.Contains(body, "Your registration is on hold") && strings.Contains(body, "You owe 150,000 XAF"), body)
	_, body, _ = s2.get("/")
	must(t, "documents banner on Home", strings.Contains(body, "Your registration and transcripts are on hold") &&
		strings.Contains(body, "Hand in the missing document") && strings.Contains(body, `href="/holds"`), body)
	_, body, _ = s2.get("/fees")
	must(t, "documents banner on /fees", strings.Contains(body, "Your registration and transcripts are on hold") &&
		!strings.Contains(body, "Medical certificate"), body)
	st, body, _ = s2.get("/holds")
	must(t, "holds page", st == 200 && strings.Contains(body, "Your holds") && strings.Contains(body, "Documents hold") &&
		strings.Contains(body, "While the hold is on") && !strings.Contains(body, "Medical certificate"), body)

	// French.
	if st, _, _ := s2.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/holds"}}); st != 303 {
		t.Fatalf("language: %d", st)
	}
	_, body, _ = s2.get("/holds")
	must(t, "holds in French", strings.Contains(body, "Vos blocages") && strings.Contains(body, "Pendant le blocage") &&
		strings.Contains(body, "Blocage pour documents"), body)
	_, body, _ = s2.get("/")
	must(t, "banner in French", strings.Contains(body, "Bloqués pour vous : inscription et relevés de notes"), body)
	s2.post("/me/language", url.Values{"lang": {"en"}, "next": {"/"}})
	registrar.post("/me/language", url.Values{"lang": {"fr"}, "next": {"/"}})
	_, body, _ = registrar.get("/admin/students/holds")
	must(t, "list in French", strings.Contains(body, "Blocages") && strings.Contains(body, "En vigueur") && strings.Contains(body, "Poser un blocage"), body)
	registrar.post("/me/language", url.Values{"lang": {"en"}, "next": {"/"}})

	// A bulk lift by the Registrar: the documents hold goes, the fee hold is refused, by student.
	st, body, _ = registrar.post("/admin/students/holds/bulk", url.Values{"do": {"lift"}, "reason": {"Certificate handed in"},
		"id": {feeHold.String() + ":1", docHold + ":1"}, "back": {"/admin/students/holds"}})
	must(t, "bulk lift", st == 200 && strings.Contains(body, "1 couldn&#39;t be lifted") && strings.Contains(body, "1 hold lifted") &&
		strings.Contains(body, "26HW0001") && strings.Contains(body, "Your role can&#39;t lift this hold"), body)
	_, body, _ = s2.get("/")
	must(t, "lifted hold gone from Home", !strings.Contains(body, "are on hold"), body)
	_, body, _ = s2.get("/holds")
	must(t, "lifted hold folded away", strings.Contains(body, "No hold on your account") && strings.Contains(body, "1 lifted hold") &&
		strings.Contains(body, "Certificate handed in"), body)

	// The Bursar lifts the system fee hold with a reason from the list offered.
	st, body, _ = bursar.get("/admin/students/holds?lift=" + feeHold.String())
	must(t, "bursar lift drawer", st == 200 && strings.Contains(body, `id="lift-form"`) && strings.Contains(body, "Payment promise signed"), body)
	lift := func(reason string) (int, string, string) {
		return bursar.post("/admin/students/holds/"+feeHold.String()+"/lift", url.Values{"reason": {reason}, "version": {"1"},
			"back": {"/admin/students/holds?kind=fee"}})
	}
	st, body, _ = lift("other")
	must(t, "lift needs words for Other", st == 422 && strings.Contains(body, "Give a reason"), body)
	st, _, to = lift("payment_promise")
	must(t, "bursar lifts", st == 303 && to == "/admin/students/holds?held=lifted&kind=fee", to)
	_, body, _ = bursar.get("/admin/students/holds?status=lifted")
	must(t, "lifted tab", strings.Contains(body, "Payment promise signed") && strings.Contains(body, "2 holds match"), body)
	_, body, _ = s1.get("/fees")
	must(t, "fee banner gone", !strings.Contains(body, "Your registration is on hold"), body)
	if regexp.MustCompile(`Your [a-z ]+ (is|are) on hold`).MatchString(body) {
		t.Fatalf("a banner is left: %s", body)
	}

	// The Bursar places fee holds but can't read student records: the drawer's search goes through
	// the hold service, so they still find the student from the list and place one.
	st, body, _ = bursar.post("/admin/students/holds/place", url.Values{"back": {"/admin/students/holds"}, "do": {"search"}, "q": {"26HW0002"}})
	must(t, "bursar finds a student", st == 200 && strings.Contains(body, "26HW0002") && strings.Contains(body, stu2.String()), body)
	st, _, to = bursar.post("/admin/students/holds/place", url.Values{"back": {"/admin/students/holds"}, "student": {stu2.String()},
		"kind": {"fee"}, "reason": {"unpaid_balance"}, "blocks": {"registration"}})
	must(t, "bursar places a fee hold from the list", st == 303 && strings.HasPrefix(to, "/admin/students/holds"), to)
}
