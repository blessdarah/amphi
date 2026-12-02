package helpdesk

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventRequestChanged  = "operations.RequestChanged.v1" // raised, picked up, answered, asked, resolved, reopened, closed …
	EventCategoryChanged = "operations.RequestCategoryChanged.v1"
)

var EventTypes = []string{EventRequestChanged, EventCategoryChanged}

// RequestChanged is published for every change of a request: the student hears of it (S-26
// "Request status changed"). What says the thread never goes in it (BR-ACCESS-007).
type RequestChanged struct {
	RequestID  uuid.UUID  `json:"requestId"`
	StudentID  uuid.UUID  `json:"studentId"`
	CategoryID uuid.UUID  `json:"categoryId"`
	Reference  string     `json:"reference"`
	Status     Status     `json:"status"`
	Event      string     `json:"event"`
	OwnerID    *uuid.UUID `json:"ownerId,omitempty"`
	Version    int        `json:"version"`
}

func (e RequestChanged) EventType() string      { return EventRequestChanged }
func (e RequestChanged) AggregateID() uuid.UUID { return e.RequestID }

// CategoryChanged is published when a category is added or changed.
type CategoryChanged struct {
	CategoryID uuid.UUID `json:"categoryId"`
	Active     bool      `json:"active"`
	Version    int       `json:"version"`
}

func (e CategoryChanged) EventType() string      { return EventCategoryChanged }
func (e CategoryChanged) AggregateID() uuid.UUID { return e.CategoryID }

// ---------- audit ----------

const (
	AuditCategoryAdd     audit.Action = "helpdesk.category.add"
	AuditCategoryEdit    audit.Action = "helpdesk.category.edit"
	AuditCategoryArchive audit.Action = "helpdesk.category.archive"
	AuditCategoryRestore audit.Action = "helpdesk.category.restore"
	AuditRaise           audit.Action = "helpdesk.request.raise"
	AuditPickUp          audit.Action = "helpdesk.request.pick_up"
	AuditAnswer          audit.Action = "helpdesk.request.answer"
	AuditNote            audit.Action = "helpdesk.request.note"
	AuditResolve         audit.Action = "helpdesk.request.resolve"
	AuditStudentReply    audit.Action = "helpdesk.request.student_reply"
	AuditReopen          audit.Action = "helpdesk.request.reopen"
	AuditConfirm         audit.Action = "helpdesk.request.confirm"
	AuditWithdraw        audit.Action = "helpdesk.request.withdraw"
	AuditReassign        audit.Action = "helpdesk.request.reassign"
	AuditReroute         audit.Action = "helpdesk.request.reroute"
)
