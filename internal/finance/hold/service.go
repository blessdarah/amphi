package hold

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx    Tx
	Store Store
	Clock clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// ActiveFor is offered to other modules (fee, the gate provider). Call inside a Tx.
func (s *Service) ActiveFor(ctx context.Context, studentID uuid.UUID) ([]Hold, error) {
	return s.d.Store.ActiveFor(ctx, studentID)
}
