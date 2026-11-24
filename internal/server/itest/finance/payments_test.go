//go:build integration

package finance

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/finance/payment"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

const callbackSecret = "test-callback-secret"

// fakeProvider is the aggregator's side of the contract.
type fakeProvider struct {
	mu       sync.Mutex
	collects int
	status   map[string]map[string]any
}

func (f *fakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPost {
		var in struct {
			MSISDN string `json:"msisdn"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.collects++
		if strings.HasSuffix(in.MSISDN, "1") {
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "declined"})
			return
		}
		w.WriteHeader(202)
		_ = json.NewEncoder(w).Encode(map[string]string{"providerRef": "PR-" + uuid.NewString()})
		return
	}
	s, ok := f.status[r.URL.Path[len("/status/"):]]
	if !ok {
		w.WriteHeader(404)
		return
	}
	_ = json.NewEncoder(w).Encode(s)
}

type fakeFiles struct{ sizes map[string]int64 }

func (f fakeFiles) PresignPut(key, _ string, _ time.Duration) (string, error) {
	f.sizes[key] = 1000 // as if the client uploaded it
	return "http://store/" + key, nil
}
func (fakeFiles) PresignGet(key string, _ time.Duration) (string, error) {
	return "http://store/" + key, nil
}
func (f fakeFiles) Size(_ context.Context, key string) (int64, bool, error) {
	s, ok := f.sizes[key]
	return s, ok, nil
}

type payRig struct {
	t        *testing.T
	a        *server.App
	slug     string
	tenant   tenancy.Tenant
	provider *fakeProvider
}

// newPayRig is a throwaway school with a current year and two students, each owing 150 000
// (overdue, with a hold) and 200 000 (due later).
func newPayRig(t *testing.T) *payRig {
	a := integrationApp(t)
	slug := servertest.ThrowawaySchool(t)
	servertest.AddPeople(t, a, slug, map[string]string{"cashier": "cashier", "stu1": "student", "stu2": "student"})
	today := time.Now().UTC().Truncate(24 * time.Hour)
	servertest.Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		if err := exec(`update tenants set licensed_modules = '{M06,M17,M18}', enabled_modules = '{M06,M17,M18}' where id = $1`, tid); err != nil {
			return err
		}
		for _, u := range []string{"stu1", "stu2"} {
			if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, servertest.SeedID(slug, "user:"+u)); err != nil {
				return err
			}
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
		for i, u := range []string{"stu1", "stu2"} {
			student, invoice := servertest.SeedID(slug, "student:"+u), servertest.SeedID(slug, "invoice:"+u)
			if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, 'regular', 'active')`,
				student, tid, servertest.SeedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26SC%04d", i+1), uuid.New(), uuid.New(), uuid.New()); err != nil {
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
				($1, $2, 1, 150000, $3, true), ($1, $2, 2, 200000, $4, false)`, tid, invoice, today.AddDate(0, 0, -5), today.AddDate(0, 2, 0)); err != nil {
				return err
			}
			if err := exec(`insert into holds (id, tenant_id, student_id, kind, blocks, lift_roles, reason, source_type, source_ref, status, placed_at)
				values ($1, $2, $3, 'fee', '{registration}', '{bursar}', 'unpaid_instalment', 'invoice_instalment', $4, 'active', now())`, uuid.New(), tid, student, invoice.String()+":1"); err != nil {
				return err
			}
		}
		return nil
	})
	provider := &fakeProvider{status: map[string]map[string]any{}}
	srv := httptest.NewServer(provider)
	t.Cleanup(srv.Close)
	a.UsePaymentFakes(payment.NewAggregator(payment.AggregatorConfig{BaseURL: srv.URL, Secret: callbackSecret}), fakeFiles{sizes: map[string]int64{}})
	return &payRig{t: t, a: a, slug: slug, tenant: tenantBySlug(t, a, slug), provider: provider}
}

func (r *payRig) as(u string) servertest.Caller { return servertest.As(r.t, r.a, r.slug, u) }

func (r *payRig) pay(c servertest.Caller, key string, body map[string]any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/v1/me/payments", bytes.NewReader(b))
	req.Host = c.Host
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	r.a.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (r *payRig) callback(sig string, body map[string]any) int {
	r.t.Helper()
	b, _ := json.Marshal(body)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	if sig == "" {
		sig = hex.EncodeToString(payment.Sign(callbackSecret, ts, b))
	}
	req := httptest.NewRequest("POST", "/v1/payment-callbacks/aggregator", bytes.NewReader(b))
	req.Host = "platform.example" // callbacks don't come in on a school's host
	req.Header.Set("X-Signature", sig)
	req.Header.Set("X-Timestamp", ts)
	rec := httptest.NewRecorder()
	r.a.Handler().ServeHTTP(rec, req)
	return rec.Code
}

// deliver runs every money event so far through its subscribers, twice over: the second pass
// proves redelivery changes nothing.
func (r *payRig) deliver() {
	r.t.Helper()
	ctx := actor.With(tenancy.With(context.Background(), r.tenant), actor.System(actor.KindSystem))
	for range 2 {
		for _, typ := range []string{payment.EventConfirmed, "finance.InvoiceBalanceChanged.v1"} {
			var events []outbox.Envelope
			err := r.a.DB().ReadTx(ctx, func(ctx context.Context) error {
				rows, err := servertest.Query(ctx, `select id, tenant_id, type, aggregate_id, aggregate_seq, payload, occurred_at
					from outbox_events where tenant_id = $1 and type = $2 order by occurred_at, aggregate_seq`, r.tenant.ID, typ)
				if err != nil {
					return err
				}
				events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (outbox.Envelope, error) {
					var e outbox.Envelope
					return e, row.Scan(&e.ID, &e.TenantID, &e.Type, &e.AggregateID, &e.Seq, &e.Payload, &e.OccurredAt)
				})
				return err
			})
			if err != nil {
				r.t.Fatal(err)
			}
			for _, e := range events {
				if err := r.a.Deliver(ctx, e); err != nil {
					r.t.Fatalf("deliver %s: %v", e.Type, err)
				}
			}
		}
	}
}

func (r *payRig) fees(c servertest.Caller) (balance float64, holds int) {
	r.t.Helper()
	st, b := c.Do("GET", "/v1/me/fees", nil)
	if st != 200 {
		r.t.Fatalf("fees: %d %v", st, b)
	}
	return b["summary"].(map[string]any)["balance"].(float64), len(b["holds"].([]any))
}

// S-07 and S-09: pay, a duplicate callback, the balance, the hold, the receipt and its check.
func TestMobileMoneyPayment(t *testing.T) {
	r := newPayRig(t)
	stu, other := r.as("stu1"), r.as("stu2")
	body := map[string]any{"payerMsisdn": "670000000"}
	key := "key-" + uuid.NewString()

	st, p := r.pay(stu, key, body)
	if st != 202 || p["status"] != "pending" || p["amount"] != 150000.0 || p["channel"] != "mtn_momo" {
		t.Fatalf("pay: %d %v", st, p)
	}
	id := p["id"].(string)
	if st, again := r.pay(stu, key, body); st != 200 || again["id"] != id {
		t.Fatalf("same key: %d %v", st, again)
	}
	if st, again := r.pay(stu, "key-"+uuid.NewString(), body); st != 200 || again["id"] != id {
		t.Fatalf("second tap: %d %v", st, again)
	}
	if st, b := r.pay(stu, key, map[string]any{"payerMsisdn": "690000000"}); st != 422 || b["code"] != "idempotency.key_reused" {
		t.Fatalf("key reused: %d %v", st, b)
	}
	if r.provider.collects != 1 {
		t.Fatalf("provider charged %d times", r.provider.collects)
	}
	if st, _ := other.Do("GET", "/v1/me/payments/"+id, nil); st != 404 {
		t.Fatalf("another student's payment: %d", st)
	}

	var ref string
	ctx := tenancy.With(context.Background(), r.tenant)
	if err := r.a.DB().ReadTx(ctx, func(ctx context.Context) error {
		return connQueryRow(ctx, `select provider_ref from payments where id = $1`, id).Scan(&ref)
	}); err != nil {
		t.Fatal(err)
	}
	cb := map[string]any{"merchantRef": id, "providerRef": ref, "state": "successful", "amount": 150000}
	if st := r.callback("00ff", cb); st != 401 {
		t.Fatalf("bad signature: %d", st)
	}
	if st, b := stu.Do("GET", "/v1/me/payments/"+id, nil); st != 200 || b["status"] != "pending" {
		t.Fatalf("after a forged callback: %d %v", st, b)
	}
	if st := r.callback("", map[string]any{"merchantRef": id, "providerRef": ref, "state": "successful", "amount": 1}); st != 200 {
		t.Fatalf("wrong amount: %d", st)
	}
	if _, b := stu.Do("GET", "/v1/me/payments/"+id, nil); b["status"] != "pending" {
		t.Fatalf("confirmed for the wrong amount: %v", b)
	}
	for range 2 {
		if st := r.callback("", cb); st != 200 {
			t.Fatalf("callback: %d", st)
		}
	}
	if bal, holds := r.fees(stu); bal != 350000 || holds != 1 {
		t.Fatalf("before delivery: %v %d", bal, holds)
	}
	r.deliver()
	if bal, holds := r.fees(stu); bal != 200000 || holds != 0 {
		t.Fatalf("after: balance %v holds %d", bal, holds)
	}
	if bal, holds := r.fees(other); bal != 350000 || holds != 1 {
		t.Fatalf("the other student changed: %v %d", bal, holds)
	}

	st, v := stu.Do("GET", "/v1/me/payments/"+id, nil)
	if st != 200 || v["status"] != "confirmed" || v["receipt"] == nil {
		t.Fatalf("confirmed: %d %v", st, v)
	}
	rc := v["receipt"].(map[string]any)
	if rc["balanceAfter"] != 200000.0 || !strings.HasPrefix(rc["number"].(string), "RCT-") {
		t.Fatalf("receipt: %v", rc)
	}
	if _, list := stu.Do("GET", "/v1/me/payments", nil); len(list["items"].([]any)) != 1 {
		t.Fatalf("history: %v", list)
	}

	get := func(path string, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = r.slug + ".localhost"
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.a.Handler().ServeHTTP(rec, req)
		return rec
	}
	pdf := get("/v1/me/receipts/"+rc["id"].(string)+"/pdf", stu.Token)
	if pdf.Code != 200 || pdf.Header().Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(pdf.Body.Bytes(), []byte("%PDF")) {
		t.Fatalf("pdf: %d %s", pdf.Code, pdf.Header().Get("Content-Type"))
	}
	if rec := get("/v1/me/receipts/"+rc["id"].(string)+"/pdf", other.Token); rec.Code != 404 {
		t.Fatalf("another student's pdf: %d", rec.Code)
	}
	verify := get("/v1/verify/receipts/"+rc["verificationCode"].(string), "")
	if verify.Code != 200 || !strings.Contains(verify.Body.String(), `"result":"valid"`) || strings.Contains(verify.Body.String(), "balance") {
		t.Fatalf("verify: %d %s", verify.Code, verify.Body.String())
	}
	if rec := get("/v1/verify/receipts/nope", ""); rec.Code != 404 {
		t.Fatalf("verify unknown: %d", rec.Code)
	}
}

// Double taps racing: one key, or several keys for one instalment, make one payment and one charge.
func TestConcurrentPayTaps(t *testing.T) {
	r := newPayRig(t)
	stu := r.as("stu1")
	shared := "key-" + uuid.NewString()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := map[string]bool{}
	for i := range 12 {
		key := shared
		if i%2 == 1 {
			key = "key-" + uuid.NewString()
		}
		wg.Go(func() {
			st, p := r.pay(stu, key, map[string]any{"payerMsisdn": "670000000"})
			mu.Lock()
			defer mu.Unlock()
			if st != 200 && st != 202 {
				t.Errorf("tap: %d %v", st, p)
				return
			}
			ids[p["id"].(string)] = true
		})
	}
	wg.Wait()
	if len(ids) != 1 || r.provider.collects != 1 {
		t.Fatalf("%d payments, %d charges", len(ids), r.provider.collects)
	}
}

// A refused request ends the payment; a missing callback is settled by the status job.
func TestPaymentRefusedAndStatusCheck(t *testing.T) {
	r := newPayRig(t)
	stu := r.as("stu1")
	st, p := r.pay(stu, "key-"+uuid.NewString(), map[string]any{"payerMsisdn": "670000001"})
	if st != 202 || p["status"] != "failed" || p["failureCode"] != "declined" {
		t.Fatalf("declined: %d %v", st, p)
	}
	st, p = r.pay(stu, "key-"+uuid.NewString(), map[string]any{"payerMsisdn": "670000000"})
	if st != 202 || p["status"] != "pending" {
		t.Fatalf("retry after failure: %d %v", st, p)
	}
	id := p["id"].(string)
	r.provider.mu.Lock()
	r.provider.status[id] = map[string]any{"state": "successful", "amount": 150000}
	r.provider.mu.Unlock()
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `update payments set next_check_at = now() - interval '1 minute' where tenant_id = $1 and id = $2`, tid, id)
		return err
	})
	if _, err := r.a.Payments().CheckDue(context.Background(), 100); err != nil {
		t.Fatal(err)
	}
	if st, b := stu.Do("GET", "/v1/me/payments/"+id, nil); st != 200 || b["status"] != "confirmed" {
		t.Fatalf("after the check: %d %v", st, b)
	}
	if r.provider.collects != 2 {
		t.Fatalf("collects: %d", r.provider.collects)
	}
}

// S-08 and A-10: a slip through the statement to the Bursar, and the unmatched queue.
func TestBankSlipsAndReconciliation(t *testing.T) {
	r := newPayRig(t)
	stu, cashier, bursar := r.as("stu1"), r.as("cashier"), r.as("bursar")
	today := time.Now().UTC().Format(time.DateOnly)

	st, up := stu.Do("POST", "/v1/me/bank-slips/upload-url", map[string]any{"contentType": "image/jpeg"})
	if st != 200 {
		t.Fatalf("upload url: %d %v", st, up)
	}
	slipBody := map[string]any{"bankCode": "afriland", "reference": "ref-1001", "amount": 150000, "paidOn": today, "fileKey": up["fileKey"]}
	bad := map[string]any{"bankCode": "AFRILAND", "reference": "REF-9", "amount": 1, "paidOn": today, "fileKey": "someone/else.jpg"}
	if st, b := stu.Do("POST", "/v1/me/bank-slips", bad); st != 422 || b["code"] != "bankslip.file_missing" {
		t.Fatalf("someone else's file: %d %v", st, b)
	}
	st, s := stu.Do("POST", "/v1/me/bank-slips", slipBody)
	if st != 201 || s["status"] != "pending" || s["studentState"] != "pending" {
		t.Fatalf("submit: %d %v", st, s)
	}
	sid := s["id"].(string)
	if st, b := stu.Do("POST", "/v1/me/bank-slips", slipBody); st != 409 || b["code"] != "bankslip.duplicate_reference" {
		t.Fatalf("duplicate: %d %v", st, b)
	}
	if _, holds := r.fees(stu); holds != 1 {
		t.Fatalf("a pending slip lifted the hold")
	}

	lines := map[string]any{"bankCode": "AFRILAND", "lines": []map[string]any{
		{"reference": "REF-1001", "amount": 150000, "paidOn": today},
		{"reference": "REF-2002", "amount": 5000, "paidOn": today},
		{"reference": "REF-3003", "amount": 7000, "paidOn": today},
	}}
	for name, c := range map[string]servertest.Caller{"student": stu, "bursar": bursar} {
		if st, b := c.Do("POST", "/v1/bank-statements", lines); st != 403 {
			t.Fatalf("%s import: %d %v", name, st, b)
		}
	}
	st, imp := cashier.Do("POST", "/v1/bank-statements", lines)
	if st != 200 || imp["imported"] != 3.0 || imp["matched"] != 1.0 || imp["unmatched"] != 2.0 {
		t.Fatalf("import: %d %v", st, imp)
	}
	if st, again := cashier.Do("POST", "/v1/bank-statements", lines); st != 200 || again["duplicates"] != 3.0 || again["imported"] != 0.0 {
		t.Fatalf("import twice: %d %v", st, again)
	}
	if st, b := cashier.Do("POST", "/v1/bank-slips/"+sid+"/approve", map[string]any{"version": 2}); st != 403 {
		t.Fatalf("cashier approves: %d %v", st, b)
	}
	if st, rec := bursar.Do("GET", "/v1/reconciliation", nil); st != 200 || rec["slipsToApprove"] != 1.0 || rec["unmatchedLines"] != 2.0 {
		t.Fatalf("reconciliation: %d %v", st, rec)
	}
	st, batch := bursar.Do("POST", "/v1/bank-slips/approve-batch", map[string]any{"slipIds": []string{sid, uuid.NewString()}})
	items, _ := batch["items"].([]any)
	if st != 200 || len(items) != 2 || items[0].(map[string]any)["code"] != nil || items[1].(map[string]any)["code"] != "bankslip.not_found" {
		t.Fatalf("batch: %d %v", st, batch)
	}
	r.deliver()
	if bal, holds := r.fees(stu); bal != 200000 || holds != 0 {
		t.Fatalf("after approval: %v %d", bal, holds)
	}
	_, list := stu.Do("GET", "/v1/me/payments", nil)
	got := list["items"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["channel"] != "bank_slip" || got[0].(map[string]any)["receipt"] == nil {
		t.Fatalf("slip payment: %v", list)
	}

	_, open := cashier.Do("GET", "/v1/bank-statement-lines?status=unmatched", nil)
	rows := open["items"].([]any)
	if len(rows) != 2 {
		t.Fatalf("unmatched: %v", open)
	}
	first, second := rows[0].(map[string]any), rows[1].(map[string]any)
	student2 := servertest.SeedID(r.slug, "student:stu2").String()
	st, assigned := cashier.Do("POST", "/v1/bank-statement-lines/"+first["id"].(string)+"/assign",
		map[string]any{"version": first["version"], "studentId": student2, "reason": "Name on the statement"})
	if st != 200 || assigned["status"] != "confirmed_by_cashier" {
		t.Fatalf("assign: %d %v", st, assigned)
	}
	if st, b := bursar.Do("POST", "/v1/bank-slips/"+assigned["id"].(string)+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve assigned: %d %v", st, b)
	}
	st, closed := cashier.Do("POST", "/v1/bank-statement-lines/"+second["id"].(string)+"/close",
		map[string]any{"version": second["version"], "outcome": "external", "reason": "Not ours"})
	if st != 200 || closed["status"] != "external" {
		t.Fatalf("close: %d %v", st, closed)
	}
	if st, b := cashier.Do("POST", "/v1/bank-statement-lines/"+second["id"].(string)+"/close",
		map[string]any{"version": closed["version"], "outcome": "refund_requested", "reason": "Again"}); st != 409 || b["code"] != "statement.line_resolved" {
		t.Fatalf("close twice: %d %v", st, b)
	}

	// A rejected slip goes back with a reason and can be corrected.
	body := map[string]any{"bankCode": "UBA", "reference": "R-500", "amount": 1000, "paidOn": today, "fileKey": up["fileKey"]}
	st, s2 := stu.Do("POST", "/v1/me/bank-slips", body)
	if st != 201 {
		t.Fatalf("second slip: %d %v", st, s2)
	}
	st, rej := cashier.Do("POST", "/v1/bank-slips/"+s2["id"].(string)+"/reject", map[string]any{"version": 1, "reason": "Unreadable"})
	if st != 200 || rej["studentState"] != "rejected" {
		t.Fatalf("reject: %d %v", st, rej)
	}
	body["version"] = rej["version"]
	if st, b := stu.Do("PUT", "/v1/me/bank-slips/"+s2["id"].(string), body); st != 200 || b["status"] != "pending" {
		t.Fatalf("resubmit: %d %v", st, b)
	}
}
