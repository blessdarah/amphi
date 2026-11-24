// Package payment is M18 Payments (LLD M18 Payments, ADR-007).
package payment

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

type Status string

const (
	StatusInitiated Status = "initiated"
	StatusPending   Status = "pending"
	StatusConfirmed Status = "confirmed"
	StatusFailed    Status = "failed"
)

type Channel string

const (
	ChannelMTN      Channel = "mtn_momo"
	ChannelOrange   Channel = "orange_money"
	ChannelBankSlip Channel = "bank_slip"
)

// Failure codes a payment can end with.
const (
	FailureTimeout     = "timeout"
	FailureDeclined    = "declined"
	FailureUnavailable = "provider_unavailable"
)

// PendingTimeout is how long a mobile-money payment may wait for an answer (open question in
// ADR-007; this is the longer of the LLD's two options).
const PendingTimeout = 30 * time.Minute

var (
	ErrNotFound          = apperr.NotFound("payment.not_found")
	ErrInvalidTransition = apperr.Conflict("payment.invalid_transition")
	ErrRefMismatch       = apperr.Conflict("payment.provider_ref_mismatch")
	ErrAmountMismatch    = apperr.Conflict("payment.amount_mismatch")
	ErrSameUser          = apperr.Conflict("payment.same_user")
	ErrStale             = apperr.Conflict(apperr.CodeConflict)
	ErrKeyReused         = &apperr.Error{Code: apperr.CodeIdempotencyReused, Status: 422}
	ErrPendingExists     = errors.New("payment: a pending payment exists for this instalment")
)

// Payment is the aggregate root: initiated → pending → confirmed | failed.
type Payment struct {
	ID            uuid.UUID
	StudentID     uuid.UUID
	InvoiceID     uuid.UUID
	InstalmentSeq *int
	Amount        money.XAF
	Channel       Channel
	PayerMSISDN   string
	Status        Status
	Provider      string
	ProviderRef   *string
	FailureCode   *string
	InitiatedBy   uuid.UUID
	ConfirmedAt   *time.Time
	CheckCount    int
	NextCheckAt   *time.Time
	Version       int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Open: still waiting for the provider.
func (p Payment) Open() bool { return p.Status == StatusInitiated || p.Status == StatusPending }

// MarkPending records that the provider accepted the request. A callback may have got here
// first, so a payment that has already moved on stays as it is.
func (p *Payment) MarkPending(providerRef string, now time.Time) bool {
	if p.Status != StatusInitiated {
		return false
	}
	p.Status, p.ProviderRef = StatusPending, &providerRef
	p.touch(now)
	return true
}

// Confirm is idempotent: a duplicate callback changes nothing. A payment that timed out on our
// side can still be confirmed, because the provider's success means the money has moved.
func (p *Payment) Confirm(providerRef string, amount money.XAF, now time.Time) (bool, error) {
	switch {
	case p.Status == StatusConfirmed:
		return false, nil
	case p.Status == StatusFailed && (p.FailureCode == nil || *p.FailureCode != FailureTimeout):
		return false, ErrInvalidTransition
	}
	if p.ProviderRef != nil && providerRef != "" && *p.ProviderRef != providerRef {
		return false, ErrRefMismatch
	}
	if amount != 0 && amount != p.Amount {
		return false, ErrAmountMismatch
	}
	if p.ProviderRef == nil && providerRef != "" {
		p.ProviderRef = &providerRef
	}
	p.Status, p.ConfirmedAt, p.FailureCode, p.NextCheckAt = StatusConfirmed, &now, nil, nil
	p.touch(now)
	return true, nil
}

// Fail ends the payment. Idempotent, and a confirmed payment never fails.
func (p *Payment) Fail(code string, now time.Time) (bool, error) {
	switch p.Status {
	case StatusFailed:
		return false, nil
	case StatusConfirmed:
		return false, ErrInvalidTransition
	}
	p.Status, p.FailureCode, p.NextCheckAt = StatusFailed, &code, nil
	p.touch(now)
	return true, nil
}

func (p *Payment) touch(now time.Time) { p.Version, p.UpdatedAt = p.Version+1, now }

// checkBackoff is the wait before each status check: 1, 2, 5, 10, then every 30 minutes.
func checkBackoff(n int) time.Duration {
	steps := []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}
	if n < len(steps) {
		return steps[n]
	}
	return 30 * time.Minute
}

// ScheduleCheck sets when the status job next asks the provider. It isn't a state change.
func (p *Payment) ScheduleCheck(now time.Time) {
	next := now.Add(checkBackoff(p.CheckCount))
	p.CheckCount++
	p.NextCheckAt = &next
	p.touch(now)
}

// NormalizeMSISDN turns a Cameroon mobile number into 237 + 9 digits.
func NormalizeMSISDN(raw string) (string, error) {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '+' || r == '.':
		default:
			return "", invalid("payerMsisdn", "a Cameroon mobile number")
		}
	}
	n := strings.TrimPrefix(b.String(), "00")
	if len(n) == 12 && strings.HasPrefix(n, "237") {
		n = n[3:]
	}
	if len(n) != 9 || n[0] != '6' {
		return "", invalid("payerMsisdn", "a Cameroon mobile number")
	}
	return "237" + n, nil
}

// DetectChannel reads the network from a normalized number's prefix. Numbers move between
// networks, so the payer can always choose; false means the prefix isn't known.
func DetectChannel(msisdn string) (Channel, bool) {
	if len(msisdn) != 12 {
		return "", false
	}
	n := msisdn[3:]
	switch {
	case strings.HasPrefix(n, "67"), n >= "650" && n < "655", n >= "680" && n < "684":
		return ChannelMTN, true
	case strings.HasPrefix(n, "69"), n >= "655" && n < "660":
		return ChannelOrange, true
	}
	return "", false
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"payment.not_found", "payment.invalid_transition", "payment.provider_ref_mismatch",
	"payment.amount_mismatch", "payment.same_user", "payment.provider_unavailable", "fee.nothing_to_pay",
	"bankslip.not_found", "bankslip.duplicate_reference", "bankslip.wrong_status", "bankslip.file_missing",
	"statement.line_not_found", "statement.line_resolved", "receipt.not_found", "receipt.not_ready", "receipt.pdf.title", "receipt.pdf.number", "receipt.pdf.student",
	"receipt.pdf.matricule", "receipt.pdf.amount", "receipt.pdf.method", "receipt.pdf.date", "receipt.pdf.instalment",
	"receipt.pdf.balance", "receipt.pdf.verify", "receipt.pdf.bank"}
