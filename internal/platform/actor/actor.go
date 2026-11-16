// Package actor says who is acting. Set by the auth middleware (or by workers
// for system/job actors); read by access and audit.
package actor

import (
	"context"

	"github.com/google/uuid"
)

type Kind string

const (
	KindUser   Kind = "user"
	KindSystem Kind = "system"
	KindJob    Kind = "job"
)

type Actor struct {
	UserID   uuid.UUID
	PersonID uuid.UUID
	Kind     Kind
	Locale   string
}

type key struct{}

func With(ctx context.Context, a Actor) context.Context { return context.WithValue(ctx, key{}, a) }

func From(ctx context.Context) (Actor, bool) { a, ok := ctx.Value(key{}).(Actor); return a, ok }

// System is the actor for work the platform does on its own (jobs, subscribers).
func System(kind Kind) Actor { return Actor{Kind: kind} }
