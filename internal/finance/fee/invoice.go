// Package fee is M17 Fees & billing (LLD M17 Fees and Holds). It owns what is owed.
package fee

import (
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

type Line struct {
	Item   string
	Amount money.XAF
}

type Instalment struct {
	Seq                int
	Amount             money.XAF
	DueOn              time.Time // civil date, midnight UTC
	BlocksRegistration bool
}

type Allocation struct {
	PaymentID uuid.UUID
	Seq       int
	Amount    money.XAF
	At        time.Time
}

type AppliedWaiver struct {
	ID      uuid.UUID
	Sponsor string
	Amount  money.XAF
}

// Invoice is the aggregate root. Lines are a snapshot of the fee structure at issue time.
// TODO(M17): ApplyWaiver, IssueForEnrolment (write side).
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
	Version     int
}

var (
	ErrNoInvoice    = apperr.NotFound("fee.no_invoice")
	ErrNothingToPay = apperr.Conflict("fee.nothing_to_pay")
)

func (i *Invoice) Total() money.XAF {
	var t money.XAF
	for _, l := range i.Lines {
		t = t.Add(l.Amount)
	}
	return t
}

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

// Balance = Σ lines − Σ waivers − Σ allocations, never below zero (overpayment is credit, open point).
func (i *Invoice) Balance() money.XAF { return max(i.Total().Sub(i.Waived()).Sub(i.Paid()), 0) }

func (i *Invoice) InstalmentPaid(seq int) money.XAF {
	var p money.XAF
	for _, a := range i.Allocations {
		if a.Seq == seq {
			p = p.Add(a.Amount)
		}
	}
	return p
}

// InstalmentRemaining ignores waivers: how a waiver spreads over instalments is still open (LLD M17).
func (i *Invoice) InstalmentRemaining(seq int) money.XAF {
	for _, in := range i.Instalments {
		if in.Seq == seq {
			return max(in.Amount.Sub(i.InstalmentPaid(seq)), 0)
		}
	}
	return 0
}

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
	for _, in := range i.Instalments {
		if i.InstalmentRemaining(in.Seq) > 0 {
			return in, true
		}
	}
	return Instalment{}, false
}

// OverdueBlocking lists instalments that block registration, are past due and not fully paid.
func (i *Invoice) OverdueBlocking(today time.Time) []int {
	var seqs []int
	for _, in := range i.Instalments {
		if in.BlocksRegistration && in.DueOn.Before(today) && i.InstalmentRemaining(in.Seq) > 0 {
			seqs = append(seqs, in.Seq)
		}
	}
	return seqs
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
// never beyond the balance. It returns the new allocations and what was left over. The excess
// stays visible as the payment's unallocated part: credit or refund is still an open question
// (LLD M17). Applying the same payment twice does nothing.
func (i *Invoice) Allocate(paymentID uuid.UUID, target *int, amount money.XAF, now time.Time) ([]Allocation, money.XAF) {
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
		a := Allocation{PaymentID: paymentID, Seq: seq, Amount: take, At: now}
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

func (i *Invoice) refreshStatus() {
	switch {
	case i.Balance() == 0 && i.Paid() == 0 && i.Waived() > 0:
		i.Status = InvoiceWaived
	case i.Balance() == 0:
		i.Status = InvoicePaid
	case i.Paid() > 0:
		i.Status = InvoicePartiallyPaid
	default:
		i.Status = InvoiceIssued
	}
}
