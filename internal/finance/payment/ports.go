package payment

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
	"unisys/internal/tenancy"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists payments, slips, statement lines and receipts (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, p Payment) error // ErrPendingExists on a second open payment for an instalment
	Get(ctx context.Context, id uuid.UUID, lock bool) (Payment, error)
	PendingFor(ctx context.Context, invoiceID uuid.UUID, seq *int) (*Payment, error)
	ListForStudent(ctx context.Context, studentID uuid.UUID, limit int) ([]Payment, error)
	Update(ctx context.Context, p Payment, previous int) error // ErrStale unless still at previous
	LogCallback(ctx context.Context, cb Callback) error
	FindKey(ctx context.Context, key string) (*IdempotencyRecord, error)
	ClaimKey(ctx context.Context, key string, r IdempotencyRecord) (IdempotencyRecord, error)

	InsertSlip(ctx context.Context, b BankSlip) error // ErrDuplicateRef
	GetSlip(ctx context.Context, id uuid.UUID, lock bool) (BankSlip, error)
	SlipByReference(ctx context.Context, bank, reference string) (*BankSlip, error)
	ListSlips(ctx context.Context, status *SlipStatus, student *uuid.UUID, limit int) ([]BankSlip, error)
	UpdateSlip(ctx context.Context, b BankSlip, previous int) error // ErrDuplicateRef, ErrStale

	InsertLine(ctx context.Context, l StatementLine) (bool, error) // false: already imported
	GetLine(ctx context.Context, id uuid.UUID, lock bool) (StatementLine, error)
	LineByReference(ctx context.Context, bank, reference string) (*StatementLine, error)
	ListLines(ctx context.Context, status *LineStatus, limit int) ([]StatementLine, error)
	UpdateLine(ctx context.Context, l StatementLine, previous int) error

	// One page of a staff queue and how many rows its filter matches; facets count the
	// queue's rows by bank (and status, for slips) whatever the filter.
	PageSlips(ctx context.Context, f SlipQuery, student *uuid.UUID) ([]BankSlip, int, error)
	SlipFacets(ctx context.Context, statuses []SlipStatus) ([]SlipFacet, error)
	PageLines(ctx context.Context, f LineQuery) ([]StatementLine, int, error)
	LineBanks(ctx context.Context, status LineStatus) (map[string]int, error)

	NextReceiptValue(ctx context.Context, year int) (int64, error)
	InsertReceipt(ctx context.Context, r Receipt) (bool, error) // false: this payment already has one
	ReceiptForPayment(ctx context.Context, paymentID uuid.UUID) (*Receipt, error)
	GetReceipt(ctx context.Context, id uuid.UUID) (Receipt, error)
	ReceiptByCode(ctx context.Context, code string) (Receipt, error)
	ListReceipts(ctx context.Context, studentID uuid.UUID, limit int) ([]Receipt, error)

	Reconciliation(ctx context.Context, dayStart, dayEnd time.Time) (Reconciliation, error)
}

// Routes answers, before any tenant is known, which school a payment belongs to and which
// payments are due a status check (the narrow platform-role grant, migration 00022).
type Routes interface {
	TenantOf(ctx context.Context, paymentID uuid.UUID) (uuid.UUID, error) // ErrNotFound
	DueForCheck(ctx context.Context, now time.Time, limit int) ([]Route, error)
}

// Route is a payment and its school.
type Route struct{ PaymentID, TenantID uuid.UUID }

// TenantLoader loads a school by id.
type TenantLoader interface {
	ByID(ctx context.Context, id uuid.UUID) (tenancy.Tenant, error)
}

// IdempotencyRecord is what a client's Idempotency-Key stands for.
type IdempotencyRecord struct {
	UserID, PaymentID uuid.UUID
	Hash              []byte
}

// PayRequest asks the provider to collect. The description never carries a balance.
type PayRequest struct {
	PaymentID   uuid.UUID // our merchant reference
	Amount      money.XAF
	MSISDN      string
	Channel     Channel
	Description string
}

