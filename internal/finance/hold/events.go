package hold

import "github.com/google/uuid"

const (
	EventPlaced = "finance.HoldPlaced.v1"
	EventLifted = "finance.HoldLifted.v1"
)

var EventTypes = []string{EventPlaced, EventLifted}

// Lifted says a hold no longer blocks the student.
type Lifted struct {
	HoldID    uuid.UUID `json:"holdId"`
	StudentID uuid.UUID `json:"studentId"`
	Kind      Kind      `json:"kind"`
	SourceRef string    `json:"sourceRef"`
}

func (Lifted) EventType() string        { return EventLifted }
func (e Lifted) AggregateID() uuid.UUID { return e.HoldID }
