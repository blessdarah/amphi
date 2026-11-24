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
	// SaveProfile writes the institution_profiles row if its version is still oldVersion
	// (0: no row yet); false when someone saved in between.
	SaveProfile(ctx context.Context, p Profile, oldVersion int, by *uuid.UUID) (bool, error)
	SaveLogo(ctx context.Context, tenant uuid.UUID, l Logo) error
	Logo(ctx context.Context, tenant uuid.UUID) (Logo, error) // ErrNoLogo when none
	// UpdateTenant writes the fields kept on tenants: names, default language, time zone.
	UpdateTenant(ctx context.Context, p Profile) error
}

// Students answers whether any student holds a matricule yet (lifecycle/student, M06), which
// locks the matricule format (BR-FND-007). Call inside a Tx.
type Students interface {
	AnyStudents(ctx context.Context) (bool, error)
}

// Structure answers the go-live checks about the org structure (orgunit, M01). Call inside a Tx.
type Structure interface {
	HasActiveFaculty(ctx context.Context) (bool, error) // a faculty or school
	HasActiveDepartment(ctx context.Context) (bool, error)
	HasPublishedYear(ctx context.Context) (bool, error) // an academic year is published (M01 C)
	HasAcademicRules(ctx context.Context) (bool, error) // university-wide academic rules are approved (A-08)
}

// TenantCache forgets what this instance cached about a tenant, so its new status applies
// to the next request at once. Other instances pick it up when their cache entry expires.
type TenantCache interface {
	Forget(tenantID uuid.UUID)
}
