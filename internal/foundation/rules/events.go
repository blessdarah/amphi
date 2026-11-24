package rules

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventCreated   = "foundation.AcademicRulesCreated.v1"
	EventUpdated   = "foundation.AcademicRulesUpdated.v1"
	EventSubmitted = "foundation.AcademicRulesSubmitted.v1" // waiting for the Vice-Chancellor
	EventWithdrawn = "foundation.AcademicRulesWithdrawn.v1"
	EventApproved  = "foundation.AcademicRulesApproved.v1" // applies from its year
	EventRejected  = "foundation.AcademicRulesRejected.v1"
	EventDeleted   = "foundation.AcademicRulesDeleted.v1"
)

var EventTypes = []string{EventCreated, EventUpdated, EventSubmitted, EventWithdrawn, EventApproved, EventRejected, EventDeleted}

// Changed is published for every change; Type says which. Rules themselves are not in the
// event: a consumer reads them from the Directory for the year it needs.
type Changed struct {
	Type      string     `json:"-"`
	VersionID uuid.UUID  `json:"rulesId"`
	FacultyID *uuid.UUID `json:"facultyId,omitempty"`
	Label     string     `json:"label,omitempty"`
	FromYear  int        `json:"fromYear"`
	Status    Status     `json:"status"`
	Sections  []Section  `json:"sections"`
	Version   int        `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.VersionID }

func changed(typ string, v Version) Changed {
	return Changed{Type: typ, VersionID: v.ID, FacultyID: v.FacultyID, Label: v.Label(), FromYear: v.FromYear,
		Status: v.Status, Sections: v.Rules.Present(), Version: v.Version}
}

// ---------- audit ----------

// Audit actions this package writes to the audit log (audit_log.action).
const (
	AuditCreate   audit.Action = "rules.create"
	AuditUpdate   audit.Action = "rules.update"
	AuditSubmit   audit.Action = "rules.submit"
	AuditWithdraw audit.Action = "rules.withdraw"
	AuditApprove  audit.Action = "rules.approve"
	AuditReject   audit.Action = "rules.reject"
	AuditDelete   audit.Action = "rules.delete"
)
