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

// Waivers and scholarships (§10.1).
const (
	EventWaiverRequested  = "finance.WaiverRequested.v1"
	EventWaiverApproved   = "finance.WaiverApproved.v1"
	EventWaiverRejected   = "finance.WaiverRejected.v1"
	EventSchemeCreated    = "finance.ScholarshipSchemeCreated.v1"
	EventSchemeUpdated    = "finance.ScholarshipSchemeUpdated.v1"
	EventSchemeSubmitted  = "finance.ScholarshipSchemeSubmitted.v1"
	EventSchemeApproved   = "finance.ScholarshipSchemeApproved.v1"
	EventSchemeReturned   = "finance.ScholarshipSchemeReturned.v1"
	EventSchemeArchived   = "finance.ScholarshipSchemeArchived.v1"
	EventAwardNominated   = "finance.ScholarshipNominated.v1"
	EventAwardApproved    = "finance.ScholarshipAwarded.v1"
	EventAwardRejected    = "finance.ScholarshipNominationRejected.v1"
	EventAwardRevokeAsked = "finance.ScholarshipRevokeRequested.v1"
	EventAwardRevoked     = "finance.ScholarshipRevoked.v1"
	EventCreditChanged    = "finance.StudentCreditChanged.v1"
)

var EventTypes = []string{EventInvoiceIssued, EventInvoiceBalanceChanged, EventInstalmentOverdue,
	EventStructureCreated, EventStructureUpdated, EventStructurePublished, EventStructureSuperseded, EventStructureDeleted,
	EventWaiverRequested, EventWaiverApproved, EventWaiverRejected, EventSchemeCreated, EventSchemeUpdated, EventSchemeSubmitted,
	EventSchemeApproved, EventSchemeReturned, EventSchemeArchived, EventAwardNominated, EventAwardApproved, EventAwardRejected,
	EventAwardRevokeAsked, EventAwardRevoked, EventCreditChanged}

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
	AuditStructureRules     audit.Action = "fee_structure.rules"

	AuditInvoiceIssue    audit.Action = "invoice.issue"
	AuditInvoiceGap      audit.Action = "invoice.no_structure"
	AuditInvoicePenalty  audit.Action = "invoice.penalty"
	AuditInvoiceOverdue  audit.Action = "invoice.overdue"
	AuditInvoiceDiscount audit.Action = "invoice.discount"
	AuditCredit          audit.Action = "student_credit.change"
	AuditWaiverRequest   audit.Action = "waiver.request"
	AuditWaiverApprove   audit.Action = "waiver.approve"
	AuditWaiverReject    audit.Action = "waiver.reject"
	AuditSchemeCreate    audit.Action = "scholarship_scheme.create"
	AuditSchemeUpdate    audit.Action = "scholarship_scheme.update"
	AuditSchemeSubmit    audit.Action = "scholarship_scheme.submit"
	AuditSchemeApprove   audit.Action = "scholarship_scheme.approve"
	AuditSchemeReturn    audit.Action = "scholarship_scheme.return"
	AuditSchemeArchive   audit.Action = "scholarship_scheme.archive"
	AuditAwardNominate   audit.Action = "scholarship_award.nominate"
	AuditAwardApprove    audit.Action = "scholarship_award.approve"
	AuditAwardReject     audit.Action = "scholarship_award.reject"
	AuditAwardRevokeAsk  audit.Action = "scholarship_award.request_revoke"
	AuditAwardRevoke     audit.Action = "scholarship_award.revoke"
)

// AllocatedPart is how much of a payment went to one instalment.
type AllocatedPart struct {
	Seq    int   `json:"seq"`
	Amount int64 `json:"amount"`
}

// BalanceChanged says what a payment did to an invoice. Holds lift from OverdueBlocking, and the
// receipt is issued from it, so a receipt always shows the balance after the payment.
// It is also published after penalties, waivers, awards and credit, with no paymentId (§10.3).
type BalanceChanged struct {
	InvoiceID       uuid.UUID       `json:"invoiceId"`
	StudentID       uuid.UUID       `json:"studentId"`
	PaymentID       *uuid.UUID      `json:"paymentId,omitempty"`
	Balance         int64           `json:"balance"`
	Allocated       []AllocatedPart `json:"allocated"`
	Unallocated     int64           `json:"unallocated"`
	OverdueBlocking []int           `json:"overdueBlocking"`
}

