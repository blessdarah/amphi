package fee

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

// A one-off waiver (LLD M17 §1, §10.1): bursary staff request it on an invoice, for some of its
// lines, as an amount or a percentage of those lines, with a sponsor and a reason. The Bursar
// approves or rejects it; whoever requested it can't decide it (BR-ACCESS-021, proposed). It can
// never take off more than the covered lines still owe.

type WaiverStatus string

const (
	WaiverRequested WaiverStatus = "requested"
	WaiverApproved  WaiverStatus = "approved"
	WaiverRejected  WaiverStatus = "rejected"
)

var (
	ErrWaiverNotFound = apperr.NotFound("waiver.not_found")
	ErrWaiverSameUser = apperr.Conflict("waiver.same_user")
	ErrWaiverExceeds  = apperr.Conflict("waiver.exceeds_balance")
	ErrWaiverDecided  = apperr.Conflict("waiver.decided")
	ErrWaiverStale    = apperr.Conflict(apperr.CodeConflict)
)

type Waiver struct {
	ID           uuid.UUID
	InvoiceID    uuid.UUID
	StudentID    uuid.UUID
	Lines        []string // item codes; "penalty" covers every penalty line
	PercentBP    int      // when given as a percentage of the lines; 0: a fixed amount
	Amount       money.XAF
	Sponsor      string
	Reason       string
	Status       WaiverStatus
	RequestedBy  uuid.UUID
	RequestedAt  time.Time
	DecidedBy    *uuid.UUID
	DecidedAt    *time.Time
	RejectReason string
	Version      int
}

// WaiverInput is a waiver request: Amount, or PercentBP of the covered lines.
type WaiverInput struct {
	InvoiceID uuid.UUID
	Lines     []string
	Amount    money.XAF
	PercentBP int
	Sponsor   string
	Reason    string
}

func invalidWaiver(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func text(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, s != "" && utf8.RuneCountInString(s) <= max
}

// NewWaiver checks a request against the invoice as it is now.
func NewWaiver(id uuid.UUID, inv *Invoice, in WaiverInput, by uuid.UUID, now time.Time) (Waiver, error) {
	sponsor, ok := text(in.Sponsor, 120)
	if !ok {
		return Waiver{}, invalidWaiver("sponsor", "1 to 120 characters")
	}
	reason, ok := text(in.Reason, 500)
	if !ok {
		return Waiver{}, invalidWaiver("reason", "1 to 500 characters")
	}
	if len(in.Lines) == 0 {
		return Waiver{}, invalidWaiver("lines", "at least one line of the invoice")
	}
	lines := []string{}
	for _, l := range in.Lines {
		if l != itemPenalty && !slices.Contains(ItemCodes, l) {
			return Waiver{}, invalidWaiver("lines", "fee items or penalty")
		}
		if !slices.Contains(lines, l) {
			lines = append(lines, l)
		}
	}
	covered := inv.CoveredAmount(lines)
	if covered <= 0 {
		return Waiver{}, invalidWaiver("lines", "at least one line of the invoice")
	}
	amount := in.Amount
	switch {
	case in.PercentBP != 0 && in.Amount != 0:
		return Waiver{}, invalidWaiver("amount", "an amount or a percentage, not both")
	case in.PercentBP < 0 || in.PercentBP > fullPercent:
		return Waiver{}, invalidWaiver("percent", "more than 0, at most 100")
	case in.PercentBP > 0:
		amount = money.XAF(int64(covered) * int64(in.PercentBP) / fullPercent)
	}
	if amount <= 0 {
		return Waiver{}, invalidWaiver("amount", "more than 0")
	}
	if amount > inv.WaiverLimit(lines) {
		return Waiver{}, exceeds(inv.WaiverLimit(lines))
	}
	return Waiver{ID: id, InvoiceID: inv.ID, StudentID: inv.StudentID, Lines: lines, PercentBP: in.PercentBP, Amount: amount,
		Sponsor: sponsor, Reason: reason, Status: WaiverRequested, RequestedBy: by, RequestedAt: now, Version: 1}, nil
}

// Approve applies the waiver to the invoice (checked again: the invoice may have changed).
func (w *Waiver) Approve(inv *Invoice, by uuid.UUID, now time.Time) error {
	if w.Status != WaiverRequested {
		return ErrWaiverDecided
	}
	if by == w.RequestedBy {
		return ErrWaiverSameUser
	}
	if err := inv.ApplyWaiver(AppliedWaiver{ID: w.ID, Sponsor: w.Sponsor, Amount: w.Amount, Lines: w.Lines}); err != nil {
		return err
	}
	w.Status, w.DecidedBy, w.DecidedAt, w.Version = WaiverApproved, &by, &now, w.Version+1
	return nil
}

// Reject closes the request with a reason.
func (w *Waiver) Reject(reason string, by uuid.UUID, now time.Time) error {
	if w.Status != WaiverRequested {
		return ErrWaiverDecided
	}
	if by == w.RequestedBy {
		return ErrWaiverSameUser
	}
	r, ok := text(reason, 500)
	if !ok {
		return invalidWaiver("reason", "1 to 500 characters")
	}
	w.Status, w.DecidedBy, w.DecidedAt, w.RejectReason, w.Version = WaiverRejected, &by, &now, r, w.Version+1
	return nil
}

// exceeds is waiver.exceeds_balance with the most the waiver could be.
func exceeds(limit money.XAF) error {
	return &apperr.Error{Code: "waiver.exceeds_balance", Status: 409, Params: map[string]any{"limit": int64(limit)}}
}
