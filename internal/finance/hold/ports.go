package hold

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

type Store interface {
	ListActive(ctx context.Context, studentID uuid.UUID) ([]Hold, error)
	ActiveFromInvoice(ctx context.Context, studentID, invoiceID uuid.UUID) ([]Hold, error) // locked until the Tx ends
	Lift(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)                    // false: already lifted
}
