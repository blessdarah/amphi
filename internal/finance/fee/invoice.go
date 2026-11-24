// Package fee is M17 Fees & billing (LLD M17 Fees and Holds). It owns what is owed.
package fee

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

type InvoiceStatus string

const (
	InvoiceIssued        InvoiceStatus = "issued"
	InvoicePartiallyPaid InvoiceStatus = "partially_paid"
	InvoicePaid          InvoiceStatus = "paid"
	InvoiceWaived        InvoiceStatus = "waived"
)

var InvoiceStatuses = []InvoiceStatus{InvoiceIssued, InvoicePartiallyPaid, InvoicePaid, InvoiceWaived}

// LineKind says where a line comes from.
type LineKind string

const (
	LineCharge   LineKind = "charge"   // a fee item of the structure
	LineDiscount LineKind = "discount" // a scholarship award (negative)
	LineReversal LineKind = "reversal" // a revoked award's discount, given back (positive)
	LinePenalty  LineKind = "penalty"  // a late-payment penalty
)

// Line item codes beyond the structure's items. Each is unique on an invoice, so each is added once.
const (
	itemPenalty           = "penalty"               // penalty:<seq>, or penalty for a "once" penalty
	itemScholarship       = "scholarship:"          // scholarship:<awardId>
	itemScholarshipRevert = "scholarship_reversal:" // scholarship_reversal:<awardId>
)

type Line struct {
	Item    string
	Amount  money.XAF
	Kind    LineKind
	Label   string     // a discount's scheme name; empty: the label comes from fee.item.<item>
	Seq     int        // a penalty's instalment
	RefID   *uuid.UUID // a discount's or reversal's award
	AddedAt *time.Time // nil: on the invoice from its issue
}

type Instalment struct {
	Seq                int
	Amount             money.XAF // its share of the net amount at issue
	DueOn              time.Time // civil date, midnight UTC
	BlocksRegistration bool      // BR-FIN-001: going overdue on it puts the student on a fee hold
	OverdueAt          *time.Time
}

// Allocation sources.
const (
	SourcePayment = "payment"
	SourceCredit  = "credit" // PaymentID is then the student_credits entry
)

type Allocation struct {
	PaymentID uuid.UUID
	Seq       int
	Amount    money.XAF
	At        time.Time
	Source    string
}

type AppliedWaiver struct {
	ID      uuid.UUID
	Sponsor string
	Amount  money.XAF
	Lines   []string
}

// Invoice is the aggregate root. Lines are a snapshot of the fee structure at issue time, and
// so are Rules (penalty and fee-hold settings).
type Invoice struct {
	ID          uuid.UUID
	StudentID   uuid.UUID
	YearID      uuid.UUID
	StructureID uuid.UUID
	Status      InvoiceStatus
	Lines       []Line
	Instalments []Instalment
	Waivers     []AppliedWaiver
	Allocations []Allocation
	Rules       StructureRules
	Credited    money.XAF // paid beyond the net amount after a later discount or waiver, moved to credit
	IssuedAt    time.Time
	Version     int // bumped by every change and every event published about it (the outbox sequence)

	storedVersion int // the version in the database, for the optimistic lock
}

var (
	ErrNoInvoice       = apperr.NotFound("fee.no_invoice")
	ErrNothingToPay    = apperr.Conflict("fee.nothing_to_pay")
	ErrInvoiceExists   = apperr.Conflict("fee.invoice_exists")
	ErrNoStructure     = apperr.Conflict("fee.no_structure")
	ErrStructureNotPub = apperr.Conflict("fee.structure_not_published")
)

// PlannedDiscount is an approved award to take off an invoice at issue.
type PlannedDiscount struct {
	AwardID uuid.UUID
	Scheme  Scheme
}

