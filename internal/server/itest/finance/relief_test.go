//go:build integration

package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// M17 second slice (LLD M17 §10.1, §10.3) in a throwaway school: a current year, a faculty, three
// students enrolled at level 200 'regular' (stu1 female) and one 'evening', and a published
// structure for 'regular': tuition 300 000 + medical 50 000, 40 % due 20 days ago (blocks
// registration) and 60 % due in two months, a 10 000 penalty after 15 days (cap 15 000), 15 grace
// days and a 5 000 threshold.
type feeRig struct {
	t                        *testing.T
	a                        *server.App
	slug                     string
	tenant                   tenancy.Tenant
	year, faculty, programme uuid.UUID
	structure                uuid.UUID
	students                 map[string]uuid.UUID
}

func newFeeRig(t *testing.T) *feeRig {
	a := integrationApp(t)
	slug := servertest.ThrowawaySchool(t)
	servertest.AddPeople(t, a, slug, map[string]string{"cashier": "cashier", "bursar2": "bursar", "vc": "vice_chancellor",
		"dean": "dean", "stu1": "student", "stu2": "student", "stu3": "student", "stu4": "student"})
	r := &feeRig{t: t, a: a, slug: slug, year: uuid.New(), faculty: uuid.New(), programme: uuid.New(), structure: uuid.New(),
		students: map[string]uuid.UUID{}}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		if err := exec(`update tenants set licensed_modules = '{M06,M17,M18}', enabled_modules = '{M06,M17,M18}' where id = $1`, tid); err != nil {
			return err
		}
		if err := exec(`insert into org_units (id, tenant_id, type, code, name_en, name_fr) values ($1, $2, 'faculty', 'SC', 'Science', 'Sciences')`, r.faculty, tid); err != nil {
			return err
		}
		if err := exec(`insert into org_closure (tenant_id, ancestor_id, descendant_id, depth) values ($1, $2, $2, 0)`, tid, r.faculty); err != nil {
			return err
		}
		if err := exec(`update role_assignments set scope_type = 'faculty', scope_id = $3 where tenant_id = $1 and user_id = $2`,
			tid, servertest.SeedID(slug, "user:dean"), r.faculty); err != nil {
			return err
		}
		start := today.AddDate(0, -2, 0)
		if err := exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, published_at) values ($1, $2, $3, $4, $5, 'published', now())`,
			r.year, tid, fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100), start, today.AddDate(0, 8, 0)); err != nil {
			return err
		}
		if err := exec(`insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at,
			penalty_amount, penalty_type, penalty_after_days, penalty_mode, penalty_cap, hold_grace_days, hold_ignore_below, hold_blocks, hold_lift_roles)
			values ($1, $2, $3, $4, 200, 'regular', 1, 'published', now(), 10000, 'flat', 15, 'per_instalment', 15000, 15, 5000,
			'{registration,results}', '{bursar,director_student_affairs}')`, r.structure, tid, r.year, r.programme); err != nil {
			return err
		}
		if err := exec(`insert into fee_structure_items (tenant_id, structure_id, item_code, amount) values ($1, $2, 'tuition', 300000), ($1, $2, 'medical', 50000)`,
			tid, r.structure); err != nil {
			return err
		}
		if err := exec(`insert into fee_structure_instalments (tenant_id, structure_id, seq, percent, due_on, blocks_registration)
			values ($1, $2, 1, 40, $3, true), ($1, $2, 2, 60, $4, false)`, tid, r.structure, today.AddDate(0, 0, -20), today.AddDate(0, 2, 0)); err != nil {
			return err
		}
		for i, u := range []string{"stu1", "stu2", "stu3", "stu4"} {
			id, category, sex := servertest.SeedID(slug, "student:"+u), "regular", "male"
			if u == "stu1" {
				sex = "female"
			}
			if u == "stu4" {
				category = "evening"
			}
			r.students[u] = id
			if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, servertest.SeedID(slug, "user:"+u)); err != nil {
				return err
			}
			if err := exec(`update persons set sex = $3 where tenant_id = $1 and id = $2`, tid, servertest.SeedID(slug, "person:"+u), sex); err != nil {
				return err
			}
			if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, $9, 'active')`,
				id, tid, servertest.SeedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26SC%04d", i+1), r.programme, uuid.New(), r.faculty, category); err != nil {
				return err
			}
			if err := exec(`insert into student_year_enrolments (tenant_id, student_id, academic_year_id, level, enrolled_at) values ($1, $2, $3, 200, now())`,
				tid, id, r.year); err != nil {
				return err
			}
		}
		return nil
	})
	r.tenant = tenantBySlug(t, a, slug)
	return r
}

