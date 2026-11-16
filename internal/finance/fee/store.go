package fee

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// PGStore wraps sqlc code in ./db. TODO(S-06).
type PGStore struct{}

func NewStore() *PGStore { return &PGStore{} }

func (PGStore) InvoicesFor(context.Context, uuid.UUID) ([]Invoice, error) {
	return nil, errors.New("fee store: not implemented")
}
