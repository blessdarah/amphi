package fee

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func charge(item string, a money.XAF) Line { return Line{Item: item, Amount: a, Kind: LineCharge} }

func sample() *Invoice {
	return &Invoice{
		Lines: []Line{charge("tuition", 300000), charge("medical", 50000)},
		Instalments: []Instalment{
			{Seq: 1, Amount: 150000, DueOn: day(2026, 10, 15), BlocksRegistration: true},
			{Seq: 2, Amount: 200000, DueOn: day(2027, 1, 15)},
		},
		Rules: StructureRules{Holds: DefaultHoldSettings()},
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

func TestOverdueGraceAndThreshold(t *testing.T) {
	inv := sample()
	inv.Rules.Holds.GraceDays = 15
	if got := inv.OverdueBlocking(day(2026, 10, 30)); len(got) != 0 {
		t.Fatalf("inside the grace days: %v", got)
	}
	if got := inv.OverdueBlocking(day(2026, 10, 31)); len(got) != 1 {
		t.Fatalf("after the grace days: %v", got)
	}
	inv.Rules.Holds.IgnoreBelow = 5000
	inv.Allocations = []Allocation{{PaymentID: uuid.New(), Seq: 1, Amount: 146000}} // 4 000 left: bank charges
	if got := inv.OverdueBlocking(day(2026, 11, 30)); len(got) != 0 {
		t.Fatalf("below the threshold: %v", got)
	}
	if n := inv.NewlyOverdue(day(2026, 11, 30)); len(n) != 0 {
		t.Fatal("below the threshold is not announced")
	}
	inv.Allocations = []Allocation{{PaymentID: uuid.New(), Seq: 1, Amount: 140000}}
	n := inv.NewlyOverdue(day(2026, 11, 30))
	if len(n) != 1 || n[0].Seq != 1 {
		t.Fatalf("newly overdue %v", n)
	}
	inv.MarkOverdue(1, day(2026, 11, 30))
	if n := inv.NewlyOverdue(day(2026, 12, 1)); len(n) != 0 {
		t.Fatal("announced twice")
	}
}

func allocInvoice() *Invoice {
	return &Invoice{ID: uuid.New(), Status: InvoiceIssued, Version: 1, Lines: []Line{charge("tuition", 300)},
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

func TestPenaltyCalcAndCap(t *testing.T) {
	flat := Penalty{Amount: 10000, Type: PenaltyFlat, AfterDays: 15, Mode: PenaltyPerInstalment, Cap: 15000}
	if a := flat.Calc(100000, 0); a != 10000 {
		t.Fatalf("flat %d", a)
	}
	if a := flat.Calc(100000, 10000); a != 5000 {
		t.Fatalf("capped %d", a)
	}
	if a := flat.Calc(100000, 15000); a != 0 {
		t.Fatalf("at the cap %d", a)
	}
	pct := Penalty{Amount: 500, Type: PenaltyPercent, Mode: PenaltyOnce} // 5 %
	if a := pct.Calc(66800, 0); a != 3340 {
		t.Fatalf("percent %d", a)
	}
}

func TestAddPenaltiesOncePerInstalmentAndCapped(t *testing.T) {
	inv := sample()
	inv.Rules.Penalty = &Penalty{Amount: 10000, Type: PenaltyFlat, AfterDays: 15, Mode: PenaltyPerInstalment, Cap: 15000}
	now := time.Now()
	if added := inv.AddPenalties(day(2026, 10, 30), now); len(added) != 0 {
		t.Fatalf("15 days late is not yet: %v", added)
	}
	added := inv.AddPenalties(day(2026, 10, 31), now)
	if len(added) != 1 || added[0].Item != "penalty:1" || added[0].Amount != 10000 || added[0].Seq != 1 {
		t.Fatalf("first penalty %+v", added)
	}
	if again := inv.AddPenalties(day(2026, 11, 1), now); len(again) != 0 {
		t.Fatal("penalty added twice")
	}
	if inv.InstalmentRemaining(1) != 160000 || inv.Balance() != 360000 {
		t.Fatalf("penalty owed on instalment 1: %d, balance %d", inv.InstalmentRemaining(1), inv.Balance())
	}
	added = inv.AddPenalties(day(2027, 2, 1), now)
	if len(added) != 1 || added[0].Amount != 5000 || inv.Penalties() != 15000 {
		t.Fatalf("second penalty capped: %+v total %d", added, inv.Penalties())
	}
	// A paid instalment gets no penalty; "once" adds one in all.
	inv2 := sample()
	inv2.Rules.Penalty = &Penalty{Amount: 500, Type: PenaltyPercent, Mode: PenaltyOnce}
	inv2.Allocations = []Allocation{{PaymentID: uuid.New(), Seq: 1, Amount: 150000}}
	added = inv2.AddPenalties(day(2027, 3, 1), now)
	if len(added) != 1 || added[0].Item != "penalty" || added[0].Seq != 2 || added[0].Amount != 10000 {
		t.Fatalf("once: %+v", added)
	}
	if again := inv2.AddPenalties(day(2027, 3, 2), now); len(again) != 0 {
		t.Fatal("once added twice")
	}
}

func TestDiscountLinesAndReversal(t *testing.T) {
	inv := sample()
	award := uuid.New()
	full := Scheme{Name: "VC Merit", Type: SchemeFull, Items: []string{"tuition"}}
	half := Scheme{Name: "Staff child", Type: SchemePercent, Value: 5000, Items: []string{"tuition"}}
	amount := full.Discount(inv.DiscountBase(full.Items))
	if amount != 300000 {
		t.Fatalf("full waiver of tuition %d", amount)
	}
	line, ok := inv.AddDiscount(award, full.Name, amount, time.Now())
	if !ok || line.Amount != -300000 || line.Kind != LineDiscount || inv.Balance() != 50000 {
		t.Fatalf("discount %+v balance %d", line, inv.Balance())
	}
	if _, again := inv.AddDiscount(award, full.Name, amount, time.Now()); again {
		t.Fatal("discount added twice")
	}
	// The rest is already covered: a second scheme on tuition gets nothing.
	if a := half.Discount(inv.DiscountBase(half.Items)); a != 0 {
		t.Fatalf("already covered: %d", a)
	}
	// The discount comes off the oldest instalment first.
	if inv.InstalmentRemaining(1) != 0 || inv.InstalmentRemaining(2) != 50000 {
		t.Fatalf("remaining %d %d", inv.InstalmentRemaining(1), inv.InstalmentRemaining(2))
	}
	rev, ok := inv.ReverseDiscount(award, full.Name, time.Now())
	if !ok || rev.Amount != 300000 || inv.Balance() != 350000 {
		t.Fatalf("reversal %+v balance %d", rev, inv.Balance())
	}
	if _, again := inv.ReverseDiscount(award, full.Name, time.Now()); again {
		t.Fatal("reversed twice")
	}
	fixed := Scheme{Type: SchemeFixed, Value: 75000}
	if fixed.Discount(50000) != 50000 || fixed.Discount(100000) != 75000 {
		t.Fatal("a fixed amount never passes what is covered")
	}
}

func TestDiscountAfterPaymentFreesCredit(t *testing.T) {
	inv := sample()
	inv.Version, inv.Status = 1, InvoiceIssued
	inv.Allocate(uuid.New(), nil, 350000, time.Now())
	if inv.Status != InvoicePaid {
		t.Fatalf("status %s", inv.Status)
	}
	inv.AddDiscount(uuid.New(), "Bursary", 100000, time.Now())
	if inv.Excess() != 100000 || inv.Balance() != 0 {
		t.Fatalf("excess %d balance %d", inv.Excess(), inv.Balance())
	}
	if x := inv.TakeExcess(); x != 100000 || inv.Excess() != 0 || inv.Credited != 100000 || inv.Status != InvoicePaid {
		t.Fatalf("taken %d excess %d credited %d %s", x, inv.Excess(), inv.Credited, inv.Status)
	}
}

func TestCreditUseAtIssue(t *testing.T) {
	s := draft(t)
	s.Status = StructurePublished
	inv, given, err := IssueInvoice(uuid.New(), uuid.New(), s, nil, testNow)
	if err != nil || len(given) != 0 {
		t.Fatal(err)
	}
	entry := uuid.New()
	added, left := inv.AllocateCredit(entry, 120000, testNow)
	// Instalment 1 is 33.33 % of 350 000 = 116 655; the rest goes to instalment 2.
	if left != 0 || len(added) != 2 || added[0].Seq != 1 || added[0].Amount != 116655 || added[1].Amount != 3345 ||
		added[0].Source != SourceCredit || added[0].PaymentID != entry {
		t.Fatalf("credit allocated %+v left %d", added, left)
	}
	if inv.Balance() != 230000 || inv.Status != InvoicePartiallyPaid {
		t.Fatalf("balance %d %s", inv.Balance(), inv.Status)
	}
}

func TestIssueSnapshotsAndDiscountsAtIssue(t *testing.T) {
	s := draft(t)
	s.Status = StructurePublished
	s.Rules = StructureRules{Penalty: &Penalty{Amount: 10000, Type: PenaltyFlat, AfterDays: 15, Mode: PenaltyPerInstalment},
		Holds: HoldSettings{GraceDays: 15, IgnoreBelow: 5000, Blocks: []string{"registration", "results"}, LiftRoles: []string{"bursar"}}}
	award := uuid.New()
	inv, given, err := IssueInvoice(uuid.New(), uuid.New(), s, []PlannedDiscount{{AwardID: award,
		Scheme: Scheme{Name: "Women in STEM", Type: SchemeFixed, Value: 75000, Items: []string{"tuition"}}}}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if given[award] != 75000 || inv.Total() != 275000 || inv.Discounts() != -75000 {
		t.Fatalf("given %d total %d", given[award], inv.Total())
	}
	var sum money.XAF
	for _, in := range inv.Instalments {
		sum += in.Amount
	}
	if sum != 275000 || inv.Balance() != 275000 {
		t.Fatalf("instalments split the net amount: %d", sum)
	}
	// The structure changing afterwards doesn't change the invoice.
	s.Rules.Penalty.Amount, s.Rules.Holds.Blocks[0] = 99, "hall"
	if inv.Rules.Penalty.Amount != 10000 || inv.Rules.Holds.Blocks[0] != "registration" {
		t.Fatal("rules not snapshotted")
	}
	if _, _, err := IssueInvoice(uuid.New(), uuid.New(), draft(t), nil, testNow); err == nil {
		t.Fatal("issued from a draft")
	}
}

func TestWaiverLimits(t *testing.T) {
	inv := sample()
	requester, bursar := uuid.New(), uuid.New()
	if _, err := NewWaiver(uuid.New(), inv, WaiverInput{Lines: []string{"medical"}, Amount: 60000, Sponsor: "Church", Reason: "Hardship"}, requester, testNow); code(err) != "waiver.exceeds_balance" {
		t.Fatalf("more than the line: %v", err)
	}
	w, err := NewWaiver(uuid.New(), inv, WaiverInput{Lines: []string{"tuition"}, PercentBP: 5000, Sponsor: "Church", Reason: "Hardship"}, requester, testNow)
	if err != nil || w.Amount != 150000 {
		t.Fatalf("50 %% of tuition: %v %d", err, w.Amount)
	}
	if err := w.Approve(inv, requester, testNow); code(err) != "waiver.same_user" {
		t.Fatalf("requester approves: %v", err)
	}
	if err := w.Approve(inv, bursar, testNow); err != nil || inv.Waived() != 150000 || w.Status != WaiverApproved {
		t.Fatalf("approve: %v waived %d", err, inv.Waived())
	}
	// Tuition still owes 150 000 once the first waiver is off.
	if inv.WaiverLimit([]string{"tuition"}) != 150000 {
		t.Fatalf("limit %d", inv.WaiverLimit([]string{"tuition"}))
	}
	w2, err := NewWaiver(uuid.New(), inv, WaiverInput{Lines: []string{"tuition"}, Amount: 150000, Sponsor: "Church", Reason: "Rest"}, requester, testNow)
	if err != nil {
		t.Fatal(err)
	}
	inv.Allocations = []Allocation{{PaymentID: uuid.New(), Seq: 1, Amount: 100000}} // the balance went down meanwhile
	if err := w2.Approve(inv, bursar, testNow); code(err) != "waiver.exceeds_balance" {
		t.Fatalf("checked again at approval: %v", err)
	}
	if err := w2.Reject("", bursar, testNow); err == nil {
		t.Fatal("reject without a reason")
	}
	if err := w2.Reject("Paid by the family", bursar, testNow); err != nil || w2.Status != WaiverRejected {
		t.Fatal(err)
	}
}

func TestEligibilityMatching(t *testing.T) {
	sc, fac := 300, uuid.New()
	e := Eligibility{MinLevel: &sc, Faculties: []uuid.UUID{fac}, Sex: "female", MinCGPA: new(int)}
	p := StudentProfile{FacultyID: fac, Level: 300, Sex: "female", Category: "regular"}
	if !e.Matches(p) {
		t.Fatal("should match (CGPA is checked after results)")
	}
	for name, q := range map[string]StudentProfile{
		"level":   {FacultyID: fac, Level: 200, Sex: "female"},
		"faculty": {FacultyID: uuid.New(), Level: 300, Sex: "female"},
		"sex":     {FacultyID: fac, Level: 300, Sex: "male"},
	} {
		if e.Matches(q) {
			t.Errorf("%s: matched", name)
		}
	}
	if !(Eligibility{}).Matches(p) {
		t.Fatal("no conditions match everyone")
	}
	cats := Eligibility{Categories: []string{"evening"}}
	if cats.Matches(p) {
		t.Fatal("category")
	}
}

func TestSchemeLifecycleAndRules(t *testing.T) {
	bursar, vc := uuid.New(), uuid.New()
	in := SchemeInput{Code: "VCM", Name: "Vice-Chancellor's Merit Award", Type: SchemeFull, Items: []string{"tuition"}, BudgetCap: 2500000}
	if _, err := NewScheme(uuid.New(), SchemeInput{Code: "vc m", Name: "x", Type: SchemeFull, Items: []string{"tuition"}}, bursar, testNow); err == nil {
		t.Fatal("bad code")
	}
	if _, err := NewScheme(uuid.New(), SchemeInput{Code: "VCM", Name: "Merit", Type: SchemePercent, Value: 12000, Items: []string{"tuition"}}, bursar, testNow); err == nil {
		t.Fatal("over 100 %")
	}
	sc, err := NewScheme(uuid.New(), in, bursar, testNow)
	if err != nil || sc.Status != SchemeDraft || sc.Renewal != RenewalNone {
		t.Fatal(err)
	}
	if err := sc.Approve(vc, testNow); err != ErrSchemeStatus {
		t.Fatal("approved a draft")
	}
	if err := sc.Submit(bursar, testNow); err != nil {
		t.Fatal(err)
	}
	if err := sc.Approve(bursar, testNow); err != ErrSchemeSameUser {
		t.Fatalf("submitter approves: %v", err)
	}
	if err := sc.Return("Budget too high", vc, testNow); err != nil || sc.Status != SchemeDraft || sc.ReturnReason == "" {
		t.Fatal(err)
	}
	in.BudgetCap = 1800000
	if err := sc.Edit(in, testNow); err != nil {
		t.Fatal(err)
	}
	_ = sc.Submit(bursar, testNow)
	if err := sc.Approve(vc, testNow); err != nil || sc.Status != SchemeActive {
		t.Fatal(err)
	}
	if err := sc.Edit(in, testNow); err != ErrSchemeStatus {
		t.Fatal("edited an active scheme")
	}
	if err := sc.Archive(testNow); err != nil || sc.Status != SchemeArchived {
		t.Fatal(err)
	}
}

func TestAwardSeparationAndRevoke(t *testing.T) {
	dean, bursar := uuid.New(), uuid.New()
	a := Award{Status: AwardNominated, NominatedBy: dean, Version: 1}
	if err := a.Approve(dean, testNow); err != ErrAwardSameUser {
		t.Fatalf("nominator approves: %v", err)
	}
	if err := a.Approve(bursar, testNow); err != nil || a.Status != AwardApproved {
		t.Fatal(err)
	}
	if err := a.Revoke("", bursar, testNow); err == nil {
		t.Fatal("revoked with no reason and no request")
	}
	if err := a.RequestRevoke("Left the university", dean, testNow); err != nil {
		t.Fatal(err)
	}
	if err := a.RequestRevoke("again", dean, testNow); err == nil {
		t.Fatal("asked twice")
	}
	if err := a.Revoke("", bursar, testNow); err != nil || a.Status != AwardRevoked || a.RevokeReason != "Left the university" {
		t.Fatalf("revoke on the Dean's request: %v %q", err, a.RevokeReason)
	}
}

func TestStructureRulesValidation(t *testing.T) {
	s := draft(t)
	known := func(k string) bool { return k == "director_student_affairs" || k == "bursar" }
	ok := StructureRules{Penalty: &Penalty{Amount: 10000, Type: PenaltyFlat, AfterDays: 15, Mode: PenaltyPerInstalment, Cap: 20000},
		Holds: HoldSettings{GraceDays: 15, IgnoreBelow: 5000, Blocks: []string{"results", "registration", "results"},
			LiftRoles: []string{"director_student_affairs"}, Reasons: []string{" Payment promise signed ", "Scholarship pending"}}}
	changed, err := s.SetRules(ok, known, testNow)
	if err != nil || !changed {
		t.Fatal(err)
	}
	h := s.Rules.Holds
	if len(h.Blocks) != 2 || h.Blocks[0] != "registration" || h.LiftRoles[0] != "bursar" || len(h.LiftRoles) != 2 || h.Reasons[0] != "Payment promise signed" {
		t.Fatalf("normalised %+v", h)
	}
	if again, _ := s.SetRules(ok, known, testNow); again {
		t.Fatal("same rules count as a change")
	}
	for name, r := range map[string]StructureRules{
		"unknown role":   {Holds: HoldSettings{Blocks: []string{"registration"}, LiftRoles: []string{"janitor"}}},
		"unknown block":  {Holds: HoldSettings{Blocks: []string{"library"}}},
		"no block":       {Holds: HoldSettings{}},
		"percent > 100":  {Penalty: &Penalty{Amount: 20000, Type: PenaltyPercent, Mode: PenaltyOnce}, Holds: DefaultHoldSettings()},
		"cap below one":  {Penalty: &Penalty{Amount: 10000, Type: PenaltyFlat, Mode: PenaltyOnce, Cap: 5000}, Holds: DefaultHoldSettings()},
		"bad mode":       {Penalty: &Penalty{Amount: 10000, Type: PenaltyFlat, Mode: "weekly"}, Holds: DefaultHoldSettings()},
		"negative grace": {Holds: HoldSettings{GraceDays: -1, Blocks: []string{"registration"}}},
	} {
		if _, err := s.SetRules(r, known, testNow); code(err) != "request.invalid" {
			t.Errorf("%s: %v", name, err)
		}
	}
	s.Status = StructurePublished
	if _, err := s.SetRules(ok, known, testNow); err != ErrStructureImmutable {
		t.Fatal("rules changed on a published structure")
	}
}
