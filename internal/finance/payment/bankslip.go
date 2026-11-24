package payment

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

type SlipStatus string

const (
	SlipPending   SlipStatus = "pending"
	SlipConfirmed SlipStatus = "confirmed_by_cashier"
	SlipApproved  SlipStatus = "approved"
	SlipRejected  SlipStatus = "rejected"
)

var (
	ErrSlipNotFound = apperr.NotFound("bankslip.not_found")
	ErrDuplicateRef = apperr.Conflict("bankslip.duplicate_reference")
	ErrSlipStatus   = apperr.Conflict("bankslip.wrong_status")
	ErrSlipFile     = apperr.Invalid("bankslip.file_missing", nil)
	ErrLineNotFound = apperr.NotFound("statement.line_not_found")
	ErrLineResolved = apperr.Conflict("statement.line_resolved")
	bankCodePattern = regexp.MustCompile(`^[A-Z0-9_]{2,20}$`)
)

// matchWindow: a statement date this close to the date on a slip counts as the same payment.
const matchWindow = 3 * 24 * time.Hour

// SlipInput is what a student types from a bank slip (S-08).
type SlipInput struct {
	BankCode, Branch, Reference string
	Amount                      money.XAF
	PaidOn                      time.Time
	FileKey                     string
}

func (in *SlipInput) normalize(today time.Time) error {
	in.BankCode, in.Branch = strings.ToUpper(strings.TrimSpace(in.BankCode)), strings.TrimSpace(in.Branch)
	in.Reference = strings.ToUpper(strings.TrimSpace(in.Reference))
	switch {
	case !bankCodePattern.MatchString(in.BankCode):
		return invalid("bankCode", "2 to 20 letters, digits or _")
	case len(in.Reference) < 3 || len(in.Reference) > 64:
		return invalid("reference", "3 to 64 characters")
	case in.Amount <= 0:
		return invalid("amount", "more than 0")
	case in.PaidOn.After(today):
		return invalid("paidOn", "today or earlier")
	}
	return nil
}

// BankSlip: pending → confirmed by a cashier → approved by the Bursar, or rejected. Approval
// creates one confirmed Payment (ADR-007).
type BankSlip struct {
	ID               uuid.UUID
	StudentID        uuid.UUID
	InvoiceID        uuid.UUID
	BankCode, Branch string
	Reference        string
	Amount           money.XAF
	ConfirmedAmount  *money.XAF
	PaidOn           time.Time
	FileKey          *string
	Status           SlipStatus
	SubmittedBy      uuid.UUID
	ConfirmedBy      *uuid.UUID
	ConfirmedAt      *time.Time
	StatementRef     *string
	ApprovedBy       *uuid.UUID
	ApprovedAt       *time.Time
	RejectReason     *string
	PaymentID        *uuid.UUID
	Version          int
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Resubmit corrects a rejected slip and puts it back in the queue.
func (b *BankSlip) Resubmit(in SlipInput, now time.Time) error {
	if b.Status != SlipRejected {
		return ErrSlipStatus
	}
	b.BankCode, b.Branch, b.Reference, b.Amount, b.PaidOn = in.BankCode, in.Branch, in.Reference, in.Amount, in.PaidOn
	key := in.FileKey
	b.FileKey, b.Status, b.RejectReason = &key, SlipPending, nil
	b.ConfirmedBy, b.ConfirmedAt, b.StatementRef, b.ConfirmedAmount = nil, nil, nil, nil
	b.touch(now)
	return nil
}

// Confirm: a cashier found it on the statement. The statement's amount is the one that counts.
func (b *BankSlip) Confirm(by uuid.UUID, statementRef string, amount money.XAF, now time.Time) error {
	if b.Status != SlipPending {
		return ErrSlipStatus
	}
	if amount <= 0 {
		amount = b.Amount
	}
	b.Status, b.ConfirmedBy, b.ConfirmedAt, b.StatementRef, b.ConfirmedAmount = SlipConfirmed, &by, &now, &statementRef, &amount
	b.touch(now)
	return nil
}

// Reject sends a slip back to the student with a reason.
func (b *BankSlip) Reject(reason string, now time.Time) error {
	if b.Status != SlipPending && b.Status != SlipConfirmed {
		return ErrSlipStatus
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return invalid("reason", "required")
	}
	b.Status, b.RejectReason = SlipRejected, &reason
	b.ConfirmedBy, b.ConfirmedAt, b.StatementRef, b.ConfirmedAmount = nil, nil, nil, nil
	b.touch(now)
	return nil
}

// Approve: the Bursar signs off. Whoever confirmed it can't approve it (BR-ACCESS-003).
func (b *BankSlip) Approve(by, paymentID uuid.UUID, now time.Time) error {
	if b.Status != SlipConfirmed {
		return ErrSlipStatus
	}
	if b.ConfirmedBy != nil && *b.ConfirmedBy == by {
		return ErrSameUser
	}
	b.Status, b.ApprovedBy, b.ApprovedAt, b.PaymentID = SlipApproved, &by, &now, &paymentID
	b.touch(now)
	return nil
}

func (b *BankSlip) touch(now time.Time) { b.Version, b.UpdatedAt = b.Version+1, now }

// PaidAmount is what the approved payment will be for.
func (b BankSlip) PaidAmount() money.XAF {
	if b.ConfirmedAmount != nil {
		return *b.ConfirmedAmount
	}
	return b.Amount
}

// StudentState is the one simple state a student sees (S-08).
func (b BankSlip) StudentState() string {
	switch b.Status {
	case SlipApproved:
		return "confirmed"
	case SlipRejected:
		return "rejected"
	}
	return "pending"
}

// ---------- bank statement lines (A-10) ----------

type LineStatus string

const (
	LineUnmatched LineStatus = "unmatched"
	LineMatched   LineStatus = "matched"
	LineExternal  LineStatus = "external"
	LineRefund    LineStatus = "refund_requested"
)

// StatementLine is one credit on the bank statement.
type StatementLine struct {
	ID         uuid.UUID
	BankCode   string
	Reference  string
	Amount     money.XAF
	PaidOn     time.Time
	Status     LineStatus
	SlipID     *uuid.UUID
	Note       string
	ImportedBy uuid.UUID
	ResolvedBy *uuid.UUID
	ImportedAt time.Time
	ResolvedAt *time.Time
	Version    int
}

// Matches: same amount, dates within the window. The reference was already looked up.
func (l StatementLine) Matches(b BankSlip) bool {
	gap := l.PaidOn.Sub(b.PaidOn)
	if gap < 0 {
		gap = -gap
	}
	return l.Amount == b.Amount && gap <= matchWindow
}

// Resolve closes an unmatched line.
func (l *StatementLine) Resolve(status LineStatus, slip *uuid.UUID, note string, by uuid.UUID, now time.Time) error {
	if l.Status != LineUnmatched {
		return ErrLineResolved
	}
	l.Status, l.SlipID, l.Note, l.ResolvedBy, l.ResolvedAt = status, slip, note, &by, &now
	l.Version++
	return nil
}
