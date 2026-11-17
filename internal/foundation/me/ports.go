package me

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Accounts reads the caller's account and person (store.go). Call inside a Tx.
type Accounts interface {
	Account(ctx context.Context, userID uuid.UUID) (Me, error)
	SetLocale(ctx context.Context, userID uuid.UUID, locale string) error // "" clears it
}

// Roles lists the role assignments a user holds at a moment (roles, M04). Call inside a Tx.
type Roles interface {
	ActiveFor(ctx context.Context, userID uuid.UUID, at time.Time) ([]Role, error)
}

// Units describes units by id; unknown ids are left out (orgunit, M01). Call inside a Tx.
type Units interface {
	Units(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Unit, error)
}

// StaffRecords finds a user's staff record, nil when they have none (staff, A-04). Call inside a Tx.
type StaffRecords interface {
	ForUser(ctx context.Context, userID uuid.UUID) (*Staff, error)
}

// Students finds a person's student record, nil when they have none (student, M06). Call inside a Tx.
type Students interface {
	ForPerson(ctx context.Context, personID uuid.UUID) (*Student, error)
}

// Modules lists the modules switched on for the current school, core included (module, A-01).
type Modules interface {
	On(ctx context.Context) []string
}
