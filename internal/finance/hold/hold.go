// Package hold is M17 holds (LLD M17 Fees and Holds).
package hold

import (
	"time"

	"github.com/google/uuid"
)

type Kind string

const (
	KindRegistration Kind = "registration"
	KindTranscript   Kind = "transcript"
)

// Hold is the aggregate root. TODO(S-06).
type Hold struct {
	ID        uuid.UUID
	StudentID uuid.UUID
	Kind      Kind
	Reason    string
	PlacedAt  time.Time
	LiftedAt  *time.Time
	Version   int
}

func (h Hold) Active() bool { return h.LiftedAt == nil }
