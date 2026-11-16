package registration

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// PGStore wraps sqlc code in ./db. TODO(M07).
type PGStore struct{}

func NewStore() *PGStore { return &PGStore{} }

func (PGStore) Get(context.Context, uuid.UUID) (Registration, error) {
	return Registration{}, errors.New("registration store: not implemented")
}