// IssueInvoice is a new invoice from a published structure (LLD M17 §10.1): its items as charge
// lines, a discount line for each approved award, instalments split from the net amount by the
// structure's percentages, and its penalty and hold settings. It returns each award's discount.
func IssueInvoice(id, studentID uuid.UUID, s Structure, discounts []PlannedDiscount, now time.Time) (*Invoice, map[uuid.UUID]money.XAF, error) {
	if s.Status != StructurePublished {
		return nil, nil, ErrStructureNotPub
	}
	inv := &Invoice{ID: id, StudentID: studentID, YearID: s.YearID, StructureID: s.ID, Status: InvoiceIssued,
		Rules: s.Rules.clone(), IssuedAt: now, Version: 1}
	for _, it := range s.Items {
		inv.Lines = append(inv.Lines, Line{Item: it.Code, Amount: it.Amount, Kind: LineCharge})
	}
	given := map[uuid.UUID]money.XAF{}
	for _, d := range discounts {
		a := d.Scheme.Discount(inv.DiscountBase(d.Scheme.Items))
		given[d.AwardID] = a
		if a <= 0 {
			continue
		}
		ref := d.AwardID
		inv.Lines = append(inv.Lines, Line{Item: discountItem(d.AwardID), Amount: -a, Kind: LineDiscount, Label: d.Scheme.Name, RefID: &ref})
	}
	net := max(inv.Total(), 0)
	for _, x := range splitAmounts(net, s.Instalments) {
		inv.Instalments = append(inv.Instalments, Instalment{Seq: x.Seq, Amount: x.Amount, DueOn: x.DueOn, BlocksRegistration: x.BlocksRegistration})
	}
	inv.refreshStatus()
	return inv, given, nil
}

func (i *Invoice) Total() money.XAF {
	var t money.XAF
	for _, l := range i.Lines {
		t = t.Add(l.Amount)
	}
	return t
}

// Charges is the sum of the structure's items; Discounts the net of scholarship lines (≤ 0);
// Penalties the late penalties.
func (i *Invoice) sumKind(k ...LineKind) money.XAF {
	var t money.XAF
	for _, l := range i.Lines {
		if slices.Contains(k, l.Kind) {
			t = t.Add(l.Amount)
		}
	}
	return t
}

func (i *Invoice) Charges() money.XAF   { return i.sumKind(LineCharge) }
func (i *Invoice) Discounts() money.XAF { return i.sumKind(LineDiscount, LineReversal) }
func (i *Invoice) Penalties() money.XAF { return i.sumKind(LinePenalty) }

// Paid is every allocation, from payments and from credit.
func (i *Invoice) Paid() money.XAF {
	var p money.XAF
	for _, a := range i.Allocations {
		p = p.Add(a.Amount)
	}
	return p
}

func (i *Invoice) Waived() money.XAF {
	var w money.XAF
	for _, x := range i.Waivers {
		w = w.Add(x.Amount)
	}
	return w
}

// netPaid is what stays applied once money moved to credit is taken out.
func (i *Invoice) netPaid() money.XAF { return i.Paid().Sub(i.Credited) }

// Balance = Σ lines − Σ waivers − (Σ allocations − credited), never below zero.
func (i *Invoice) Balance() money.XAF { return max(i.Total().Sub(i.Waived()).Sub(i.netPaid()), 0) }

// Excess is what has been paid beyond what is owed now (a discount or waiver came after the
// payment). It belongs on the student's credit: see TakeExcess.
func (i *Invoice) Excess() money.XAF { return max(i.netPaid().Sub(i.Total().Sub(i.Waived())), 0) }

// TakeExcess moves the excess to credit and returns it.
func (i *Invoice) TakeExcess() money.XAF {
	x := i.Excess()
	if x > 0 {
		i.Credited += x
		i.refreshStatus()
		i.Version++
	}
	return x
}

func (i *Invoice) InstalmentPaid(seq int) money.XAF {
	var p money.XAF
	for _, a := range i.Allocations {
		if a.Seq == seq {
			p = p.Add(a.Amount)
		}
	}
	return p
}

// charge is an instalment's share plus the penalties added for it.
func (i *Invoice) charge(in Instalment) money.XAF {
	c := in.Amount
	for _, l := range i.Lines {
		if l.Kind == LinePenalty && l.Seq == in.Seq {
			c = c.Add(l.Amount)
		}
	}
	return c
}

