package institution

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store reads and changes the current tenant only (store.go). Call inside a Tx.
type Store interface {
	Profile(ctx context.Context) (Profile, error)
	// Activate flips onboarding → active; false when the school was not onboarding.
	Activate(ctx context.Context) (bool, error)
}

// Structure answers the go-live checks about the org structure (orgunit, M01). Call inside a Tx.
type Structure interface {
	HasActiveFaculty(ctx context.Context) (bool, error) // a faculty or school
	HasActiveDepartment(ctx context.Context) (bool, error)
}

// TenantCache forgets what this instance cached about a tenant, so its new status applies
// to the next request at once. Other instances pick it up when their cache entry expires.
type TenantCache interface {
	Forget(tenantID uuid.UUID)
}
