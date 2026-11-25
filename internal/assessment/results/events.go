package results

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventConvened  = "assessment.DeliberationConvened.v1"
	EventDecided   = "assessment.DeliberationDecided.v1" // a student's outcome set or cleared
	EventSigned    = "assessment.DeliberationSigned.v1"  // the minutes are signed: for the Registrar
	EventPublished = "assessment.ResultsPublished.v1"
	EventResult    = "assessment.ResultPublished.v1" // one per student: their notification (no grades, BR-ACCESS-007)
)

var EventTypes = []string{EventConvened, EventDecided, EventSigned, EventPublished, EventResult}

// Changed is published for every change of a deliberation; Type says which.
type Changed struct {
	Type           string    `json:"-"`
	DeliberationID uuid.UUID `json:"deliberationId"`
	SemesterID     uuid.UUID `json:"semesterId"`
	ProgrammeID    uuid.UUID `json:"programmeId"`
	FacultyID      uuid.UUID `json:"facultyId"`
	Level          int       `json:"level"`
	Status         Status    `json:"status"`
	Version        int       `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.DeliberationID }

func changed(typ string, d Deliberation) Changed {
	return Changed{Type: typ, DeliberationID: d.ID, SemesterID: d.SemesterID, ProgrammeID: d.ProgrammeID, FacultyID: d.FacultyID,
		Level: d.Level, Status: d.Status, Version: d.Version}
}

// Published tells one student their results are out. Never a grade or a GPA in it.
type Published struct {
	StudentID      uuid.UUID `json:"studentId"`
	DeliberationID uuid.UUID `json:"deliberationId"`
	SemesterID     uuid.UUID `json:"semesterId"`
}

func (e Published) EventType() string { return EventResult }

// AggregateID is the student's result in this deliberation: published once.
func (e Published) AggregateID() uuid.UUID {
	return uuid.NewSHA1(e.DeliberationID, e.StudentID[:])
}

// ---------- audit ----------

const (
	AuditConvene audit.Action = "results.convene"
	AuditDecide  audit.Action = "results.decide"
	AuditSign    audit.Action = "results.sign"
	AuditPublish audit.Action = "results.publish"
)
