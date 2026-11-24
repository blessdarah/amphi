package fee

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func sample() *Invoice {
	return &Invoice{
		Lines: []Line{{"tuition", 300000}, {"medical", 50000}},
		Instalments: []Instalment{
			{Seq: 1, Amount: 150000, DueOn: day(2026, 10, 15), BlocksRegistration: true},
			{Seq: 2, Amount: 200000, DueOn: day(2027, 1, 15)},
		},
	}
}

func TestBalances(t *testing.T) {
	inv := sample()
	if inv.Total() != 350000 || inv.Balance() != 350000 {
		t.Fatalf("total %d balance %d", inv.Total(), inv.Balance())
	}
	inv.Allocations = []Allocation{{PaymentID: uuid.New(), Seq: 1, Amount: 100000}}
	if inv.Balance() != 250000 || inv.InstalmentRemaining(1) != 50000 {
		t.Fatalf("balance %d remaining1 %d", inv.Balance(), inv.InstalmentRemaining(1))
	}
	inv.Waivers = []AppliedWaiver{{Amount: 1_000_000}}
	if inv.Balance() != 0 {
		t.Fatal("balance must not go negative")
	}
}

func TestOverdueBlockingAndNext(t *testing.T) {
	inv := sample()
	today := day(2026, 11, 16)
	if got := inv.OverdueBlocking(today); len(got) != 1 || got[0] != 1 {
		t.Fatalf("got %v", got)
	}
	if st := inv.InstalmentStatusOn(inv.Instalments[0], today); st != InstalmentOverdue {
		t.Fatalf("got %s", st)
	}
	inv.Allocations = []Allocation{{Seq: 1, Amount: 150000}}
	if got := inv.OverdueBlocking(today); len(got) != 0 {
		t.Fatalf("paid instalment still blocking: %v", got)
	}
	if next, ok := inv.NextInstalment(); !ok || next.Seq != 2 {
		t.Fatalf("next %+v", next)
	}
	// Due today is not overdue.
	if st := inv.InstalmentStatusOn(inv.Instalments[1], day(2027, 1, 15)); st != InstalmentDue {
		t.Fatalf("got %s", st)
	}
}

func allocInvoice() *Invoice {
	return &Invoice{ID: uuid.New(), Status: InvoiceIssued, Version: 1, Lines: []Line{{"tuition", 300}},
		Instalments: []Instalment{{Seq: 1, Amount: 100}, {Seq: 2, Amount: 200}}}
}

func TestAllocateTargetThenOldestAndNeverPastTheBalance(t *testing.T) {
	inv := allocInvoice()
	pay := uuid.New()
	target := 2
	added, excess := inv.Allocate(pay, &target, 250, time.Now())
	if len(added) != 2 || added[0].Seq != 2 || added[0].Amount != 200 || added[1].Seq != 1 || added[1].Amount != 50 || excess != 0 {
		t.Fatalf("allocated: %+v excess %d", added, excess)
	}
	if inv.Status != InvoicePartiallyPaid || inv.Balance() != 50 || inv.Version != 2 {
		t.Fatalf("after: %s %d v%d", inv.Status, inv.Balance(), inv.Version)
	}
	if again, _ := inv.Allocate(pay, &target, 250, time.Now()); again != nil || inv.Version != 2 {
		t.Fatal("the same payment applied twice")
	}
	_, excess = inv.Allocate(uuid.New(), nil, 80, time.Now())
	if excess != 30 || inv.Status != InvoicePaid || inv.Balance() != 0 {
		t.Fatalf("overpaid: excess %d %s %d", excess, inv.Status, inv.Balance())
	}
}
