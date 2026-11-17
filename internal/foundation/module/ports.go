package module

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store reads and switches the current school's modules (store.go). Call inside a Tx.
type Store interface {
	State(ctx context.Context) (State, error)
	// SetEnabled switches a licensed module; it returns the school's new modules version, or 0
	// when nothing changed.
	SetEnabled(ctx context.Context, code string, on bool) (int, error)
	// Lock serialises switches within the school until the Tx ends.
	Lock(ctx context.Context) error
}

// TenantCache forgets what this instance cached about a school, so a switch applies to its next
// request at once. Other instances catch up when their cache entry expires.
type TenantCache interface {
	Forget(tenantID uuid.UUID)
}
