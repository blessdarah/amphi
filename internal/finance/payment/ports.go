package payment

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

type Store interface {
	Get(ctx context.Context, id uuid.UUID) (Payment, error)
}

// Gateway is the payment aggregator (MoMo / Orange). Credentials come from tenant_settings.
type Gateway interface {
	Collect(ctx context.Context, ref uuid.UUID, msisdn string, amount money.XAF) (providerRef string, err error)
	Status(ctx context.Context, providerRef string) (Status, error)
}
