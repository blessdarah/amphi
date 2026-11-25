//go:build integration

package web

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/finance/payment"
	"unisys/internal/identity"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

const moneySecret = "web-test-callback-secret"

// moneyAggregator accepts every request to pay, except from a number ending in 1 (declined).
type moneyAggregator struct {
	mu       sync.Mutex
	collects int
}

func (f *moneyAggregator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNotFound)
		return
	}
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
}

// moneyStore is the object store: presigned PUTs land on a test server, which keeps their sizes.
type moneyStore struct {
	mu    sync.Mutex
	base  string
	sizes map[string]int64
}

func (s *moneyStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	if r.Method != http.MethodPut || r.Header.Get("Content-Type") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.sizes[strings.TrimPrefix(r.URL.Path, "/")] = int64(len(b))
	s.mu.Unlock()
}
func (s *moneyStore) PresignPut(key, _ string, _ time.Duration) (string, error) {
	return s.base + "/" + key, nil
}
func (s *moneyStore) PresignGet(key string, _ time.Duration) (string, error) {
	return s.base + "/" + key, nil
}
func (s *moneyStore) Size(_ context.Context, key string) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.sizes[key]
	return n, ok, nil
}

// S-06 to S-09 through the real router: the fees page with its hold, paying by MoMo (one payment
// for a double submit, the pending page and its polling fragment, the callback, the receipt and
// its PDF, the hold gone), a declined payment, then a bank slip sent, rejected and resubmitted.
func TestWebStudentMoney(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	addPeople(t, a, slug, map[string]string{"cashier": "cashier", "stu1": "student", "stu2": "student"})
	today := time.Now().UTC().Truncate(24 * time.Hour)
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(ctx, q, args...); return err }
		if err := exec(`update tenants set licensed_modules = '{M06,M17,M18}', enabled_modules = '{M06,M17,M18}' where id = $1`, tid); err != nil {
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
		for i, u := range []string{"stu1", "stu2"} {
			if err := exec(`update role_assignments set scope_type = 'self' where tenant_id = $1 and user_id = $2`, tid, seedID(slug, "user:"+u)); err != nil {
				return err
			}
			student, invoice := seedID(slug, "student:"+u), seedID(slug, "invoice:"+u)
			if err := exec(`insert into students (id, tenant_id, person_id, application_id, matricule, programme_id, curriculum_version_id,
				faculty_id, level, category, status) values ($1, $2, $3, $4, $5, $6, $7, $8, 200, 'regular', 'active')`,
				student, tid, seedID(slug, "person:"+u), uuid.New(), fmt.Sprintf("26SC%04d", i+1), uuid.New(), uuid.New(), uuid.New()); err != nil {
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
	agg := &moneyAggregator{}
	aggSrv := httptest.NewServer(agg)
	t.Cleanup(aggSrv.Close)
	store := &moneyStore{sizes: map[string]int64{}}
	storeSrv := httptest.NewServer(store)
	t.Cleanup(storeSrv.Close)
	store.base = storeSrv.URL
	a.UsePaymentFakes(payment.NewAggregator(payment.AggregatorConfig{BaseURL: aggSrv.URL, Secret: moneySecret}), store)
	tenant := tenantBySlug(t, a, slug)

	stu, other := webSession(t, a, slug, "stu1"), webSession(t, a, slug, "stu2")
	anon := browser{t: t, a: a, host: slug + ".localhost"}
	if st, _, to := anon.get("/fees"); st != 302 || to != "/auth/login?next=%2Ffees" {
		t.Fatalf("anonymous: %d %s", st, to)
	}

	// S-06: the hold first, with what lifts it, then what is due.
	st, body, _ := stu.get("/fees")
	if st != 200 || !strings.Contains(body, "Your registration is on hold") || !strings.Contains(body, `href="/fees/pay?seq=1"`) ||
		!strings.Contains(body, "Pay 150,000 XAF") || !strings.Contains(body, "Left to pay 350,000") || !strings.Contains(body, `href="/fees" aria-current="page"`) {
		t.Fatalf("fees: %d %s", st, body)
	}
	if st, body, _ := stu.get("/"); st != 200 || !strings.Contains(body, `href="/fees"`) {
		t.Fatalf("home links to fees: %d", st)
	}

	// S-07: the form carries one key per attempt; a double submit makes one payment.
	st, body, _ = stu.get("/fees/pay?seq=1")
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(body)
	if st != 200 || key == nil || !strings.Contains(body, `value="1" checked`) {
		t.Fatalf("pay form: %d %s", st, body)
	}
	if st, body, _ := stu.post("/fees/pay", url.Values{"seq": {"1"}, "payerMsisdn": {"12"}, "key": {key[1]}}); st != 422 ||
		!strings.Contains(body, "Enter a Cameroon mobile number") {
		t.Fatalf("bad number: %d %s", st, body)
	}
	form := url.Values{"seq": {"1"}, "payerMsisdn": {"670000000"}, "key": {key[1]}}
	st, _, to := stu.post("/fees/pay", form)
	if st != 303 || !strings.HasPrefix(to, "/fees/payments/") {
		t.Fatalf("pay: %d %s", st, to)
	}
	id := strings.TrimPrefix(to, "/fees/payments/")
	if st, _, again := stu.post("/fees/pay", form); st != 303 || again != to {
		t.Fatalf("double submit: %d %s", st, again)
	}
	if agg.collects != 1 {
		t.Fatalf("provider asked %d times", agg.collects)
	}
	st, body, _ = stu.get(to)
	if st != 200 || !strings.Contains(body, "Check your phone") || !strings.Contains(body, `hx-get="/fees/payments/`+id+`/status"`) {
		t.Fatalf("pending: %d %s", st, body)
	}
	if st, _, _ := other.get(to); st != 404 {
		t.Fatalf("another student's payment: %d", st)
	}
	poll := func() (int, string) {
		req := httptest.NewRequest("GET", to+"/status", nil)
		req.Host = stu.host
		req.Header.Set("Cookie", "session="+stu.cookie)
		req.Header.Set("HX-Request", "true")
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if st, frag := poll(); st != 200 || strings.Contains(frag, "<html") || !strings.Contains(frag, `id="pay-status"`) || !strings.Contains(frag, "every 3s") {
		t.Fatalf("poll: %d %s", st, frag)
	}

	// The provider confirms; the events run; the page shows the receipt and the hold is gone.
	var ref string
	ctx := tenancy.With(context.Background(), tenant)
	if err := a.DB().ReadTx(ctx, func(ctx context.Context) error {
		return servertest.QueryRow(ctx, `select provider_ref from payments where id = $1`, id).Scan(&ref)
	}); err != nil {
		t.Fatal(err)
	}
	cb, _ := json.Marshal(map[string]any{"merchantRef": id, "providerRef": ref, "state": "successful", "amount": 150000})
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req := httptest.NewRequest("POST", "/v1/payment-callbacks/aggregator", bytes.NewReader(cb))
	req.Host = "platform.example"
	req.Header.Set("X-Signature", hex.EncodeToString(payment.Sign(moneySecret, ts, cb)))
	req.Header.Set("X-Timestamp", ts)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("callback: %d", rec.Code)
	}
	deliverMoney(t, a, tenant)
	st, frag := poll()
	if st != 200 || !strings.Contains(frag, "150,000 XAF paid") || !strings.Contains(frag, "RCT-") || strings.Contains(frag, "every 3s") {
		t.Fatalf("paid: %d %s", st, frag)
	}
	rid := regexp.MustCompile(`/fees/receipts/([0-9a-f-]{36})/pdf`).FindStringSubmatch(frag)
	if rid == nil {
		t.Fatal("no receipt link")
	}
	if st, body, _ := stu.get("/fees"); st != 200 || strings.Contains(body, "Your registration is on hold") || !strings.Contains(body, "Left to pay 200,000") ||
		!strings.Contains(body, "RCT-") {
		t.Fatalf("fees after paying: %d %s", st, body)
	}

	// S-09: the history, the receipt and its PDF; not someone else's.
	if st, body, _ := stu.get("/fees/payments"); st != 200 || !strings.Contains(body, "/fees/receipts/"+rid[1]) || !strings.Contains(body, "Confirmed") {
		t.Fatalf("history: %d %s", st, body)
	}
	// the list's filter tabs and pager (Paper "09 Tables"): links in the query string
	if _, body, _ := stu.get("/fees/payments"); !strings.Contains(body, `href="/fees/payments?state=confirmed"`) ||
		!strings.Contains(body, `href="/fees/payments" aria-current="page"`) || !strings.Contains(body, `class="c-pager"`) {
		t.Fatalf("history list: %s", body)
	}
	if _, body, _ := stu.get("/fees/payments?state=failed&page=4"); strings.Contains(body, "/fees/receipts/"+rid[1]) ||
		!strings.Contains(body, `href="/fees/payments?state=failed" aria-current="page"`) {
		t.Fatalf("history filtered: %s", body)
	}
	if _, body, _ := stu.get("/fees/payments?state=confirmed&page=4"); !strings.Contains(body, "/fees/receipts/"+rid[1]) {
		t.Fatalf("a page past the end shows the last: %s", body)
	}
	if st, body, _ := stu.get("/fees/receipts/" + rid[1]); st != 200 || !strings.Contains(body, "Balance after") || !strings.Contains(body, "200,000 XAF") {
		t.Fatalf("receipt: %d %s", st, body)
	}
	if st, body, _ := stu.get("/fees/receipts/" + rid[1] + "/pdf"); st != 200 || !strings.HasPrefix(body, "%PDF") {
		t.Fatalf("pdf: %d", st)
	}
	if st, _, _ := other.get("/fees/receipts/" + rid[1]); st != 404 {
		t.Fatalf("another student's receipt: %d", st)
	}
	if st, _, _ := other.get("/fees/receipts/" + rid[1] + "/pdf"); st != 404 {
		t.Fatalf("another student's pdf: %d", st)
	}

	// A declined payment says so, and offers to try again.
	_, body, _ = other.get("/fees/pay")
	key = regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(body)
	st, _, to = other.post("/fees/pay", url.Values{"seq": {"1"}, "payerMsisdn": {"670000001"}, "key": {key[1]}})
	if st != 303 {
		t.Fatalf("declined pay: %d", st)
	}
	if st, body, _ := other.get(to); st != 200 || !strings.Contains(body, "didn’t go through") || !strings.Contains(body, `href="/fees/pay?seq=1"`) {
		t.Fatalf("declined: %d %s", st, body)
	}

	// S-08: a slip with its photo, pending; rejected by the cashier; fixed and sent again.
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	slip := func(path string, fields map[string]string, photo []byte) (int, string, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		_ = mw.WriteField(identity.CSRFField, stu.csrf)
		if photo != nil {
			fw, _ := mw.CreateFormFile("file", "slip.png")
			_, _ = fw.Write(photo)
		}
		_ = mw.Close()
		return stu.send("POST", path, &b, mw.FormDataContentType(), false)
	}
	fields := map[string]string{"bankCode": "afriland", "reference": "afb-0098", "amount": "200,000", "paidOn": today.Format(time.DateOnly)}
	if st, body, _ := slip("/fees/slips", fields, nil); st != 422 || !strings.Contains(body, "Upload a photo of the slip") {
		t.Fatalf("no photo: %d %s", st, body)
	}
	if st, _, to := slip("/fees/slips", fields, png); st != 303 || to != "/fees/slips?sent=1" {
		t.Fatalf("slip: %d %s", st, to)
	}
	if len(store.sizes) != 1 {
		t.Fatalf("photo not stored: %v", store.sizes)
	}
	st, body, _ = stu.get("/fees/slips?sent=1")
	if st != 200 || !strings.Contains(body, "Slip received") || !strings.Contains(body, "200,000 XAF · AFRILAND") || !strings.Contains(body, "Pending") {
		t.Fatalf("slips: %d %s", st, body)
	}
	cashier := servertest.As(t, a, slug, "cashier")
	_, queue := cashier.Do("GET", "/v1/bank-slips?status=pending", nil)
	items := queue["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("queue: %v", queue)
	}
	slipID := items[0].(map[string]any)["id"].(string)
	if st, b := cashier.Do("POST", "/v1/bank-slips/"+slipID+"/reject", map[string]any{"version": 1, "reason": "Unreadable photo"}); st != 200 {
		t.Fatalf("reject: %d %v", st, b)
	}
	if st, body, _ := stu.get("/fees/slips"); st != 200 || !strings.Contains(body, "Unreadable photo") || !strings.Contains(body, `href="/fees/slips/`+slipID+`"`) {
		t.Fatalf("rejected: %d %s", st, body)
	}
	if _, body, _ := stu.get("/fees/slips?state=rejected"); !strings.Contains(body, "Unreadable photo") ||
		!strings.Contains(body, `href="/fees/slips?state=rejected" aria-current="page"`) || !strings.Contains(body, "1–1 of 1") {
		t.Fatalf("rejected tab: %s", body)
	}
	if _, body, _ := stu.get("/fees/slips?state=confirmed"); strings.Contains(body, "Unreadable photo") || !strings.Contains(body, "Nothing here") {
		t.Fatalf("confirmed tab: %s", body)
	}
	st, body, _ = stu.get("/fees/slips/" + slipID)
	version := regexp.MustCompile(`name="version" value="(\d+)"`).FindStringSubmatch(body)
	if st != 200 || version == nil || !strings.Contains(body, "Why it was sent back") || !strings.Contains(body, "AFB-0098") {
		t.Fatalf("fix form: %d %s", st, body)
	}
	fields["version"], fields["reference"] = version[1], "AFB-0099"
	if st, _, to := slip("/fees/slips/"+slipID, fields, nil); st != 303 || to != "/fees/slips?sent=1" { // the earlier photo is kept
		t.Fatalf("resubmit: %d %s", st, to)
	}
	if st, body, _ := stu.get("/fees/slips"); st != 200 || !strings.Contains(body, "AFB-0099") || strings.Contains(body, "Unreadable photo") {
		t.Fatalf("resubmitted: %d %s", st, body)
	}
	if st, _, _ := other.get("/fees/slips/" + slipID); st != 404 {
		t.Fatalf("another student's slip: %d", st)
	}
	if st, body, _ := stu.get("/fees"); st != 200 || !strings.Contains(body, "1 waiting for confirmation") {
		t.Fatalf("fees with a slip: %d %s", st, body)
	}
}

// deliverMoney runs the money events so far through their subscribers, as the worker would.
func deliverMoney(t *testing.T, a *App, tenant tenancy.Tenant) {
	t.Helper()
	ctx := actor.With(tenancy.With(context.Background(), tenant), actor.System(actor.KindSystem))
	for _, typ := range []string{payment.EventConfirmed, "finance.InvoiceBalanceChanged.v1"} {
		var events []outbox.Envelope
		err := a.DB().ReadTx(ctx, func(ctx context.Context) error {
			rows, err := servertest.Query(ctx, `select id, tenant_id, type, aggregate_id, aggregate_seq, payload, occurred_at
				from outbox_events where tenant_id = $1 and type = $2 order by occurred_at, aggregate_seq`, tenant.ID, typ)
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
			t.Fatal(err)
		}
		for _, e := range events {
			if err := a.Deliver(ctx, e); err != nil {
				t.Fatalf("deliver %s: %v", e.Type, err)
			}
		}
	}
}
