package transcript

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventRequested = "assessment.DocumentRequested.v1"
	EventIssued    = "assessment.DocumentIssued.v1"
	EventCancelled = "assessment.DocumentRequestCancelled.v1"
	EventRevoked   = "assessment.DocumentRevoked.v1"
)

const EventSuperseded = "assessment.DocumentSuperseded.v1" // a grade on an issued transcript changed: due a free reissue

var EventTypes = []string{EventRequested, EventIssued, EventCancelled, EventRevoked, EventSuperseded}

// Changed is published for every change of a request or its document; Type says which.
// Never grades in it (BR-ACCESS-007).
type Changed struct {
	Type       string     `json:"-"`
	RequestID  uuid.UUID  `json:"requestId"`
	StudentID  uuid.UUID  `json:"studentId"`
	Kind       Kind       `json:"kind"`
	Reference  string     `json:"reference"`
	Status     Status     `json:"status"`
	DocumentID *uuid.UUID `json:"documentId,omitempty"`
	Version    int        `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.RequestID }

func changed(typ string, r Request) Changed {
	return Changed{Type: typ, RequestID: r.ID, StudentID: r.StudentID, Kind: r.Kind, Reference: r.Reference, Status: r.Status,
		DocumentID: r.DocumentID, Version: r.Version}
}

// ---------- audit ----------

const (
	AuditRequest   audit.Action = "transcripts.request"
	AuditIssue     audit.Action = "transcripts.issue"
	AuditCancel    audit.Action = "transcripts.cancel"
	AuditReissue   audit.Action = "transcripts.reissue"
	AuditSupersede audit.Action = "transcripts.supersede"
)