func (r *feeRig) as(u string) servertest.Caller { return servertest.As(r.t, r.a, r.slug, u) }

func (r *feeRig) sysctx() context.Context {
	return actor.With(tenancy.With(context.Background(), r.tenant), actor.System(actor.KindSystem))
}

// enrol delivers lifecycle.StudentEnrolled.v1 to fee's subscriber, as the dispatcher does.
func (r *feeRig) enrol(u, category string) {
	r.t.Helper()
	payload, _ := json.Marshal(map[string]any{"studentId": r.students[u], "programmeId": r.programme, "level": 200,
		"category": category, "academicYearId": r.year, "origin": "matriculated"})
	e := outbox.Envelope{ID: uuid.New(), TenantID: r.tenant.ID, Type: "lifecycle.StudentEnrolled.v1", AggregateID: r.students[u], Seq: 1,
		Payload: payload, OccurredAt: time.Now()}
	if err := r.a.DB().Tx(r.sysctx(), func(ctx context.Context) error { return r.a.Fees().OnStudentEnrolled(ctx, e) }); err != nil {
		r.t.Fatalf("enrol %s: %v", u, err)
	}
}

func (r *feeRig) pay(invoice uuid.UUID, amount int64) uuid.UUID {
	r.t.Helper()
	pid := uuid.New()
	payload, _ := json.Marshal(map[string]any{"paymentId": pid, "invoiceId": invoice, "amount": amount})
	e := outbox.Envelope{ID: uuid.New(), TenantID: r.tenant.ID, Type: "finance.PaymentConfirmed.v1", AggregateID: pid, Seq: 1, Payload: payload}
	for range 2 { // redelivered: nothing more
		if err := r.a.DB().Tx(r.sysctx(), func(ctx context.Context) error { return r.a.Fees().OnPaymentConfirmed(ctx, e) }); err != nil {
			r.t.Fatalf("pay: %v", err)
		}
	}
	return pid
}

type event struct {
	Seq     int64
	Payload map[string]any
}

func (r *feeRig) events(typ string) []event {
	r.t.Helper()
	var out []event
	err := r.a.DB().ReadTx(r.sysctx(), func(ctx context.Context) error {
		rows, err := servertest.Query(ctx, `select aggregate_seq, payload from outbox_events where tenant_id = $1 and type = $2
			order by occurred_at, aggregate_seq`, r.tenant.ID, typ)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (event, error) {
			var e event
			var b []byte
			if err := row.Scan(&e.Seq, &b); err != nil {
				return e, err
			}
			return e, json.Unmarshal(b, &e.Payload)
		})
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *feeRig) invoiceOf(u string) uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	err := r.a.DB().ReadTx(r.sysctx(), func(ctx context.Context) error {
		return servertest.QueryRow(ctx, `select id from invoices where tenant_id = $1 and student_id = $2`, r.tenant.ID, r.students[u]).Scan(&id)
	})
	if err != nil {
		r.t.Fatalf("invoice of %s: %v", u, err)
	}
	return id
}

func (r *feeRig) fees(u string) map[string]any {
	r.t.Helper()
	st, b := r.as("bursar").Do("GET", "/v1/students/"+r.students[u].String()+"/fees", nil)
	if st != 200 {
		r.t.Fatalf("fees of %s: %d %v", u, st, b)
	}
	return b
}

func keys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func num(v any) int64 { f, _ := v.(float64); return int64(f) }

func summary(b map[string]any) map[string]any {
	return b["invoice"].(map[string]any)["summary"].(map[string]any)
}