// Provider states.
const (
	ProviderPending    = "pending"
	ProviderSuccessful = "successful"
	ProviderFailed     = "failed"
)

// ProviderStatus is the provider's view of a payment.
type ProviderStatus struct {
	State       string
	FailureCode string
	ProviderRef string
	Amount      money.XAF // 0: not reported
}

// Callback is a verified provider notification.
type Callback struct {
	Provider    string
	PaymentID   uuid.UUID
	ProviderRef string
	State       string
	FailureCode string
	Amount      money.XAF
	Body        []byte
}

// Rejection: the provider refused the request, so no money can move.
type Rejection struct{ Code string }

func (r *Rejection) Error() string { return "payment gateway rejected: " + r.Code }

// Gateway is the aggregator covering MTN MoMo and Orange Money (ADR-007).
type Gateway interface {
	Name() string
	RequestToPay(ctx context.Context, r PayRequest) (providerRef string, err error) // *Rejection, or any error: outcome unknown
	Status(ctx context.Context, paymentID uuid.UUID) (ProviderStatus, error)
	VerifyCallback(signature, timestamp string, body []byte, now time.Time) (Callback, error)
}

// Payable is what can be paid now on one instalment.
type Payable struct {
	InvoiceID uuid.UUID
	Seq       int
	Amount    money.XAF
}

// Invoices reads what is owed (finance/fee).
type Invoices interface {
	PayableInstalment(ctx context.Context, studentID uuid.UUID, seq *int) (Payable, error)
	CurrentInvoice(ctx context.Context, studentID uuid.UUID) (uuid.UUID, error)
}

// Holder is what a receipt prints about a student.
type Holder struct{ Name, Matricule string }

// Students reads student records (lifecycle/student).
type Students interface {
	CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error)
	Holder(ctx context.Context, studentID uuid.UUID) (Holder, error)
	ByMatricule(ctx context.Context, matricule string) (uuid.UUID, Holder, error) // student.not_found
}

// Files is private object storage for slip photos (ADR-011).
type Files interface {
	PresignPut(key, contentType string, ttl time.Duration) (string, error)
	PresignGet(key string, ttl time.Duration) (string, error)
	Size(ctx context.Context, key string) (int64, bool, error) // false: no such object
}

// Schools gives the name printed on receipts.
type Schools interface {
	Name(ctx context.Context, locale string) (string, error)
}

// Calendar gives the school's date.
type Calendar interface {
	Today(ctx context.Context) time.Time
}

// SlipQuery is one page of a staff queue of slips (A-10).
type SlipQuery struct {
	Statuses []SlipStatus // at least one
	Bank     string       // "" any
	Search   string       // part of the slip's or the statement's reference, or a matricule
	Newest   bool         // latest change first, else oldest first
	Offset   int
	Limit    int // capped at listLimit
}

// SlipPage is a page of slips, how many match, and the queue's rows by bank and by status.
type SlipPage struct {
	Slips    []BankSlip
	Total    int
	Banks    map[string]int
	Statuses map[SlipStatus]int
}

// SlipFacet is how many slips of a queue have a bank and a status.
type SlipFacet struct {
	Bank   string
	Status SlipStatus
	N      int
}

// LineQuery is one page of the statement queue.
type LineQuery struct {
	Status LineStatus
	Bank   string // "" any
	Search string // part of the reference
	Offset int
	Limit  int // capped at listLimit
}

// LinePage is a page of statement lines, how many match, and the queue's lines by bank.
type LinePage struct {
	Lines []StatementLine
	Total int
	Banks map[string]int
}

// Reconciliation is the Bursar's daily picture (A-10, US-M18-05). Zero times mean none.
type Reconciliation struct {
	UnmatchedLines, SlipsToCheck, SlipsToApprove, PaymentsPending, ConfirmedToday int
	ConfirmedTodayAmount                                                          money.XAF
	OldestUnmatched, OldestSlip, OldestPending                                    time.Time
}
