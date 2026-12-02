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

const (
	EventAppealFiled   = "assessment.AppealFiled.v1"
	EventAppealUpdated = "assessment.AppealUpdated.v1" // sent, declined, assigned, marked, upheld or changed
	EventGradeChanged  = "assessment.GradeChanged.v1"  // a published grade changed (appeal or resit): transcripts, the student
	EventResitSheet    = "assessment.ResitSheetUpdated.v1"
)

var EventTypes = []string{EventConvened, EventDecided, EventSigned, EventPublished, EventResult, EventAppealFiled, EventAppealUpdated,
	EventGradeChanged, EventResitSheet}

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

// ResultOut tells one student their results are out. Never a grade or a GPA in it.
type ResultOut struct {
	StudentID      uuid.UUID `json:"studentId"`
	DeliberationID uuid.UUID `json:"deliberationId"`
	SemesterID     uuid.UUID `json:"semesterId"`
}

func (e ResultOut) EventType() string { return EventResult }

// AggregateID is the student's result in this deliberation: published once.
func (e ResultOut) AggregateID() uuid.UUID {
	return uuid.NewSHA1(e.DeliberationID, e.StudentID[:])
}

// ---------- audit ----------

const (
	AuditConvene audit.Action = "results.convene"
	AuditDecide  audit.Action = "results.decide"
	AuditSign    audit.Action = "results.sign"
	AuditPublish audit.Action = "results.publish"
)

// AppealEvent is published for every change of a grade appeal; Type says which.
type AppealEvent struct {
	Type       string       `json:"-"`
	AppealID   uuid.UUID    `json:"appealId"`
	StudentID  uuid.UUID    `json:"studentId"`
	SemesterID uuid.UUID    `json:"semesterId"`
	FacultyID  uuid.UUID    `json:"facultyId"`
	OfferingID uuid.UUID    `json:"offeringId"`
	Status     AppealStatus `json:"status"`
	Version    int          `json:"version"`
}

func (e AppealEvent) EventType() string      { return e.Type }
func (e AppealEvent) AggregateID() uuid.UUID { return e.AppealID }

// GradeChanged tells transcripts and the student that a published grade changed. Never the
// grade itself (BR-ACCESS-007).
type GradeChanged struct {
	ChangeID   uuid.UUID  `json:"changeId"`
	StudentID  uuid.UUID  `json:"studentId"`
	SemesterID uuid.UUID  `json:"semesterId"`
	OfferingID uuid.UUID  `json:"offeringId"`
	CourseCode string     `json:"courseCode"`
	ToTotal    int        `json:"toTotal" doc:"The course mark now published, tenths: what an issued transcript must show (internal; never in a notification)"`
	Kind       string     `json:"kind" doc:"changed, resit"`
	AppealID   *uuid.UUID `json:"appealId,omitempty"`
}

func (e GradeChanged) EventType() string      { return EventGradeChanged }
func (e GradeChanged) AggregateID() uuid.UUID { return e.ChangeID }

const (
	AuditAppealFile    audit.Action = "appeals.file"
	AuditAppealSend    audit.Action = "appeals.send"
	AuditAppealDecline audit.Action = "appeals.decline"
	AuditAppealAssign  audit.Action = "appeals.assign"
	AuditAppealMark    audit.Action = "appeals.mark"
	AuditAppealUphold  audit.Action = "appeals.uphold"
	AuditAppealChange  audit.Action = "appeals.change"
)

// ResitSheetEvent is published for every change of a resit sheet.
type ResitSheetEvent struct {
	SheetID      uuid.UUID   `json:"sheetId"`
	OfferingID   uuid.UUID   `json:"offeringId"`
	SemesterID   uuid.UUID   `json:"semesterId"`
	DepartmentID uuid.UUID   `json:"departmentId"`
	Status       ResitStatus `json:"status"`
	Version      int         `json:"version"`
}

func (e ResitSheetEvent) EventType() string      { return EventResitSheet }
func (e ResitSheetEvent) AggregateID() uuid.UUID { return e.SheetID }

const (
	AuditResitOpen    audit.Action = "resits.open"
	AuditResitEnter   audit.Action = "resits.enter"
	AuditResitSubmit  audit.Action = "resits.submit"
	AuditResitReturn  audit.Action = "resits.return"
	AuditResitApprove audit.Action = "resits.approve"
)
