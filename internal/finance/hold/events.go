package hold

import (
	"github.com/google/uuid"

	"unisys/internal/audit"
)

const (
	EventPlaced = "finance.HoldPlaced.v1"
	EventLifted = "finance.HoldLifted.v1"
)

var EventTypes = []string{EventPlaced, EventLifted}

// Audit actions.
const (
	AuditPlace     audit.Action = "hold.place"
	AuditLift      audit.Action = "hold.lift"
	AuditReconcile audit.Action = "hold.reconcile" // the nightly reconcile fixed drift (restored or lifted a fee hold)
)

// Changed is HoldPlaced and HoldLifted (LLD M17 § 10.3): holdId, studentId, kind, blocks[],
// source?, reason, by?. Source is '<invoiceId>:<seq>' for a system fee hold; By is the user who
// placed or lifted it, absent for the system. Reason is the placing reason on HoldPlaced and the
// lifting reason on HoldLifted.
type Changed struct {
	Type      string     `json:"-"`
	HoldID    uuid.UUID  `json:"holdId"`
	StudentID uuid.UUID  `json:"studentId"`
	Kind      Kind       `json:"kind"`
	Blocks    []Block    `json:"blocks"`
	Source    string     `json:"source,omitempty"`
	Reason    string     `json:"reason"`
	By        *uuid.UUID `json:"by,omitempty"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.HoldID }

func placedEvent(h Hold) Changed {
	return Changed{Type: EventPlaced, HoldID: h.ID, StudentID: h.StudentID, Kind: h.Kind, Blocks: h.Blocks,
		Source: source(h), Reason: h.Reason, By: h.PlacedBy}
}

func liftedEvent(h Hold) Changed {
	return Changed{Type: EventLifted, HoldID: h.ID, StudentID: h.StudentID, Kind: h.Kind, Blocks: h.Blocks,
		Source: source(h), Reason: h.LiftReason, By: h.LiftedBy}
}

func source(h Hold) string {
	if h.SourceType == SourceInstalment {
		return h.SourceRef
	}
	return ""
}
