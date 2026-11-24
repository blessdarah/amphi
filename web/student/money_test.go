package student

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

func html(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func contains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q", w)
		}
	}
}

// The S-06 read model of a student with instalment 1 overdue (a hold) and a bursary.
func overdueFees() fee.FeesView {
	return fee.FeesView{AcademicYear: "2026/27",
		Summary:        fee.Summary{Total: 175000, Paid: 25000, Waived: 20000, Balance: 130000},
		NextInstalment: &fee.NextInstalment{Seq: 1, Amount: 60000, DueOn: d(2026, 9, 30), Overdue: true, Payable: true},
		Instalments: []fee.InstalmentView{
			{Seq: 1, Amount: 60000, DueOn: d(2026, 9, 30), Status: fee.InstalmentOverdue},
			{Seq: 2, Amount: 50000, DueOn: d(2026, 11, 30), Paid: 10000, Status: fee.InstalmentDue},
			{Seq: 3, Amount: 20000, DueOn: d(2027, 1, 31), Paid: 20000, Status: fee.InstalmentPaidStatus}},
		Lines:   []fee.LineView{{Item: "tuition", Label: "Tuition", Amount: 175000}},
		Waivers: []fee.WaiverView{{Sponsor: "CSC merit bursary", Amount: 20000}},
		Holds: []fee.HoldView{{Kind: "registration", Gate: apperr.Gate{Code: "hold.registration", Reason: "hold.registration.unpaid_instalment",
			Clear: &apperr.ClearAction{Type: "pay_instalment", Params: map[string]any{"seq": 1, "amount": int64(60000)}}}}}}
}

