package registration

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

const (
	EventStudentRegistered   = "lifecycle.StudentRegistered.v1"
	EventRegistrationChanged = "lifecycle.RegistrationChanged.v1"
	EventOfferingChanged     = "lifecycle.OfferingChanged.v1"
	EventExceptionDecided    = "lifecycle.RegistrationExceptionDecided.v1"
)

var EventTypes = []string{EventStudentRegistered, EventRegistrationChanged, EventOfferingChanged, EventExceptionDecided}

// StudentRegistered: timetables, class lists and exam lists build from it (M09, M14).
type StudentRegistered struct {
	RegistrationID uuid.UUID   `json:"registrationId"`
	StudentID      uuid.UUID   `json:"studentId"`
	SemesterID     uuid.UUID   `json:"semesterId"`
	OfferingIDs    []uuid.UUID `json:"offeringIds"`
	Reference      string      `json:"reference"`
}

func (StudentRegistered) EventType() string        { return EventStudentRegistered }
func (e StudentRegistered) AggregateID() uuid.UUID { return e.RegistrationID }

// RegistrationChanged is an add/drop change (S-11).
type RegistrationChanged struct {
	RegistrationID uuid.UUID   `json:"registrationId"`
	StudentID      uuid.UUID   `json:"studentId"`
	SemesterID     uuid.UUID   `json:"semesterId"`
	Added          []uuid.UUID `json:"added"`
	Dropped        []uuid.UUID `json:"dropped"`
}

func (RegistrationChanged) EventType() string        { return EventRegistrationChanged }
func (e RegistrationChanged) AggregateID() uuid.UUID { return e.RegistrationID }

// OfferingChanged is published for every change to an offering (status, lecturers, capacity):
// lecturers see their groups and timetabling starts once it is approved (A-15, A-16).
type OfferingChanged struct {
	OfferingID uuid.UUID      `json:"offeringId"`
	SemesterID uuid.UUID      `json:"semesterId"`
	CourseID   uuid.UUID      `json:"courseId"`
	Group      string         `json:"group"`
	Status     OfferingStatus `json:"status"`
	Lecturers  []uuid.UUID    `json:"lecturers"`
	Version    int            `json:"version"`
}

func (OfferingChanged) EventType() string        { return EventOfferingChanged }
func (e OfferingChanged) AggregateID() uuid.UUID { return e.OfferingID }

// ExceptionDecided tells the student (M28, later) what was decided.
type ExceptionDecided struct {
	ExceptionID uuid.UUID       `json:"exceptionId"`
	StudentID   uuid.UUID       `json:"studentId"`
	SemesterID  uuid.UUID       `json:"semesterId"`
	Kind        ExceptionKind   `json:"kind"`
	Status      ExceptionStatus `json:"status"`
}

func (ExceptionDecided) EventType() string        { return EventExceptionDecided }
func (e ExceptionDecided) AggregateID() uuid.UUID { return e.ExceptionID }

// Audit actions this package writes to the audit log.
const (
	AuditOfferingCreate   audit.Action = "offering.create"
	AuditOfferingUpdate   audit.Action = "offering.update"
	AuditOfferingDelete   audit.Action = "offering.delete"
	AuditOfferingSubmit   audit.Action = "offering.submit"
	AuditOfferingApprove  audit.Action = "offering.approve"
	AuditOfferingReturn   audit.Action = "offering.return"
	AuditOfferingWithdraw audit.Action = "offering.withdraw"
	AuditRegister         audit.Action = "registration.submit"
	AuditAddDrop          audit.Action = "registration.add_drop"
	AuditExceptionRequest audit.Action = "registration.exception.request"
	AuditExceptionDecide  audit.Action = "registration.exception.decide"
)
