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

// ListActive is offered to other modules (fee's HoldReader) and the gate provider. Call inside a Tx.
func (s *Service) ListActive(ctx context.Context, studentID uuid.UUID) ([]Hold, error) {
	return s.d.Store.ListActive(ctx, studentID)
}
