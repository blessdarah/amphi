// Package hold is M17 holds (LLD M17 Fees and Holds). It owns what is blocked.
package hold

import (
	"time"

	"github.com/google/uuid"
)

type Kind string

const (
	KindRegistration Kind = "registration"
	KindDocuments    Kind = "documents"
	KindResults      Kind = "results"
)

type Status string

const (
	StatusActive Status = "active"
	StatusLifted Status = "lifted"
)

// Hold is the aggregate root: active → lifted. Placed and lifted only by the system.
// TODO(M17): Place, Lift (idempotent on student, kind, source), DeadlineJob, Reconcile.
type Hold struct {
	ID         uuid.UUID
	StudentID  uuid.UUID
	Kind       Kind
	SourceType string // 'invoice_instalment'
	SourceRef  string // '<invoiceId>:<seq>'
	Status     Status
	PlacedAt   time.Time
	LiftedAt   *time.Time
}

func (h Hold) Active() bool { return h.Status == StatusActive }
