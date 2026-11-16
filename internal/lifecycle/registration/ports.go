package registration

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/gate"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

type Store interface {
	Get(ctx context.Context, id uuid.UUID) (Registration, error)
}

// Eligibility is the gate registry (ADR-008).
type Eligibility = gate.Eligibility
