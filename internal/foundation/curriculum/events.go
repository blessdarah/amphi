package curriculum

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventCreated   = "foundation.CurriculumCreated.v1"
	EventUpdated   = "foundation.CurriculumUpdated.v1" // details or contents
	EventSubmitted = "foundation.CurriculumSubmitted.v1"
	EventForwarded = "foundation.CurriculumForwarded.v1" // a stage approved; the next one decides
	EventReturned  = "foundation.CurriculumReturned.v1"
	EventApproved  = "foundation.CurriculumApproved.v1" // locked, in force from its intake year
	EventDeleted   = "foundation.CurriculumDeleted.v1"
)

var EventTypes = []string{EventCreated, EventUpdated, EventSubmitted, EventForwarded, EventReturned, EventApproved, EventDeleted}

// Changed is published for every change; Type says which. Stage is the stage now waiting
// (in review) or the one that just decided (returned, approved).
type Changed struct {
	Type         string    `json:"-"`
	VersionID    uuid.UUID `json:"curriculumId"`
	ProgrammeID  uuid.UUID `json:"programmeId"`
	DepartmentID uuid.UUID `json:"departmentId"`
	Number       int       `json:"number"`
	FromYear     int       `json:"fromYear"`
	Status       Status    `json:"status"`
	Stage        Stage     `json:"stage,omitempty"`
	Version      int       `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.VersionID }

func changed(typ string, v Version, stage Stage) Changed {
	return Changed{Type: typ, VersionID: v.ID, ProgrammeID: v.ProgrammeID, DepartmentID: v.DepartmentID,
		Number: v.Number, FromYear: v.FromYear, Status: v.Status, Stage: stage, Version: v.Version}
}

// ---------- audit ----------

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditCreate  audit.Action = "curriculum.create"
	AuditUpdate  audit.Action = "curriculum.update"
	AuditSubmit  audit.Action = "curriculum.submit"
	AuditForward audit.Action = "curriculum.forward"
	AuditReturn  audit.Action = "curriculum.return"
	AuditApprove audit.Action = "curriculum.approve"
	AuditDelete  audit.Action = "curriculum.delete"
)
