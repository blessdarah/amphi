package hold

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// PGStore wraps sqlc code in ./db. TODO(S-06).
type PGStore struct{}

func NewStore() *PGStore { return &PGStore{} }

func (PGStore) ActiveFor(context.Context, uuid.UUID) ([]Hold, error) {
	return nil, errors.New("hold store: not implemented")
}
