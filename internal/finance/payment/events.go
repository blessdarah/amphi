package payment

import (
	"time"

	"github.com/google/uuid"

	"unisys/internal/audit"
)

const (
	EventInitiated    = "finance.PaymentInitiated.v1"
	EventConfirmed    = "finance.PaymentConfirmed.v1"
	EventFailed       = "finance.PaymentFailed.v1"
	EventSlipRejected = "finance.BankSlipRejected.v1"
	EventReceipt      = "finance.ReceiptIssued.v1"
)

var EventTypes = []string{EventInitiated, EventConfirmed, EventFailed, EventSlipRejected, EventReceipt}

const (
	AuditInitiate     audit.Action = "payment.initiate"
	AuditConfirm      audit.Action = "payment.confirm"
	AuditFail         audit.Action = "payment.fail"
	AuditSlipSubmit   audit.Action = "bankslip.submit"
	AuditSlipConfirm  audit.Action = "bankslip.confirm"
	AuditSlipReject   audit.Action = "bankslip.reject"
	AuditSlipApprove  audit.Action = "bankslip.approve"
	AuditLineImport   audit.Action = "statement.import"
	AuditLineResolve  audit.Action = "statement.resolve"
	AuditReceiptIssue audit.Action = "receipt.issue"
)

type Initiated struct {
	PaymentID     uuid.UUID `json:"paymentId"`
	StudentID     uuid.UUID `json:"studentId"`
	InvoiceID     uuid.UUID `json:"invoiceId"`
	InstalmentSeq *int      `json:"instalmentSeq"`
	Amount        int64     `json:"amount"`
	Channel       Channel   `json:"channel"`
}

func (Initiated) EventType() string        { return EventInitiated }
func (e Initiated) AggregateID() uuid.UUID { return e.PaymentID }

// Confirmed is the only money event (ADR-007): it updates the invoice, which lifts holds and
// issues the receipt.
type Confirmed struct {
	PaymentID     uuid.UUID `json:"paymentId"`
	StudentID     uuid.UUID `json:"studentId"`
	InvoiceID     uuid.UUID `json:"invoiceId"`
	InstalmentSeq *int      `json:"instalmentSeq"`
	Amount        int64     `json:"amount"`
	Channel       Channel   `json:"channel"`
	ConfirmedAt   time.Time `json:"confirmedAt"`
}

func (Confirmed) EventType() string        { return EventConfirmed }
func (e Confirmed) AggregateID() uuid.UUID { return e.PaymentID }

type Failed struct {
	PaymentID   uuid.UUID `json:"paymentId"`
	StudentID   uuid.UUID `json:"studentId"`
	FailureCode string    `json:"failureCode"`
}

func (Failed) EventType() string        { return EventFailed }
func (e Failed) AggregateID() uuid.UUID { return e.PaymentID }

type SlipRejectedEvent struct {
	SlipID    uuid.UUID `json:"slipId"`
	StudentID uuid.UUID `json:"studentId"`
	Reason    string    `json:"reason"`
}

func (SlipRejectedEvent) EventType() string        { return EventSlipRejected }
func (e SlipRejectedEvent) AggregateID() uuid.UUID { return e.SlipID }

type ReceiptIssued struct {
	PaymentID     uuid.UUID `json:"paymentId"`
	ReceiptID     uuid.UUID `json:"receiptId"`
	StudentID     uuid.UUID `json:"studentId"`
	ReceiptNumber string    `json:"receiptNumber"`
}

func (ReceiptIssued) EventType() string        { return EventReceipt }
func (e ReceiptIssued) AggregateID() uuid.UUID { return e.ReceiptID }
