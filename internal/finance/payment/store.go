package payment

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// PGStore wraps sqlc code in ./db. TODO(M18).
type PGStore struct{}

func NewStore() *PGStore { return &PGStore{} }

func (PGStore) Get(context.Context, uuid.UUID) (Payment, error) {
	return Payment{}, errors.New("payment store: not implemented")
}
