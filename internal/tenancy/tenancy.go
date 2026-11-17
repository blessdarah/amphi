// Package tenancy answers "which institution is this request for?" (ADR-002, LLD Platform §3).
package tenancy

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusOnboarding Status = "onboarding"
	StatusActive     Status = "active"
	StatusSuspended  Status = "suspended"
	StatusOffboarded Status = "offboarded"
)

type Tenant struct {
	ID       uuid.UUID
	Slug     string
	Locale   string
	TimeZone *time.Location
	Status   Status
	// Modules are the non-core modules the school has switched on (M05 to M29, migration 00015).
	// Core modules are always on and never listed.
	Modules []string
}

// HasModule reports whether a non-core module is switched on for the school.
func (t Tenant) HasModule(code string) bool { return slices.Contains(t.Modules, code) }

var ErrUnknownTenant = errors.New("tenancy: unknown host")

type Resolver interface {
	ByHost(ctx context.Context, host string) (Tenant, error)
}

type key struct{}

func With(ctx context.Context, t Tenant) context.Context { return context.WithValue(ctx, key{}, t) }

func From(ctx context.Context) (Tenant, bool) { t, ok := ctx.Value(key{}).(Tenant); return t, ok }
