//go:build integration

package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/finance/hold"
	"unisys/internal/gate"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// holdSchool is a throwaway school with M17 on, two active students with a tuition invoice each
// (instalment 1 overdue and blocking registration, instalment 2 due later), a cashier and a
// Director of Student Affairs besides the registrar and the bursar.
type holdSchool struct {
	t        *testing.T
	a        *App
	slug     string
	tenant   tenancy.Tenant
	students map[string]uuid.UUID
	invoices map[string]uuid.UUID
}

func newHoldSchool(t *testing.T) *holdSchool {
	t.Helper()
	a := integrationApp(t)
	slug := servertest.ThrowawaySchool(t)
	servertest.AddPeople(t, a, slug, map[string]string{"stu1": "student", "stu2": "student", "cashier": "cashier", "dsa": "director_student_affairs"})
	s := &holdSchool{t: t, a: a, slug: slug, students: map[string]uuid.UUID{}, invoices: map[string]uuid.UUID{}}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		if err := exec(`update tenants set licensed_modules = '{M06,M07,M17}', enabled_modules = '{M06,M07,M17}' where id = $1`, tid); err != nil {
			return err
		}
		year, structure := uuid.New(), uuid.New()
		start := today.AddDate(0, -2, 0)
		if err := exec(`insert into academic_years (id, tenant_id, code, starts_on, ends_on, status, published_at) values ($1, $2, $3, $4, $5, 'published', now())`,
			year, tid, fmt.Sprintf("%d/%02d", start.Year(), (start.Year()+1)%100), start, today.AddDate(0, 8, 0)); err != nil {
			return err
		}
		if err := exec(`insert into fee_structures (id, tenant_id, academic_year_id, programme_id, level, category, version, status, published_at)
			values ($1, $2, $3, $4, 200, 'regular', 1, 'published', now())`, structure, tid, year, uuid.New()); err != nil {
			return err
		}
		faculty, programme := uuid.New(), uuid.New()
		for i, u := range []string{"stu1", "stu2"} {
			if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, servertest.SeedID(slug, "user:"+u)); err != nil {
				return err
			}
			student, invoice := servertest.SeedID(slug, "student:"+u), servertest.SeedID(slug, "invoice:"+u)
			s.students[u], s.invoices[u] = student, invoice
			if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, 'regular', 'active')`,
				student, tid, servertest.SeedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26HO%04d", i+1), programme, uuid.New(), faculty); err != nil {
				return err
			}
			if err := exec(`insert into invoices (id, tenant_id, student_id, academic_year_id, structure_id, status, total, issued_at)
				values ($1, $2, $3, $4, $5, 'issued', 350000, now())`, invoice, tid, student, year, structure); err != nil {
				return err
			}
			if err := exec(`insert into invoice_lines (tenant_id, invoice_id, item_code, amount) values ($1, $2, 'tuition', 350000)`,
				tid, invoice); err != nil {
				return err
			}
			if err := exec(`insert into invoice_instalments (tenant_id, invoice_id, seq, amount, due_on, blocks_registration) values
				($1, $2, 1, 150000, $3, true), ($1, $2, 2, 200000, $4, false)`, tid, invoice, today.AddDate(0, 0, -5), today.AddDate(0, 2, 0)); err != nil {
				return err
			}
		}
		return nil
	})
	s.tenant = tenantBySlug(t, a, slug)
	return s
}

func (s *holdSchool) as(u string) servertest.Caller { return servertest.As(s.t, s.a, s.slug, u) }

func (s *holdSchool) job() context.Context {
	return actor.With(tenancy.With(context.Background(), s.tenant), actor.System(actor.KindJob))
}

// deliver hands an event to its subscribers twice, as a redelivery would: the second time must
// change nothing.
func (s *holdSchool) deliver(typ string, payload any) {
	s.t.Helper()
	b, _ := json.Marshal(payload)
	e := outbox.Envelope{ID: uuid.New(), TenantID: s.tenant.ID, Type: typ, AggregateID: uuid.New(), Seq: 1, Payload: b, OccurredAt: time.Now()}
	ctx := actor.With(tenancy.With(context.Background(), s.tenant), actor.System(actor.KindSystem))
	for range 2 {
		if err := s.a.Deliver(ctx, e); err != nil {
			s.t.Fatalf("%s: %v", typ, err)
		}
	}
}

// overdue is finance.InstalmentOverdue.v1 as LLD M17 § 10.3 has it (plus a field holds ignores).
func (s *holdSchool) overdue(u string, seq int, blocks, liftRoles []string) {
	s.deliver("finance.InstalmentOverdue.v1", map[string]any{"invoiceId": s.invoices[u], "studentId": s.students[u], "seq": seq,
		"dueOn": time.Now().AddDate(0, 0, -5).Format("2006-01-02"), "remaining": 150000, "blocks": blocks, "liftRoles": liftRoles,
		"penalty": 5000})
}

// count runs a count query in the school.
func (s *holdSchool) count(sql string, args ...any) int {
	s.t.Helper()
	var n int
	err := s.a.DB().ReadTx(tenancy.With(context.Background(), s.tenant), func(ctx context.Context) error {
		return connQueryRow(ctx, sql, args...).Scan(&n)
	})
	if err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// feeHold is the active system fee hold of a student's instalment.
func (s *holdSchool) feeHold(u string, seq int) (id uuid.UUID, version int) {
	s.t.Helper()
	err := s.a.DB().ReadTx(tenancy.With(context.Background(), s.tenant), func(ctx context.Context) error {
		return connQueryRow(ctx, `select id, version from holds where student_id = $1 and source_ref = $2 and status = 'active'`,
			s.students[u], fmt.Sprintf("%s:%d", s.invoices[u], seq)).Scan(&id, &version)
	})
	if err != nil {
		s.t.Fatalf("fee hold %s:%d: %v", u, seq, err)
	}
	return id, version
}

func (s *holdSchool) gates(u string) []string {
	s.t.Helper()
	var res gate.Result
	ctx := actor.With(tenancy.With(context.Background(), s.tenant), actor.System(actor.KindSystem))
	err := s.a.DB().ReadTx(ctx, func(ctx context.Context) error {
		var err error
		res, err = s.a.Services().Gates.Check(ctx, s.students[u], gate.RegistrationSubmit)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, g := range res.Blocked {
		out = append(out, g.Code)
	}
	return out
}

func hasCode(codes []string, c string) bool {
	for _, x := range codes {
		if x == c {
			return true
		}
	}
	return false
}

func want(t *testing.T, what string, wantCode, got int, body map[string]any) {
	t.Helper()
	if got != wantCode {
		t.Fatalf("%s: got %d, want %d: %v", what, got, wantCode, body)
	}
}

func TestHoldsFromFeeEvents(t *testing.T) {
	s := newHoldSchool(t)

	// An overdue instalment places one fee hold, even delivered twice; one HoldPlaced.
	s.overdue("stu1", 1, []string{"registration", "results"}, []string{"registrar"})
	if n := s.count(`select count(*) from holds where student_id = $1 and kind = 'fee' and status = 'active'`, s.students["stu1"]); n != 1 {
		t.Fatalf("fee holds after two deliveries: %d", n)
	}
	id, _ := s.feeHold("stu1", 1)
	if n := s.count(`select count(*) from outbox_events where aggregate_id = $1 and type = $2`, id, hold.EventPlaced); n != 1 {
		t.Errorf("HoldPlaced events: %d", n)
	}
	if n := s.count(`select count(*) from holds where id = $1 and placed_by is null and blocks = '{registration,results}' and lift_roles = '{registrar}'`, id); n != 1 {
		t.Error("blocks and lift roles from the event")
	}
	// registration is refused while it is active
	if g := s.gates("stu1"); !hasCode(g, string(gate.HoldRegistration)) {
		t.Errorf("gates %v", g)
	}

	// still overdue: the hold stays; paid (here without a payment id, as after a waiver): lifted by the system, once
	s.deliver("finance.InvoiceBalanceChanged.v1", map[string]any{"invoiceId": s.invoices["stu1"], "studentId": s.students["stu1"],
		"balance": 300000, "allocated": []any{}, "unallocated": 0, "overdueBlocking": []int{1}})
	if n := s.count(`select count(*) from holds where id = $1 and status = 'active'`, id); n != 1 {
		t.Fatal("lifted while still overdue")
	}
	s.deliver("finance.InvoiceBalanceChanged.v1", map[string]any{"invoiceId": s.invoices["stu1"], "studentId": s.students["stu1"],
		"balance": 200000, "allocated": []any{map[string]any{"seq": 1, "amount": 150000}}, "unallocated": 0, "overdueBlocking": []int{}})
	if n := s.count(`select count(*) from holds where id = $1 and status = 'lifted' and lifted_by is null and lift_reason = 'instalment_paid' and version = 2`, id); n != 1 {
		t.Fatal("not lifted by the payment")
	}
	if n := s.count(`select count(*) from outbox_events where aggregate_id = $1 and type = $2`, id, hold.EventLifted); n != 1 {
		t.Errorf("HoldLifted events: %d", n)
	}
	if g := s.gates("stu1"); hasCode(g, string(gate.HoldRegistration)) {
		t.Errorf("gates after payment %v", g)
	}
	// a new overdue event for the same instalment places a new hold (the last one is lifted)
	s.overdue("stu1", 1, nil, nil)
	if n := s.count(`select count(*) from holds where student_id = $1 and status = 'active'`, s.students["stu1"]); n != 1 {
		t.Errorf("re-placed: %d", n)
	}
}

func TestManualHoldsAndLiftRights(t *testing.T) {
	s := newHoldSchool(t)
	stu2 := s.students["stu2"].String()
	place := map[string]any{"studentId": stu2, "kind": "documents", "blocks": []string{"transcripts", "registration"},
		"reason": "missing_document", "note": "Reminder sent by SMS"}

	// who places what
	st, b := s.as("cashier").Do("POST", "/v1/holds", place)
	want(t, "cashier places", 403, st, b)
	st, b = s.as("bursar").Do("POST", "/v1/holds", place)
	want(t, "bursar places a documents hold", 403, st, b)
	if b["code"] != "hold.not_placer" {
		t.Errorf("code %v", b["code"])
	}
	st, b = s.as("registrar").Do("POST", "/v1/holds", map[string]any{"studentId": stu2, "kind": "documents", "blocks": []string{"transcripts"}, "reason": " "})
	want(t, "no reason", 422, st, b)
	st, docs := s.as("registrar").Do("POST", "/v1/holds", place)
	want(t, "registrar places", 201, st, docs)
	if docs["origin"] != "staff" || docs["reasonLabel"] != "Missing document" || docs["placedBy"] == nil ||
		len(docs["blocks"].([]any)) != 2 || docs["blocks"].([]any)[0].(map[string]any)["code"] != "registration" {
		t.Errorf("placed %v", docs)
	}
	docID := docs["id"].(string)
	st, disc := s.as("dsa").Do("POST", "/v1/holds", map[string]any{"studentId": stu2, "kind": "discipline", "blocks": []string{"exams"},
		"reason": "disciplinary_case", "until": time.Now().AddDate(0, 0, 30).Format("2006-01-02")})
	want(t, "dsa places discipline", 201, st, disc)

	// a registration-blocking documents hold closes registration too
	if g := s.gates("stu2"); !hasCode(g, string(gate.HoldRegistration)) {
		t.Errorf("gates %v", g)
	}

	// the student sees what each blocks and how to lift it, not the note
	st, mine := s.as("stu2").Do("GET", "/v1/me/holds", nil)
	want(t, "my holds", 200, st, mine)
	items := mine["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("my holds %v", mine)
	}
	for _, it := range items {
		h := it.(map[string]any)
		if h["note"] != nil || h["placedByName"] != nil || h["student"] != nil || h["howToLift"].(map[string]any)["text"] == "" {
			t.Errorf("student view %v", h)
		}
	}
	if st, b := s.as("stu2").Do("GET", "/v1/holds", nil); st != 403 {
		t.Errorf("student lists holds: %d %v", st, b)
	}

	// the staff list and its counts
	st, list := s.as("cashier").Do("GET", "/v1/holds?status=active&origin=staff", nil)
	want(t, "list", 200, st, list)
	if list["total"].(float64) != 2 || list["counts"].(map[string]any)["active"].(float64) != 2 ||
		list["counts"].(map[string]any)["kinds"].(map[string]any)["discipline"].(float64) != 1 {
		t.Errorf("list %v", list)
	}
	if st, l := s.as("bursar").Do("GET", "/v1/holds?q=26ho0002&kind=documents", nil); st != 200 || l["total"].(float64) != 1 {
		t.Errorf("search %d %v", st, l)
	}

	// who lifts a manual hold: whoever places its kind, with a reason
	lift := map[string]any{"version": 1, "reason": "resolved"}
	if st, b := s.as("cashier").Do("POST", "/v1/holds/"+docID+"/lift", lift); st != 403 {
		t.Errorf("cashier lifts: %d %v", st, b)
	}
	if st, b := s.as("bursar").Do("POST", "/v1/holds/"+docID+"/lift", lift); st != 403 || b["code"] != "hold.not_lifter" {
		t.Errorf("bursar lifts a documents hold: %d %v", st, b)
	}
	if st, b := s.as("registrar").Do("POST", "/v1/holds/"+docID+"/lift", map[string]any{"version": 1}); st != 422 {
		t.Errorf("lift without a reason: %d %v", st, b)
	}
	st, lifted := s.as("registrar").Do("POST", "/v1/holds/"+docID+"/lift", lift)
	want(t, "registrar lifts", 200, st, lifted)
	if lifted["status"] != "lifted" || lifted["liftReasonLabel"] != "Resolved" || lifted["liftedBy"] == nil {
		t.Errorf("lifted %v", lifted)
	}
	if st, _ := s.as("registrar").Do("POST", "/v1/holds/"+docID+"/lift", map[string]any{"version": 2, "reason": "resolved"}); st != 409 {
		t.Errorf("lifted twice: %d", st)
	}
	if n := s.count(`select count(*) from audit_log where entity_id = $1 and action = 'hold.lift' and reason = 'resolved' and actor_kind = 'user'`, uuid.MustParse(docID)); n != 1 {
		t.Errorf("lift audited: %d", n)
	}

	// a system fee hold: a role in its lift roles, the Bursar always, nobody else
	s.overdue("stu1", 1, []string{"registration"}, []string{"director_student_affairs"})
	sys1, v1 := s.feeHold("stu1", 1)
	st, opts := s.as("registrar").Do("GET", "/v1/holds/"+sys1.String()+"/lift-options", nil)
	want(t, "lift options", 200, st, opts)
	if opts["canLift"] != false || opts["why"] != "hold.not_lifter" || len(opts["reasons"].([]any)) != 4 {
		t.Errorf("registrar's lift options %v", opts)
	}
	if st, b := s.as("registrar").Do("POST", "/v1/holds/"+sys1.String()+"/lift", map[string]any{"version": v1, "reason": "payment_promise"}); st != 403 {
		t.Errorf("registrar lifts a system hold: %d %v", st, b)
	}
	if st, b := s.as("dsa").Do("POST", "/v1/holds/"+sys1.String()+"/lift", map[string]any{"version": v1, "reason": "scholarship_pending"}); st != 200 {
		t.Errorf("a role in lift_roles lifts: %d %v", st, b)
	}
	s.overdue("stu2", 1, nil, nil)
	sys2, v2 := s.feeHold("stu2", 1)
	if st, b := s.as("dsa").Do("POST", "/v1/holds/"+sys2.String()+"/lift", map[string]any{"version": v2, "reason": "other"}); st != 403 {
		t.Errorf("dsa lifts a Bursar-only hold: %d %v", st, b)
	}
	if st, b := s.as("bursar").Do("POST", "/v1/holds/"+sys2.String()+"/lift", map[string]any{"version": v2, "reason": "Payment promise signed on 3 Dec"}); st != 200 ||
		b["liftReasonLabel"] != "Payment promise signed on 3 Dec" {
		t.Errorf("bursar lifts a system hold: %d %v", st, b)
	}

	// bulk: place on both, lift both
	st, many := s.as("registrar").Do("POST", "/v1/holds/bulk-place", map[string]any{"studentIds": []string{s.students["stu1"].String(), stu2},
		"kind": "library", "blocks": []string{"transcripts"}, "reason": "unreturned_books"})
	want(t, "bulk place", 201, st, many)
	var ids []string
	for _, it := range many["items"].([]any) {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	ids = append(ids, disc["id"].(string)) // the registrar doesn't place discipline holds
	st, bl := s.as("registrar").Do("POST", "/v1/holds/bulk-lift", map[string]any{"holdIds": ids, "reason": "resolved"})
	want(t, "bulk lift", 200, st, bl)
	if len(bl["lifted"].([]any)) != 2 || len(bl["refused"].([]any)) != 1 || bl["refused"].([]any)[0].(map[string]any)["code"] != "hold.not_lifter" {
		t.Errorf("bulk lift %v", bl)
	}

	// until: a hold whose end date passed is lifted by the job
	expired := uuid.New()
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into holds (id, tenant_id, student_id, kind, blocks, source_type, source_ref, reason, placed_by,
			lift_roles, status, placed_at, until) values ($1, $2, $3, 'other', '{hall}', 'manual', $1::uuid::text, 'other', $4, '{registrar}', 'active', now(), $5)`,
			expired, tid, s.students["stu2"], servertest.SeedID(s.slug, "user:registrar"), time.Now().AddDate(0, 0, -2))
		return err
	})
	if n := s.a.Holds().LiftExpired(s.job()); n != 1 {
		t.Errorf("until job lifted %d", n)
	}
	if n := s.count(`select count(*) from holds where id = $1 and status = 'lifted' and lift_reason = 'until_passed'`, expired); n != 1 {
		t.Error("expired hold not lifted")
	}
	if n := s.a.Holds().LiftExpired(s.job()); n != 0 {
		t.Errorf("until job again lifted %d", n)
	}
}

