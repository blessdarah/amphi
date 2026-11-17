// Package access decides who may do what, over which records (ADR-001, LLD Access §1).
// Conditions (windows, holds, state) are NOT checked here: they belong to gate and aggregates.
package access

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Action string

type Resource struct {
	Type    string // "student", "invoice", "registration"
	ID      uuid.UUID
	OwnerID *uuid.UUID // person the resource belongs to (self scope compares it to actor.PersonID)
	OrgUnit *uuid.UUID // department/faculty the resource sits in (closure check)
}

type Decision struct {
	Allowed bool
	Reason  string
}

type Authorizer interface {
	Can(ctx context.Context, action Action, r Resource) (Decision, error)
}

// Require returns apperr.Forbidden() when not allowed. First line of every use case.
func Require(ctx context.Context, az Authorizer, action Action, r Resource) error {
	d, err := az.Can(ctx, action, r)
	if err != nil {
		return err
	}
	if !d.Allowed {
		return apperr.Forbidden()
	}
	return nil
}

// Scope is what list queries use: concrete sets the SQL can filter on with = ANY($n).
type Scope struct {
	All         bool
	OrgUnits    []uuid.UUID
	StudentIDs  []uuid.UUID
	OfferingIDs []uuid.UUID
}

type ScopeFilter interface {
	For(ctx context.Context, action Action) (Scope, error)
}