// Enrolment issues the invoice once (redelivery does nothing), with the structure's snapshot and
// the student's credit applied; no structure: recorded, listed, and issued once one is published.
func TestInvoiceOnEnrolment(t *testing.T) {
	r := newFeeRig(t)
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into student_credits (id, tenant_id, student_id, amount, kind, source_ref, created_at)
			values ($1, $2, $3, 40000, 'overpayment', 'earlier', now())`, uuid.New(), tid, r.students["stu2"])
		return err
	})
	r.enrol("stu1", "regular")
	r.enrol("stu1", "regular") // redelivered
	issued := r.events("finance.InvoiceIssued.v1")
	if len(issued) != 1 {
		t.Fatalf("issued %d times", len(issued))
	}
	p := issued[0].Payload
	if !slices.Equal(keys(p), []string{"instalments", "invoiceId", "studentId", "total", "yearId"}) || num(p["total"]) != 350000 ||
		len(p["instalments"].([]any)) != 2 || num(p["instalments"].([]any)[0].(map[string]any)["amount"]) != 140000 {
		t.Fatalf("InvoiceIssued %v", p)
	}
	b := r.fees("stu1")
	inv := b["invoice"].(map[string]any)
	if inv["penalty"].(map[string]any)["amount"].(float64) != 10000 || inv["holds"].(map[string]any)["graceDays"].(float64) != 15 {
		t.Fatalf("snapshot %v", inv)
	}

	// Credit is used at once: an allocation from credit, the ledger, and the balance event.
	r.enrol("stu2", "regular")
	b = r.fees("stu2")
	if num(b["credit"]) != 0 || num(summary(b)["balance"]) != 310000 {
		t.Fatalf("credit used: %v %v", b["credit"], summary(b))
	}
	allocs := b["invoice"].(map[string]any)["allocations"].([]any)
	if len(allocs) != 1 || allocs[0].(map[string]any)["source"] != "credit" || num(allocs[0].(map[string]any)["amount"]) != 40000 {
		t.Fatalf("allocations %v", allocs)
	}
	bal := r.events("finance.InvoiceBalanceChanged.v1")
	if len(bal) != 1 {
		t.Fatalf("balance events %d", len(bal))
	}
	bp := bal[0].Payload
	if !slices.Equal(keys(bp), []string{"allocated", "balance", "invoiceId", "overdueBlocking", "studentId", "unallocated"}) ||
		num(bp["balance"]) != 310000 || fmt.Sprint(bp["overdueBlocking"]) != "[1]" {
		t.Fatalf("§10.3 balance changed (no paymentId): %v", bp)
	}

	// No structure for 'evening': no invoice, listed, issued once published.
	r.enrol("stu4", "evening")
	st, m := r.as("bursar").Do("GET", "/v1/invoices/missing", nil)
	if st != 200 || len(m["items"].([]any)) != 1 || m["items"].([]any)[0].(map[string]any)["structureReady"] != false {
		t.Fatalf("missing: %d %v", st, m)
	}
	if st, b := r.as("bursar").Do("POST", "/v1/students/"+r.students["stu4"].String()+"/invoice", map[string]any{}); st != 409 || b["code"] != "fee.no_structure" {
		t.Fatalf("issue without structure: %d %v", st, b)
	}
	if st, _ := r.as("cashier").Do("POST", "/v1/invoices/issue-missing", map[string]any{}); st != 403 {
		t.Fatalf("cashier issues: %d", st)
	}
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		ev := uuid.New()
		if _, err := tx.Exec(ctx, `insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at)
			values ($1, $2, $3, $4, 200, 'evening', 1, 'published', now())`, ev, tid, r.year, r.programme); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into fee_structure_items (tenant_id, structure_id, item_code, amount) values ($1, $2, 'tuition', 200000)`, tid, ev); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into fee_structure_instalments (tenant_id, structure_id, seq, percent, due_on, blocks_registration)
			values ($1, $2, 1, 100, now()::date + 30, true)`, tid, ev)
		return err
	})
	st, out := r.as("bursar").Do("POST", "/v1/invoices/issue-missing", map[string]any{})
	if st != 200 || len(out["issued"].([]any)) != 1 || len(out["still"].([]any)) != 0 {
		t.Fatalf("issue missing: %d %v", st, out)
	}
	if st, m := r.as("bursar").Do("GET", "/v1/invoices/missing", nil); st != 200 || len(m["items"].([]any)) != 0 {
		t.Fatalf("still missing: %v", m)
	}

	// The invoices list and its counts; a student can't read it.
	st, l := r.as("cashier").Do("GET", "/v1/invoices?hasCredit=false", nil)
	if st != 200 || num(l["total"]) != 3 || num(l["counts"].(map[string]any)["all"]) != 3 {
		t.Fatalf("list: %d %v", st, l)
	}
	if st, _ := r.as("stu1").Do("GET", "/v1/invoices", nil); st != 403 {
		t.Fatalf("student lists invoices: %d", st)
	}
}

// The daily job: a penalty once per instalment, InstalmentOverdue exactly once with the §10.3
// payload, and the new balance after the penalty. An overpayment goes to credit.
func TestOverdueJobPenaltiesAndCredit(t *testing.T) {
	r := newFeeRig(t)
	r.enrol("stu3", "regular")
	inv := r.invoiceOf("stu3")
	ctx := tenancy.With(context.Background(), r.tenant)
	for range 2 {
		r.a.Fees().RunDailyIn(ctx)
	}
	over := r.events("finance.InstalmentOverdue.v1")
	if len(over) != 1 {
		t.Fatalf("InstalmentOverdue %d times", len(over))
	}
	p := over[0].Payload
	if !slices.Equal(keys(p), []string{"blocks", "dueOn", "invoiceId", "liftRoles", "remaining", "seq", "studentId"}) ||
		p["invoiceId"] != inv.String() || p["studentId"] != r.students["stu3"].String() || num(p["seq"]) != 1 ||
		num(p["remaining"]) != 150000 || fmt.Sprint(p["blocks"]) != "[registration results]" ||
		fmt.Sprint(p["liftRoles"]) != "[bursar director_student_affairs]" || len(p["dueOn"].(string)) != 10 {
		t.Fatalf("§10.3 InstalmentOverdue: %v", p)
	}
	b := r.fees("stu3")
	if num(summary(b)["penalties"]) != 10000 || num(summary(b)["balance"]) != 360000 {
		t.Fatalf("penalty once: %v", summary(b))
	}
	bal := r.events("finance.InvoiceBalanceChanged.v1")
	if len(bal) != 1 || fmt.Sprint(bal[0].Payload["overdueBlocking"]) != "[1]" || bal[0].Payload["paymentId"] != nil {
		t.Fatalf("balance after the penalty: %v", bal)
	}

	// Pay everything and 20 000 more: the balance is 0 and the excess is credit.
	pid := r.pay(inv, 380000)
	bal = r.events("finance.InvoiceBalanceChanged.v1")
	last := bal[len(bal)-1].Payload
	if len(bal) != 2 || last["paymentId"] != pid.String() || num(last["balance"]) != 0 || num(last["unallocated"]) != 20000 ||
		len(last["overdueBlocking"].([]any)) != 0 {
		t.Fatalf("payment balance: %v", last)
	}
	b = r.fees("stu3")
	if num(b["credit"]) != 20000 || len(b["creditLedger"].([]any)) != 1 {
		t.Fatalf("credit %v %v", b["credit"], b["creditLedger"])
	}
	st, me := r.as("stu3").Do("GET", "/v1/me/fees", nil)
	if st != 200 || num(me["credit"]) != 20000 {
		t.Fatalf("my fees credit: %d %v", st, me["credit"])
	}
}

// Waivers: bursary staff request, the Bursar decides, never their own; never more than owed.
func TestWaivers(t *testing.T) {
	r := newFeeRig(t)
	r.enrol("stu1", "regular")
	inv := r.invoiceOf("stu1").String()
	cashier, bursar, bursar2 := r.as("cashier"), r.as("bursar"), r.as("bursar2")
	body := map[string]any{"lines": []string{"medical"}, "amount": 60000, "sponsor": "Diocese", "reason": "Hardship"}
	if st, b := cashier.Do("POST", "/v1/invoices/"+inv+"/waivers", body); st != 409 || b["code"] != "waiver.exceeds_balance" {
		t.Fatalf("more than the line: %d %v", st, b)
	}
	body["amount"] = 50000
	st, w := cashier.Do("POST", "/v1/invoices/"+inv+"/waivers", body)
	if st != 201 || w["status"] != "requested" {
		t.Fatalf("request: %d %v", st, w)
	}
	if st, _ := cashier.Do("POST", "/v1/waivers/"+w["id"].(string)+"/approve", map[string]any{"version": 1}); st != 403 {
		t.Fatalf("cashier approves: %d", st)
	}
	st, own := bursar.Do("POST", "/v1/invoices/"+inv+"/waivers", map[string]any{"lines": []string{"tuition"}, "percent": 10, "sponsor": "University", "reason": "Merit"})
	if st != 201 || num(own["amount"]) != 30000 {
		t.Fatalf("bursar requests 10 %%: %d %v", st, own)
	}
	if st, b := bursar.Do("POST", "/v1/waivers/"+own["id"].(string)+"/approve", map[string]any{"version": 1}); st != 409 || b["code"] != "waiver.same_user" {
		t.Fatalf("own waiver: %d %v", st, b)
	}
	st, pend := bursar.Do("GET", "/v1/waivers/pending", nil)
	if st != 200 || len(pend["items"].([]any)) != 1 {
		t.Fatalf("pending for the bursar (not their own): %v", pend)
	}
	if st, b := bursar.Do("POST", "/v1/waivers/"+w["id"].(string)+"/approve", map[string]any{"version": 1}); st != 200 || b["status"] != "approved" {
		t.Fatalf("approve: %d %v", st, b)
	}
	if st, b := bursar2.Do("POST", "/v1/waivers/"+own["id"].(string)+"/reject", map[string]any{"version": 1, "reason": "Not this year"}); st != 200 || b["status"] != "rejected" {
		t.Fatalf("reject: %d %v", st, b)
	}
	b := r.fees("stu1")
	if num(summary(b)["waived"]) != 50000 || num(summary(b)["balance"]) != 300000 || len(b["waivers"].([]any)) != 2 {
		t.Fatalf("after waiver: %v", summary(b))
	}
	if bal := r.events("finance.InvoiceBalanceChanged.v1"); len(bal) != 1 || num(bal[0].Payload["balance"]) != 300000 {
		t.Fatalf("balance after waiver: %v", bal)
	}
}

// Scholarships: the Bursar drafts, the VC approves; a Dean nominates (over budget flagged); the
// Bursar approves (discount line), the Dean asks to revoke, the Bursar revokes (reversal line).
func TestScholarships(t *testing.T) {
	r := newFeeRig(t)
	r.enrol("stu1", "regular")
	bursar, vc, dean := r.as("bursar"), r.as("vc"), r.as("dean")
	scheme := map[string]any{"code": "WIS", "name": "Women in STEM Bursary", "type": "fixed", "value": 75000, "items": []string{"tuition"},
		"eligibility": map[string]any{"minLevel": 200, "faculties": []string{r.faculty.String()}, "programmes": []string{}, "categories": []string{}, "sex": "female"},
		"budgetCap":   50000, "fundedBy": "MTN Foundation"}
	if st, _ := dean.Do("POST", "/v1/scholarship-schemes", scheme); st != 403 {
		t.Fatalf("dean drafts: %d", st)
	}
	st, s := bursar.Do("POST", "/v1/scholarship-schemes", scheme)
	if st != 201 || s["status"] != "draft" {
		t.Fatalf("create: %d %v", st, s)
	}
	id := s["id"].(string)
	if st, c := bursar.Do("POST", "/v1/scholarship-schemes/match-count", scheme["eligibility"]); st != 200 || num(c["count"]) != 1 {
		t.Fatalf("match count: %d %v", st, c)
	}
	if st, s = bursar.Do("POST", "/v1/scholarship-schemes/"+id+"/submit", map[string]any{"version": 1}); st != 200 || s["status"] != "pending" {
		t.Fatalf("submit: %d %v", st, s)
	}
	if st, _ := bursar.Do("POST", "/v1/scholarship-schemes/"+id+"/approve", map[string]any{"version": 2}); st != 403 {
		t.Fatalf("bursar approves: %d", st)
	}
	if st, s = vc.Do("POST", "/v1/scholarship-schemes/"+id+"/approve", map[string]any{"version": 2}); st != 200 || s["status"] != "active" {
		t.Fatalf("vc approves: %d %v", st, s)
	}

	if st, b := dean.Do("POST", "/v1/scholarship-schemes/"+id+"/nominations", map[string]any{"studentIds": []string{r.students["stu2"].String()}}); st != 409 || b["code"] != "scholarship.not_eligible" {
		t.Fatalf("not eligible (male): %d %v", st, b)
	}
	st, n := dean.Do("POST", "/v1/scholarship-schemes/"+id+"/nominations", map[string]any{"studentIds": []string{r.students["stu1"].String()}, "note": "Top of 200"})
	if st != 201 || n["overBudget"] != true {
		t.Fatalf("nominate (75 000 > cap 50 000: flagged): %d %v", st, n)
	}
	if st, b := dean.Do("POST", "/v1/scholarship-schemes/"+id+"/nominations", map[string]any{"studentIds": []string{r.students["stu1"].String()}}); st != 409 || b["code"] != "scholarship.already_nominated" {
		t.Fatalf("twice: %d %v", st, b)
	}
	st, q := bursar.Do("GET", "/v1/scholarship-nominations", nil)
	if st != 200 || len(q["items"].([]any)) != 1 || num(q["items"].([]any)[0].(map[string]any)["needed"]) != 75000 {
		t.Fatalf("queue: %d %v", st, q)
	}
	award := n["nomination"].(map[string]any)["awards"].([]any)[0].(map[string]any)["id"].(string)
	if st, d := dean.Do("POST", "/v1/scholarship-awards/approve", map[string]any{"awardIds": []string{award}}); st != 403 {
		t.Fatalf("dean approves: %d %v", st, d)
	}
	st, d := bursar.Do("POST", "/v1/scholarship-awards/approve", map[string]any{"awardIds": []string{award}})
	if st != 200 || d["items"].([]any)[0].(map[string]any)["error"] != nil {
		t.Fatalf("approve: %d %v", st, d)
	}
	b := r.fees("stu1")
	if num(summary(b)["discounts"]) != -75000 || num(summary(b)["balance"]) != 275000 || len(b["awards"].([]any)) != 1 {
		t.Fatalf("discount line: %v", summary(b))
	}
	if st, d := dean.Do("POST", "/v1/scholarship-awards/"+award+"/request-revoke", map[string]any{"version": 2, "reason": "Left the programme"}); st != 200 || d["revokeReason"] == "" {
		t.Fatalf("request revoke: %d %v", st, d)
	}
	if st, d := bursar.Do("POST", "/v1/scholarship-awards/"+award+"/revoke", map[string]any{"version": 3}); st != 200 || d["status"] != "revoked" {
		t.Fatalf("revoke: %d %v", st, d)
	}
	b = r.fees("stu1")
	if num(summary(b)["discounts"]) != 0 || num(summary(b)["balance"]) != 350000 {
		t.Fatalf("reversal line: %v", summary(b))
	}
	if bal := r.events("finance.InvoiceBalanceChanged.v1"); len(bal) != 2 || num(bal[1].Payload["balance"]) != 350000 {
		t.Fatalf("balance events after award and revocation: %v", bal)
	}
	if st, rec := bursar.Do("GET", "/v1/scholarship-schemes/"+id+"/recipients", nil); st != 200 || len(rec["items"].([]any)) != 1 {
		t.Fatalf("recipients: %d %v", st, rec)
	}
	if st, l := vc.Do("GET", "/v1/scholarship-schemes", nil); st != 200 || num(l["counts"].(map[string]any)["active"]) != 1 {
		t.Fatalf("schemes list: %d %v", st, l)
	}
}

// P2-09: penalty and hold settings on a draft structure, validated (in years only this test uses).
func TestStructureRules(t *testing.T) {
	a := integrationApp(t)
	tenant := tenantBySlug(t, a, "uba")
	yearA, _, _ := futureYears(t, tenant.ID)
	bursar := servertest.As(t, a, "uba", "bursar")
	st, v := bursar.Do("POST", "/v1/fee-structures", map[string]any{"academicYearId": yearA.String(),
		"programmeId": servertest.SeedID("uba", "programme:BSc-CSC").String(), "level": 300, "category": "regular",
		"penalty": map[string]any{"amount": 500, "type": "percent", "afterDays": 10, "mode": "once"}})
	if st != 201 || v["penalty"].(map[string]any)["type"] != "percent" || fmt.Sprint(v["holds"].(map[string]any)["blocks"]) != "[registration]" {
		t.Fatalf("create with a penalty: %d %v", st, v)
	}
	path := "/v1/fee-structures/" + v["id"].(string) + "/rules"
	holds := map[string]any{"graceDays": 15, "ignoreBelow": 5000, "blocks": []string{"results", "registration"},
		"liftRoles": []string{"janitor"}, "reasons": []string{"Payment promise signed"}}
	if st, b := bursar.Do("PUT", path, map[string]any{"version": 1, "holds": holds}); st != 422 {
		t.Fatalf("unknown role: %d %v", st, b)
	}
	holds["liftRoles"] = []string{"director_student_affairs"}
	st, v = bursar.Do("PUT", path, map[string]any{"version": 1, "holds": holds,
		"penalty": map[string]any{"amount": 10000, "type": "flat", "afterDays": 15, "mode": "per_instalment", "cap": 20000}})
	h := v["holds"].(map[string]any)
	if st != 200 || num(v["version"]) != 2 || fmt.Sprint(h["liftRoles"]) != "[bursar director_student_affairs]" ||
		fmt.Sprint(h["blocks"]) != "[registration results]" || num(v["penalty"].(map[string]any)["cap"]) != 20000 {
		t.Fatalf("rules: %d %v", st, v)
	}
	if st, _ := servertest.As(t, a, "uba", "cashier").Do("PUT", path, map[string]any{"version": 2, "holds": holds}); st != 403 {
		t.Fatalf("cashier sets rules: %d", st)
	}
}