func TestHoldReconcile(t *testing.T) {
	s := newHoldSchool(t)
	ctx := s.job()

	// Both students' instalment 1 is overdue and nothing placed their holds: reconcile does.
	r, err := s.a.Holds().Reconcile(ctx)
	if err != nil || r.Restored != 2 || r.Cleared != 0 {
		t.Fatalf("first reconcile %+v %v", r, err)
	}
	id, _ := s.feeHold("stu1", 1)
	if n := s.count(`select count(*) from audit_log where entity_id = $1 and action = 'hold.reconcile' and actor_kind = 'job'`, id); n != 1 {
		t.Errorf("restore audited: %d", n)
	}

	// Someone deletes a hold row: the next reconcile restores it and logs the fix.
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `delete from holds where id = $1`, id)
		return err
	})
	// and a fee hold nothing overdue backs (instalment 2 isn't due) is lifted
	stray := uuid.New()
	servertest.Owner(t, s.a, s.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into holds (id, tenant_id, student_id, kind, blocks, lift_roles, reason, source_type, source_ref, status, placed_at)
			values ($1, $2, $3, 'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment', $4, 'active', now())`,
			stray, tid, s.students["stu2"], s.invoices["stu2"].String()+":2")
		return err
	})
	r, err = s.a.Holds().Reconcile(ctx)
	if err != nil || r.Restored != 1 || r.Cleared != 1 {
		t.Fatalf("second reconcile %+v %v", r, err)
	}
	restored, _ := s.feeHold("stu1", 1)
	if n := s.count(`select count(*) from audit_log where entity_id = $1 and action = 'hold.reconcile'`, restored); n != 1 {
		t.Errorf("restore audited: %d", n)
	}
	if n := s.count(`select count(*) from holds where id = $1 and status = 'lifted' and lift_reason = 'reconcile'`, stray); n != 1 {
		t.Error("stray hold not lifted")
	}
	if n := s.count(`select count(*) from audit_log where entity_id = $1 and action = 'hold.reconcile'`, stray); n != 1 {
		t.Error("clearing not audited")
	}
	// nothing left to fix
	if r, err = s.a.Holds().Reconcile(ctx); err != nil || r.Restored != 0 || r.Cleared != 0 {
		t.Errorf("third reconcile %+v %v", r, err)
	}
	// one active fee hold per overdue instalment
	if n := s.count(`select count(*) from holds where kind = 'fee' and status = 'active'`); n != 2 {
		t.Errorf("active fee holds %d", n)
	}
}

// RLS: one school's holds are invisible from another, through the API and in the database.
func TestHoldsTenantIsolation(t *testing.T) {
	s := newHoldSchool(t)
	st, h := s.as("registrar").Do("POST", "/v1/holds", map[string]any{"studentId": s.students["stu1"].String(), "kind": "documents",
		"blocks": []string{"transcripts"}, "reason": "missing_document"})
	want(t, "place", 201, st, h)
	id := h["id"].(string)

	uba := servertest.As(t, s.a, "uba", "bursar")
	if st, b := uba.Do("GET", "/v1/holds/"+id, nil); st != 404 {
		t.Errorf("uba reads the other school's hold: %d %v", st, b)
	}
	if st, b := uba.Do("POST", "/v1/holds/"+id+"/lift", map[string]any{"version": 1, "reason": "resolved"}); st != 404 {
		t.Errorf("uba lifts the other school's hold: %d %v", st, b)
	}
	st, list := uba.Do("GET", "/v1/holds?limit=200", nil)
	want(t, "uba list", 200, st, list)
	for _, it := range list["items"].([]any) {
		if it.(map[string]any)["id"] == id {
			t.Error("uba lists the other school's hold")
		}
	}
	ubaCtx := tenancy.With(context.Background(), tenantBySlug(t, s.a, "uba"))
	var n int
	if err := s.a.DB().ReadTx(ubaCtx, func(ctx context.Context) error {
		return connQueryRow(ctx, `select count(*) from holds where id = $1`, uuid.MustParse(id)).Scan(&n)
	}); err != nil || n != 0 {
		t.Errorf("RLS: %d %v", n, err)
	}
	// the throwaway school sees only its own
	st, own := s.as("bursar").Do("GET", "/v1/holds", nil)
	want(t, "own list", 200, st, own)
	if own["total"].(float64) != 1 {
		t.Errorf("own list %v", own)
	}
}
