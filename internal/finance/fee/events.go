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