// remainings is what is left on each instalment. Reductions after issue (discounts, waivers)
// work like a payment, oldest instalment first; a discount given back, or money moved to credit,
// is owed again on the last instalment.
func (i *Invoice) remainings() map[int]money.XAF {
	var shares money.XAF
	for _, in := range i.Instalments {
		shares = shares.Add(in.Amount)
	}
	pool := shares.Sub(i.Total().Sub(i.Penalties())).Add(i.Waived()).Sub(i.Credited)
	var extra money.XAF
	if pool < 0 {
		extra, pool = -pool, 0
	}
	out := make(map[int]money.XAF, len(i.Instalments))
	for n, in := range i.Instalments {
		owed := i.charge(in).Sub(i.InstalmentPaid(in.Seq))
		if n == len(i.Instalments)-1 {
			owed = owed.Add(extra)
		}
		owed = max(owed, 0)
		take := min(owed, pool)
		owed, pool = owed-take, pool-take
		out[in.Seq] = owed
	}
	return out
}

// InstalmentRemaining is what is left to pay on an instalment.
func (i *Invoice) InstalmentRemaining(seq int) money.XAF { return i.remainings()[seq] }

type InstalmentStatus string

const (
	InstalmentPaidStatus InstalmentStatus = "paid"
	InstalmentDue        InstalmentStatus = "due"
	InstalmentOverdue    InstalmentStatus = "overdue"
)

func (i *Invoice) InstalmentStatusOn(in Instalment, today time.Time) InstalmentStatus {
	switch {
	case i.InstalmentRemaining(in.Seq) == 0:
		return InstalmentPaidStatus
	case in.DueOn.Before(today):
		return InstalmentOverdue
	default:
		return InstalmentDue
	}
}

// NextInstalment is the first instalment (by seq) with something left to pay.
func (i *Invoice) NextInstalment() (Instalment, bool) {
	rem := i.remainings()
	for _, in := range i.Instalments {
		if rem[in.Seq] > 0 {
			return in, true
		}
	}
	return Instalment{}, false
}

// pastGrace: the instalment's due date plus the grace days is before today.
func (i *Invoice) pastGrace(in Instalment, today time.Time) bool {
	return in.DueOn.AddDate(0, 0, i.Rules.Holds.GraceDays).Before(today)
}

// OverdueAmount is what is left on instalments past their due date and grace days.
func (i *Invoice) OverdueAmount(today time.Time) money.XAF {
	rem := i.remainings()
	var t money.XAF
	for _, in := range i.Instalments {
		if i.pastGrace(in, today) {
			t = t.Add(rem[in.Seq])
		}
	}
	return t
}

// OverdueBlocking lists the instalments that put the student on a fee hold: they trigger holds
// (BR-FIN-001), are past due plus the grace days and not fully paid, and the invoice's overdue
// amount is at least the ignore-below threshold. Never nil.
func (i *Invoice) OverdueBlocking(today time.Time) []int {
	seqs := []int{}
	if i.OverdueAmount(today) == 0 || i.OverdueAmount(today) < i.Rules.Holds.IgnoreBelow {
		return seqs
	}
	rem := i.remainings()
	for _, in := range i.Instalments {
		if in.BlocksRegistration && i.pastGrace(in, today) && rem[in.Seq] > 0 {
			seqs = append(seqs, in.Seq)
		}
	}
	return seqs
}

// NewlyOverdue are the blocking overdue instalments not yet announced. MarkOverdue records it.
func (i *Invoice) NewlyOverdue(today time.Time) []Instalment {
	var out []Instalment
	for _, seq := range i.OverdueBlocking(today) {
		for _, in := range i.Instalments {
			if in.Seq == seq && in.OverdueAt == nil {
				out = append(out, in)
			}
		}
	}
	return out
}

func (i *Invoice) MarkOverdue(seq int, now time.Time) {
	for n := range i.Instalments {
		if i.Instalments[n].Seq == seq {
			i.Instalments[n].OverdueAt = &now
		}
	}
}

// HasAllocation reports whether this payment has already been applied.
func (i *Invoice) HasAllocation(paymentID uuid.UUID) bool {
	for _, a := range i.Allocations {
		if a.PaymentID == paymentID {
			return true
		}
	}
	return false
}