func TestMoneyPagesNeedSignIn(t *testing.T) {
	for _, path := range []string{"/fees", "/fees/pay", "/fees/payments", "/fees/slips", "/fees/slips/new"} {
		if rec := get(t, path, "en"); rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/auth/login?next=") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestFeesRenders(t *testing.T) {
	v := view("en")
	p := buildFees(v, overdueFees(), d(2026, 10, 7), feesPage{Frame: homePage{Name: "Fon Lum", Section: "fees"}})
	p.Receipts = []receiptRow{receiptRowFor(v, payment.Receipt{ID: uuid.New(), Number: "RCT-2026-000001", Amount: 25000,
		Channel: payment.ChannelMTN, IssuedAt: d(2026, 9, 1)}, time.UTC)}
	p.Review, p.Slips = true, "1 waiting for confirmation"
	got := html(t, feesView(v, p))
	contains(t, got, "Your fees", "Registration hold", "An instalment that blocks registration is overdue", `href="/fees/pay?seq=1"`,
		"Pay instalment 1", "Due now", "60,000", "Instalment 1 · was due Wed 30 Sep", "x-mf__big--late", "Pay 60,000 XAF",
		`href="/fees/slips/new"`, "Paid 25,000 · waived 20,000", "Year 175,000", "c-figure__bar--25", "Left to pay 130,000",
		"Overdue · was due Wed 30 Sep", "Due Mon 30 Nov · 40,000 left", "c-task--danger", "Tuition", "CSC merit bursary", "−20,000",
		"RCT-2026-000001", "Tue 1 Sep · MTN MoMo · 25,000 XAF", `/pdf"`, "Bank slip under review", "1 waiting for confirmation",
		`href="/fees" aria-current="page"`, "A hold is on your account")
	if strings.Contains(got, `href="/" aria-current`) {
		t.Error("Home is not the current section")
	}

	fr := view("fr")
	got = html(t, feesView(fr, buildFees(fr, overdueFees(), d(2026, 10, 7), feesPage{})))
	contains(t, got, "Vos frais", "Payer 60 000 XAF", "Tranche 1", "Reste à payer 130 000", "Blocage d&#39;inscription")

	got = html(t, feesView(v, feesPage{NoFees: true}))
	contains(t, got, "No fees this year yet")
	paid := buildFees(v, fee.FeesView{AcademicYear: "2026/27", Summary: fee.Summary{Total: 100, Paid: 100}}, d(2026, 10, 7), feesPage{})
	contains(t, html(t, feesView(v, paid)), "Nothing left to pay", "You’re all paid up for this year.")
}

func TestPayFormRenders(t *testing.T) {
	v := view("en")
	f := payForm{Options: payOptions(v, overdueFees()), Seq: "1", Key: "key-123", Errors: map[string]string{"payerMsisdn": "Enter a Cameroon mobile number"}}
	if len(f.Options) != 2 || f.Options[1].Amount != "40,000" || f.Options[0].Sub != "Lifts your registration hold" {
		t.Fatalf("%+v", f.Options)
	}
	got := html(t, payFormView(v, f))
	contains(t, got, `action="/fees/pay"`, `name="key" value="key-123"`, `name="seq" value="1" checked`, `value="mtn_momo"`, `value="orange_money"`,
		`name="payerMsisdn"`, "+237", "Enter a Cameroon mobile number", "Pay now", `name="_csrf"`)
	contains(t, html(t, payFormView(v, payForm{Nothing: true})), "Nothing left to pay")
}

func TestPaymentStates(t *testing.T) {
	v := view("en")
	seq := 1
	pv := payment.View{Payment: payment.Payment{ID: uuid.MustParse("7f2a9c00-0000-4000-8000-000000000001"), Amount: 60000, Channel: payment.ChannelMTN,
		PayerMSISDN: "237677412290", InstalmentSeq: &seq, Status: payment.StatusPending}}

	s := stateOf(v, pv, time.UTC)
	got := html(t, paymentStatusBlock(v, s))
	contains(t, got, "Check your phone", "677412290", "60,000 XAF", `hx-get="/fees/payments/7f2a9c00-0000-4000-8000-000000000001/status"`,
		`hx-trigger="every 3s"`, "Check again", "Instalment 1", "7F2A9C00")

	code := payment.FailureDeclined
	pv.Status, pv.FailureCode = payment.StatusFailed, &code
	got = html(t, paymentStatusBlock(v, stateOf(v, pv, time.UTC)))
	contains(t, got, "didn’t go through", "declined", `href="/fees/pay?seq=1"`)
	if strings.Contains(got, "hx-trigger") {
		t.Error("a failed payment doesn't poll")
	}

	pv.Status, pv.FailureCode = payment.StatusConfirmed, nil
	if s := stateOf(v, pv, time.UTC); s.State != "issuing" || !s.Poll {
		t.Fatalf("confirmed without a receipt keeps polling: %+v", s)
	}
	rid := uuid.New()
	pv.Receipt = &payment.Receipt{ID: rid, Number: "RCT-2026-000123", Amount: 60000, BalanceAfter: 70000, IssuedAt: time.Date(2026, 10, 7, 13, 58, 0, 0, time.UTC)}
	got = html(t, paymentView(v, homePage{}, stateOf(v, pv, time.UTC)))
	contains(t, got, "60,000 XAF paid", "RCT-2026-000123", "70,000 XAF", "Wed 7 Oct, 13:58", "/fees/receipts/"+rid.String()+"/pdf", "Download receipt (PDF)")
	if strings.Contains(got, "hx-trigger") {
		t.Error("a paid payment doesn't poll")
	}
}

func TestSlipsRender(t *testing.T) {
	v := view("en")
	reason := "The slip shows another matricule"
	confirmed := money.XAF(59000)
	rows := []payment.BankSlip{
		{ID: uuid.New(), BankCode: "AFRILAND", Reference: "AFB0098", Amount: 60000, PaidOn: d(2026, 10, 7), Status: payment.SlipPending},
		{ID: uuid.New(), BankCode: "UBA", Reference: "UBA77", Amount: 60000, ConfirmedAmount: &confirmed, PaidOn: d(2026, 9, 1), Status: payment.SlipApproved},
		{ID: uuid.New(), BankCode: "SGC", Reference: "SG1", Amount: 10000, PaidOn: d(2026, 9, 2), Status: payment.SlipRejected, RejectReason: &reason}}
	p := slipsOf(v, listAt(t, "/fees/slips?sent=1", "/fees/slips", "", "state"), rows)
	p.Sent = true
	got := html(t, slipsView(v, p))
	contains(t, got, "Slip received", "60,000 XAF · AFRILAND", "Pending", "59,000 XAF · UBA", "Confirmed", "Rejected", reason,
		`href="/fees/slips/`+rows[2].ID.String()+`"`, "Fix and resubmit", "doesn’t lift a hold",
		// filter tabs with counts, the pager; the one-off notice doesn't follow the links
		`class="c-filtertabs"`, `href="/fees/slips" aria-current="page"`, `href="/fees/slips?state=rejected"`, `href="/fees/slips?state=pending"`,
		`class="c-pager"`, "1–3 of 3", `class="x-sh__list"`)
	if strings.Contains(got, "sent=1") {
		t.Error("the notice follows the list's links")
	}
	// one state: only its rows, the tab current
	got = html(t, slipsView(v, slipsOf(v, listAt(t, "/fees/slips?state=rejected", "/fees/slips", "", "state"), rows)))
	contains(t, got, `href="/fees/slips?state=rejected" aria-current="page"`, "SGC", "1–1 of 1")
	if strings.Contains(got, "AFRILAND") {
		t.Error("a pending slip shows under Rejected")
	}
	// no slips: no tabs, no pager
	got = html(t, slipsView(v, slipsOf(v, listAt(t, "/fees/slips", "/fees/slips", "", "state"), nil)))
	contains(t, got, "No bank slips")
	if strings.Contains(got, "c-filtertabs") || strings.Contains(got, "c-pager") {
		t.Error("an empty list has tabs or a pager")
	}

	f := slipForm{ID: rows[2].ID.String(), Version: "3", Reason: reason, Bank: "SGC", Ref: "SG1", Amount: "10000", PaidOn: "2026-09-02",
		Today: "2026-10-07", HasPhoto: true, Errors: map[string]string{"reference": "Enter the reference"}}
	got = html(t, slipFormView(v, f))
	contains(t, got, `action="/fees/slips/`+rows[2].ID.String()+`"`, `enctype="multipart/form-data"`, `name="version" value="3"`,
		"Why it was sent back", reason, `type="date"`, `max="2026-10-07"`, `type="file"`, "Leave empty to keep", "Enter the reference", "Send again")
	if strings.Contains(got, `capture="environment" required`) {
		t.Error("the photo isn't required when resubmitting")
	}
	contains(t, html(t, slipFormView(view("fr"), slipForm{Today: "2026-10-07"})), "Ajouter un paiement bancaire", "Envoyer le bordereau")
}

func TestReceiptAndHistory(t *testing.T) {
	v := view("en")
	rc := payment.Receipt{ID: uuid.New(), Number: "RCT-2026-000123", VerificationCode: "abc", HolderName: "Fon Lum", Matricule: "UBA26-CS-0418",
		Amount: 60000, Channel: payment.ChannelOrange, Parts: []payment.ReceiptPart{{Seq: 1, Amount: 60000}}, BalanceAfter: 70000, Status: "valid",
		IssuedAt: d(2026, 10, 7)}
	got := html(t, receiptView(v, receiptFor(v, rc, time.UTC)))
	contains(t, got, "RCT-2026-000123", "60,000 XAF", "Orange Money", "Instalment 1", "70,000 XAF", "UBA26-CS-0418", `hx-boost="false"`, "/pdf")
	rc.Status = "revoked"
	contains(t, html(t, receiptView(v, receiptFor(v, rc, time.UTC))), "This receipt was revoked")

	seq := 1
	pv := payment.View{Payment: payment.Payment{ID: uuid.New(), Amount: 60000, Channel: payment.ChannelMTN, InstalmentSeq: &seq, Status: payment.StatusConfirmed,
		CreatedAt: d(2026, 10, 7)}, Receipt: &rc}
	failed := payment.View{Payment: payment.Payment{ID: uuid.New(), Amount: 60000, Channel: payment.ChannelMTN, Status: payment.StatusFailed, CreatedAt: d(2026, 10, 6)}}
	var h historyPage
	rows := []string{}
	for _, x := range []payment.View{pv, failed} {
		r := historyRow(v, x, time.UTC)
		h.Rows = append(h.Rows, r)
		rows = append(rows, r.Title+"|"+r.Sub+"|"+r.Due+"|"+r.Href)
	}
	contains(t, html(t, historyView(v, h)), "Payment history", "RCT-2026-000123", "Failed")
	contains(t, html(t, historyView(v, historyPage{})), "No payments yet")

	// the list: tabs by state with counts, filtered, paged in memory
	ps := []payment.View{pv}
	for i := range 30 {
		ps = append(ps, payment.View{Payment: payment.Payment{ID: uuid.New(), Amount: money.XAF(1000 + i), Channel: payment.ChannelMTN,
			Status: payment.StatusFailed, CreatedAt: d(2026, 9, 1)}})
	}
	got = html(t, historyView(v, historyOf(v, listAt(t, "/fees/payments?state=failed&page=2", "/fees/payments", "", "state"), ps, time.UTC)))
	contains(t, got, `href="/fees/payments?state=failed" aria-current="page"`, `href="/fees/payments?state=confirmed"`,
		`<span class="c-count">31</span>`, `<span class="c-count c-count--selected">30</span>`, "26–30 of 30",
		`href="/fees/payments?state=failed" aria-label="Previous page"`, `href="/fees/payments?rows=50&amp;state=failed"`)
	if strings.Contains(got, "RCT-2026-000123") {
		t.Error("a confirmed payment shows under Failed")
	}
	got = html(t, historyView(v, historyOf(v, listAt(t, "/fees/payments?state=pending", "/fees/payments", "", "state"), ps, time.UTC)))
	contains(t, got, "Nothing here", `href="/fees/payments"`)
	if strings.Contains(got, "c-pager") {
		t.Error("an empty filter has a pager")
	}
	if !strings.Contains(rows[0], "60,000 XAF · MTN MoMo|RCT-2026-000123 · Wed 7 Oct, 00:00 · Instalment 1|Confirmed|/fees/receipts/") ||
		!strings.Contains(rows[1], "|Failed|/fees/payments/") {
		t.Fatalf("%q", rows)
	}
}

// The slip photo goes to the presigned URL as a PUT with its type.
func TestPutFile(t *testing.T) {
	var got struct{ method, ct, body string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.ct, got.body = r.Method, r.Header.Get("Content-Type"), string(b)
	}))
	defer srv.Close()
	if err := putFile(context.Background(), srv.Client(), srv.URL+"/k.png", "image/png", []byte("png")); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPut || got.ct != "image/png" || got.body != "png" {
		t.Fatalf("%+v", got)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer bad.Close()
	if err := putFile(context.Background(), bad.Client(), bad.URL, "image/png", nil); err == nil {
		t.Fatal("a refused upload is an error")
	}
}
