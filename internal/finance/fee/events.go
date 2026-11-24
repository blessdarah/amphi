package fee

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

const (
	EventInvoiceIssued         = "finance.InvoiceIssued.v1"
	EventInvoiceBalanceChanged = "finance.InvoiceBalanceChanged.v1"
	EventInstalmentOverdue     = "finance.InstalmentOverdue.v1"

	EventStructureCreated    = "finance.FeeStructureCreated.v1"
	EventStructureUpdated    = "finance.FeeStructureUpdated.v1"
	EventStructurePublished  = "finance.FeeStructurePublished.v1"
	EventStructureSuperseded = "finance.FeeStructureSuperseded.v1"
	EventStructureDeleted    = "finance.FeeStructureDeleted.v1"
)

var EventTypes = []string{EventInvoiceIssued, EventInvoiceBalanceChanged, EventInstalmentOverdue,
	EventStructureCreated, EventStructureUpdated, EventStructurePublished, EventStructureSuperseded, EventStructureDeleted}

// StructureChanged is published for every change to a fee structure; Type says which.
type StructureChanged struct {
	Type        string          `json:"-"`
	StructureID uuid.UUID       `json:"structureId"`
	YearID      uuid.UUID       `json:"academicYearId"`
	ProgrammeID uuid.UUID       `json:"programmeId"`
	Level       int             `json:"level"`
	Category    string          `json:"category"`
	Number      int             `json:"number"`
	Status      StructureStatus `json:"status"`
	Total       int64           `json:"total"`
	Version     int             `json:"version"`
}

func (e StructureChanged) EventType() string      { return e.Type }
func (e StructureChanged) AggregateID() uuid.UUID { return e.StructureID }

// Audit actions for fee structures.
const (
	AuditStructureCreate    audit.Action = "fee_structure.create"
	AuditStructureUpdate    audit.Action = "fee_structure.update"
	AuditStructurePublish   audit.Action = "fee_structure.publish"
	AuditStructureSupersede audit.Action = "fee_structure.supersede"
	AuditStructureDelete    audit.Action = "fee_structure.delete"
)

// AllocatedPart is how much of a payment went to one instalment.
type AllocatedPart struct {
	Seq    int   `json:"seq"`
	Amount int64 `json:"amount"`
}

// BalanceChanged says what a payment did to an invoice. Holds lift from OverdueBlocking, and the
// receipt is issued from it, so a receipt always shows the balance after the payment.
type BalanceChanged struct {
	InvoiceID       uuid.UUID       `json:"invoiceId"`
	StudentID       uuid.UUID       `json:"studentId"`
	PaymentID       uuid.UUID       `json:"paymentId"`
	Balance         int64           `json:"balance"`
	Allocated       []AllocatedPart `json:"allocated"`
	Unallocated     int64           `json:"unallocated"`
	OverdueBlocking []int           `json:"overdueBlocking"`
}

func (BalanceChanged) EventType() string        { return EventInvoiceBalanceChanged }
func (e BalanceChanged) AggregateID() uuid.UUID { return e.InvoiceID }