func (BalanceChanged) EventType() string        { return EventInvoiceBalanceChanged }
func (e BalanceChanged) AggregateID() uuid.UUID { return e.InvoiceID }

// InstalmentOverdueEvent (§10.3) is published once per instalment by the daily job: hold places a fee
// hold with these blocks and lift roles.
type InstalmentOverdueEvent struct {
	InvoiceID uuid.UUID `json:"invoiceId"`
	StudentID uuid.UUID `json:"studentId"`
	Seq       int       `json:"seq"`
	DueOn     string    `json:"dueOn"` // civil date, YYYY-MM-DD
	Remaining int64     `json:"remaining"`
	Blocks    []string  `json:"blocks"`
	LiftRoles []string  `json:"liftRoles"`
}

func (InstalmentOverdueEvent) EventType() string        { return EventInstalmentOverdue }
func (e InstalmentOverdueEvent) AggregateID() uuid.UUID { return e.InvoiceID }

// IssuedInstalment is one instalment of InvoiceIssuedEvent.
type IssuedInstalment struct {
	Seq    int    `json:"seq"`
	Amount int64  `json:"amount"`
	DueOn  string `json:"dueOn"`
}

// InvoiceIssuedEvent (§10.3).
type InvoiceIssuedEvent struct {
	InvoiceID   uuid.UUID          `json:"invoiceId"`
	StudentID   uuid.UUID          `json:"studentId"`
	YearID      uuid.UUID          `json:"yearId"`
	Total       int64              `json:"total"`
	Instalments []IssuedInstalment `json:"instalments"`
}

func (InvoiceIssuedEvent) EventType() string        { return EventInvoiceIssued }
func (e InvoiceIssuedEvent) AggregateID() uuid.UUID { return e.InvoiceID }

// WaiverChanged is a waiver requested, approved or rejected; Type says which.
type WaiverChanged struct {
	Type      string       `json:"-"`
	WaiverID  uuid.UUID    `json:"waiverId"`
	InvoiceID uuid.UUID    `json:"invoiceId"`
	StudentID uuid.UUID    `json:"studentId"`
	Amount    int64        `json:"amount"`
	Status    WaiverStatus `json:"status"`
	Version   int          `json:"version"`
}

func (e WaiverChanged) EventType() string      { return e.Type }
func (e WaiverChanged) AggregateID() uuid.UUID { return e.WaiverID }

// SchemeChanged is a change to a scholarship scheme; Type says which.
type SchemeChanged struct {
	Type     string       `json:"-"`
	SchemeID uuid.UUID    `json:"schemeId"`
	Code     string       `json:"code"`
	Status   SchemeStatus `json:"status"`
	Version  int          `json:"version"`
}

func (e SchemeChanged) EventType() string      { return e.Type }
func (e SchemeChanged) AggregateID() uuid.UUID { return e.SchemeID }

// AwardChanged is a change to a scholarship award; Type says which.
type AwardChanged struct {
	Type      string      `json:"-"`
	AwardID   uuid.UUID   `json:"awardId"`
	SchemeID  uuid.UUID   `json:"schemeId"`
	StudentID uuid.UUID   `json:"studentId"`
	YearID    uuid.UUID   `json:"yearId"`
	Amount    int64       `json:"amount"`
	Status    AwardStatus `json:"status"`
	Version   int         `json:"version"`
}

func (e AwardChanged) EventType() string      { return e.Type }
func (e AwardChanged) AggregateID() uuid.UUID { return e.AwardID }

// CreditChanged: a student's credit went up (overpayment, money freed on an invoice) or was used.
type CreditChanged struct {
	EntryID   uuid.UUID `json:"entryId"`
	StudentID uuid.UUID `json:"studentId"`
	Amount    int64     `json:"amount"`
	Kind      string    `json:"kind"`
	Balance   int64     `json:"balance"`
}

func (CreditChanged) EventType() string        { return EventCreditChanged }
func (e CreditChanged) AggregateID() uuid.UUID { return e.EntryID }
