package payment

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

var now = time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

func pending() Payment {
	ref := "P1"
	return Payment{ID: uuid.New(), Amount: 1000, Status: StatusPending, ProviderRef: &ref, Version: 2}
}

func TestConfirmIsIdempotentAndChecksTheProvider(t *testing.T) {
	p := pending()
	if _, err := p.Confirm("OTHER", 1000, now); !errors.Is(err, ErrRefMismatch) {
		t.Fatalf("other ref: %v", err)
	}
	if _, err := p.Confirm("P1", 999, now); !errors.Is(err, ErrAmountMismatch) || p.Status != StatusPending {
		t.Fatalf("other amount: %v %s", err, p.Status)
	}
	if ok, err := p.Confirm("P1", 1000, now); !ok || err != nil || p.Status != StatusConfirmed || p.Version != 3 {
		t.Fatalf("confirm: %v %v %+v", ok, err, p)
	}
	if ok, err := p.Confirm("P1", 1000, now); ok || err != nil || p.Version != 3 {
		t.Fatalf("duplicate: %v %v", ok, err)
	}
	if _, err := p.Fail("declined", now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("fail after confirm: %v", err)
	}
}

func TestOnlyATimeoutCanStillBeConfirmed(t *testing.T) {
	p := pending()
	if _, err := p.Fail(FailureTimeout, now); err != nil {
		t.Fatal(err)
	}
	if ok, err := p.Confirm("P1", 1000, now); !ok || err != nil || p.FailureCode != nil {
		t.Fatalf("late success: %v %v", ok, err)
	}
	d := pending()
	if _, err := d.Fail(FailureDeclined, now); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Confirm("P1", 1000, now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("declined then success: %v", err)
	}
}

func TestMSISDN(t *testing.T) {
	for in, want := range map[string]string{"670000000": "237670000000", "+237 69 00 00 000": "237690000000", "00237655000000": "237655000000"} {
		if got, err := NormalizeMSISDN(in); err != nil || got != want {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	for _, in := range []string{"12345", "770000000", "67000000a"} {
		if _, err := NormalizeMSISDN(in); err == nil {
			t.Errorf("%s accepted", in)
		}
	}
	for in, want := range map[string]Channel{"237670000000": ChannelMTN, "237652000000": ChannelMTN, "237690000000": ChannelOrange, "237656000000": ChannelOrange} {
		if got, ok := DetectChannel(in); !ok || got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if _, ok := DetectChannel("237620000000"); ok {
		t.Error("unknown prefix detected")
	}
}

func TestSlipSeparationOfDuties(t *testing.T) {
	cashier, bursar := uuid.New(), uuid.New()
	b := BankSlip{Amount: 1000, Status: SlipPending, Version: 1}
	if err := b.Approve(bursar, uuid.New(), now); !errors.Is(err, ErrSlipStatus) {
		t.Fatalf("approve pending: %v", err)
	}
	if err := b.Confirm(cashier, "REF", 900, now); err != nil || b.PaidAmount() != 900 {
		t.Fatalf("confirm: %v %d", err, b.PaidAmount())
	}
	if err := b.Approve(cashier, uuid.New(), now); !errors.Is(err, ErrSameUser) {
		t.Fatalf("own approval: %v", err)
	}
	if err := b.Approve(bursar, uuid.New(), now); err != nil || b.StudentState() != "confirmed" || b.PaymentID == nil {
		t.Fatalf("approve: %v %+v", err, b)
	}
	if err := b.Reject("late", now); !errors.Is(err, ErrSlipStatus) {
		t.Fatalf("reject approved: %v", err)
	}
}

func TestLineMatching(t *testing.T) {
	b := BankSlip{Amount: 1000, PaidOn: now}
	for name, c := range map[string]struct {
		l    StatementLine
		want bool
	}{
		"same":        {StatementLine{Amount: 1000, PaidOn: now.Add(72 * time.Hour)}, true},
		"too far":     {StatementLine{Amount: 1000, PaidOn: now.Add(96 * time.Hour)}, false},
		"other money": {StatementLine{Amount: 1001, PaidOn: now}, false},
	} {
		if got := c.l.Matches(b); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestVerifyCallback(t *testing.T) {
	a := NewAggregator(AggregatorConfig{Secret: "s"})
	id := uuid.New()
	body := []byte(`{"merchantRef":"` + id.String() + `","providerRef":"P","state":"successful","amount":100}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := hex.EncodeToString(Sign("s", ts, body))
	cb, err := a.VerifyCallback(sig, ts, body, now)
	if err != nil || cb.PaymentID != id || cb.Amount != 100 {
		t.Fatalf("good: %v %+v", err, cb)
	}
	bad := map[string]func() error{
		"tampered": func() error { _, e := a.VerifyCallback(sig, ts, append(body, ' '), now); return e },
		"replayed": func() error { _, e := a.VerifyCallback(sig, ts, body, now.Add(6*time.Minute)); return e },
		"no secret": func() error {
			_, e := NewAggregator(AggregatorConfig{}).VerifyCallback(hex.EncodeToString(Sign("", ts, body)), ts, body, now)
			return e
		},
	}
	for name, f := range bad {
		if !errors.Is(f(), ErrBadSignature) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestReceiptPDF(t *testing.T) {
	r := Receipt{Number: ReceiptNumber(2026, 123), VerificationCode: "abc", HolderName: "Zoé (A)", Matricule: "24SC0001",
		Amount: money.XAF(150000), Channel: ChannelMTN, Parts: []ReceiptPart{{Seq: 1, Amount: 150000}}, IssuedAt: now}
	if r.Number != "RCT-2026-000123" {
		t.Fatal(r.Number)
	}
	b, err := RenderReceiptPDF(r, "University", "https://uba.example/v1/verify/receipts/abc", ReceiptLabels{Title: "Reçu",
		Channels: map[Channel]string{ChannelMTN: "MTN MoMo"}})
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-1.4")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatalf("pdf: %v %d", err, len(b))
	}
	if !bytes.Contains(b, []byte(`Zo\351 \(A\)`)) {
		t.Error("name not escaped for WinAnsi")
	}
}