// Allocate applies a confirmed payment: first to the instalment it was for, then oldest first,
// never beyond the balance. It returns the new allocations and what was left over, which goes
// to the student's credit (LLD M17 §10). Applying the same payment twice does nothing.
func (i *Invoice) Allocate(paymentID uuid.UUID, target *int, amount money.XAF, now time.Time) ([]Allocation, money.XAF) {
	return i.allocate(paymentID, SourcePayment, target, amount, now)
}

// AllocateCredit applies the student's credit (entry is the ledger row it comes from).
func (i *Invoice) AllocateCredit(entry uuid.UUID, amount money.XAF, now time.Time) ([]Allocation, money.XAF) {
	return i.allocate(entry, SourceCredit, nil, amount, now)
}

func (i *Invoice) allocate(paymentID uuid.UUID, source string, target *int, amount money.XAF, now time.Time) ([]Allocation, money.XAF) {
	if i.HasAllocation(paymentID) {
		return nil, 0
	}
	var added []Allocation
	remaining := amount
	for _, seq := range i.allocationOrder(target) {
		take := min(i.InstalmentRemaining(seq), i.Balance(), remaining)
		if take <= 0 {
			continue
		}
		a := Allocation{PaymentID: paymentID, Seq: seq, Amount: take, At: now, Source: source}
		i.Allocations, added = append(i.Allocations, a), append(added, a)
		remaining -= take
	}
	i.refreshStatus()
	i.Version++
	return added, remaining
}

func (i *Invoice) allocationOrder(target *int) []int {
	order := make([]int, 0, len(i.Instalments))
	if target != nil {
		order = append(order, *target)
	}
	for _, in := range i.Instalments {
		if target == nil || in.Seq != *target {
			order = append(order, in.Seq)
		}
	}
	return order
}

// ---------- penalties ----------

func penaltyItem(seq int, mode PenaltyMode) string {
	if mode == PenaltyOnce {
		return itemPenalty
	}
	return itemPenalty + ":" + strconv.Itoa(seq)
}

func (i *Invoice) hasItem(item string) bool {
	return slices.ContainsFunc(i.Lines, func(l Line) bool { return l.Item == item })
}

// AddPenalties adds the late-payment penalties due today: once per instalment that is
// AfterDays days late and still unpaid (or once in all), never past the cap. It returns the
// lines added.
func (i *Invoice) AddPenalties(today, now time.Time) []Line {
	p := i.Rules.Penalty
	if p == nil {
		return nil
	}
	var added []Line
	for _, in := range i.Instalments {
		if !in.DueOn.AddDate(0, 0, p.AfterDays).Before(today) {
			continue
		}
		item := penaltyItem(in.Seq, p.Mode)
		rem := i.InstalmentRemaining(in.Seq)
		if i.hasItem(item) || rem == 0 {
			continue
		}
		a := p.Calc(rem, i.Penalties())
		if a <= 0 {
			continue
		}
		at := now
		l := Line{Item: item, Amount: a, Kind: LinePenalty, Seq: in.Seq, AddedAt: &at}
		i.Lines, added = append(i.Lines, l), append(added, l)
	}
	if len(added) > 0 {
		i.refreshStatus()
		i.Version++
	}
	return added
}

// ---------- scholarship discounts ----------

// DiscountBase is what a scholarship covering these items can still take off: the charge lines
// for them (and the penalties, when "penalty" is covered), less the discounts already given.
func (i *Invoice) DiscountBase(items []string) money.XAF {
	var base money.XAF
	for _, l := range i.Lines {
		if (l.Kind == LineCharge && slices.Contains(items, l.Item)) || (l.Kind == LinePenalty && slices.Contains(items, itemPenalty)) {
			base = base.Add(l.Amount)
		}
	}
	return max(base.Add(i.Discounts()), 0)
}

func discountItem(award uuid.UUID) string { return itemScholarship + award.String() }

