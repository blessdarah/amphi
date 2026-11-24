package student

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// Events this package publishes (lifecycle.<Name>.v1).
const (
	EventEnrolled         = "lifecycle.StudentEnrolled.v1"
	EventStatusChanged    = "lifecycle.StudentStatusChanged.v1"
	EventTransferred      = "lifecycle.StudentTransferred.v1"
	EventContactUpdated   = "lifecycle.ContactUpdated.v1"
	EventRecordCorrected  = "lifecycle.RecordCorrected.v1"
	EventDocumentReviewed = "lifecycle.DocumentReviewed.v1"
)

var EventTypes = []string{EventEnrolled, EventStatusChanged, EventTransferred, EventContactUpdated, EventRecordCorrected, EventDocumentReviewed}

// Audit actions this package writes.
const (
	AuditCandidateAdd    audit.Action = "student.candidate.add"
	AuditCandidateEdit   audit.Action = "student.candidate.edit"
	AuditCandidateRemove audit.Action = "student.candidate.remove"
	AuditEnrol           audit.Action = "student.enrol"
	AuditReadmit         audit.Action = "student.readmit"
	AuditMigrate         audit.Action = "student.migrate"
	AuditContact         audit.Action = "student.contact"
	AuditStatus          audit.Action = "student.status"
	AuditTransfer        audit.Action = "student.transfer"
	AuditCorrect         audit.Action = "student.correct"
	AuditCorrection      audit.Action = "student.correction"
	AuditRequest         audit.Action = "student.status_request"
	AuditRequirement     audit.Action = "student.document_requirement"
	AuditDocument        audit.Action = "student.document"
)

// Enrolled is published when a student gets their record: fee issues the first invoice from it.
type Enrolled struct {
	StudentID      uuid.UUID  `json:"studentId"`
	PersonID       uuid.UUID  `json:"personId"`
	Matricule      string     `json:"matricule"`
	ProgrammeID    uuid.UUID  `json:"programmeId"`
	Level          int        `json:"level"`
	Category       string     `json:"category"`
	AcademicYearID *uuid.UUID `json:"academicYearId,omitempty"`
	Origin         Origin     `json:"origin"`
}

func (e Enrolled) EventType() string      { return EventEnrolled }
func (e Enrolled) AggregateID() uuid.UUID { return e.StudentID }

// StatusChanged: registration, holds and notifications react to it.
type StatusChanged struct {
	StudentID uuid.UUID `json:"studentId"`
	From      Status    `json:"from"`
	To        Status    `json:"to"`
}

func (e StatusChanged) EventType() string      { return EventStatusChanged }
func (e StatusChanged) AggregateID() uuid.UUID { return e.StudentID }

// Changed is a change other modules may want to hear about, by type. It carries no personal data.
type Changed struct {
	Type      string    `json:"-"`
	StudentID uuid.UUID `json:"studentId"`
	Detail    string    `json:"detail,omitempty"` // a requirement code, a corrected field
	Accepted  *bool     `json:"accepted,omitempty"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.StudentID }
