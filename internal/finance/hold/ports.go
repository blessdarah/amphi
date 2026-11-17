package hold

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

type Store interface {
	ListActive(ctx context.Context, studentID uuid.UUID) ([]Hold, error)
}