// AddDiscount takes an approved award's amount off the invoice. Adding it twice does nothing.
func (i *Invoice) AddDiscount(award uuid.UUID, label string, amount money.XAF, now time.Time) (Line, bool) {
	item := discountItem(award)
	if amount <= 0 || i.hasItem(item) {
		return Line{}, false
	}
	at, ref := now, award
	l := Line{Item: item, Amount: -amount, Kind: LineDiscount, Label: label, RefID: &ref, AddedAt: &at}
	i.Lines = append(i.Lines, l)
	i.refreshStatus()
	i.Version++
	return l, true
}

// ReverseDiscount gives back a revoked award's discount, once.
func (i *Invoice) ReverseDiscount(award uuid.UUID, label string, now time.Time) (Line, bool) {
	item := itemScholarshipRevert + award.String()
	if i.hasItem(item) {
		return Line{}, false
	}
	for _, d := range i.Lines {
		if d.Item == discountItem(award) {
			at, ref := now, award
			l := Line{Item: item, Amount: -d.Amount, Kind: LineReversal, Label: label, RefID: &ref, AddedAt: &at}
			i.Lines = append(i.Lines, l)
			i.refreshStatus()
			i.Version++
			return l, true
		}
	}
	return Line{}, false
}

// ---------- waivers ----------

// coveredBy: a line a waiver covering these items applies to ("penalty" covers every penalty).
func coveredBy(l Line, items []string) bool {
	if l.Kind == LinePenalty {
		return slices.Contains(items, itemPenalty)
	}
	return l.Kind == LineCharge && slices.Contains(items, l.Item)
}

// CoveredAmount is the total of the lines these items cover.
func (i *Invoice) CoveredAmount(items []string) money.XAF {
	var t money.XAF
	for _, l := range i.Lines {
		if coveredBy(l, items) {
			t = t.Add(l.Amount)
		}
	}
	return t
}

// WaiverLimit is the most a waiver on these lines can be: what they still owe once the
// approved waivers on any of them are taken off, and never more than the balance.
func (i *Invoice) WaiverLimit(items []string) money.XAF {
	limit := i.CoveredAmount(items)
	for _, w := range i.Waivers {
		if slices.ContainsFunc(w.Lines, func(x string) bool { return slices.Contains(items, x) }) {
			limit = limit.Sub(w.Amount)
		}
	}
	return max(min(limit, i.Balance()), 0)
}

// ApplyWaiver takes an approved waiver off the invoice.
func (i *Invoice) ApplyWaiver(w AppliedWaiver) error {
	if w.Amount <= 0 || w.Amount > i.WaiverLimit(w.Lines) {
		return ErrWaiverExceeds
	}
	i.Waivers = append(i.Waivers, w)
	i.refreshStatus()
	i.Version++
	return nil
}

func (i *Invoice) refreshStatus() {
	switch {
	case i.Balance() == 0 && i.netPaid() <= 0:
		i.Status = InvoiceWaived
	case i.Balance() == 0:
		i.Status = InvoicePaid
	case i.netPaid() > 0:
		i.Status = InvoicePartiallyPaid
	default:
		i.Status = InvoiceIssued
	}
}

// PenaltySeq reads the instalment of a penalty item code (penalty:<seq>); 0 if none.
func PenaltySeq(item string) int {
	_, s, ok := strings.Cut(item, ":")
	if !ok || !strings.HasPrefix(item, itemPenalty) {
		return 0
	}
	n, _ := strconv.Atoi(s)
	return n
}

// splitAmounts turns percentages into whole francs of total. Each is rounded down and, when they
// total 100 %, the last takes what is left, so the amounts always add up to the total.
func splitAmounts(total money.XAF, instalments []StructureInstalment) []SampleInstalment {
	t, sum := int64(total), 0
	out := make([]SampleInstalment, 0, len(instalments))
	var given int64
	for _, in := range instalments {
		a := t / fullPercent * int64(in.BasisPoints)
		a += t % fullPercent * int64(in.BasisPoints) / fullPercent
		given += a
		sum += in.BasisPoints
		out = append(out, SampleInstalment{Seq: in.Seq, Amount: money.XAF(a), DueOn: in.DueOn, BlocksRegistration: in.BlocksRegistration})
	}
	if sum == fullPercent && len(out) > 0 {
		out[len(out)-1].Amount += money.XAF(t - given)
	}
	return out
}
