package programme

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
	// Batch queues every write made in fn and sends them in one round trip (imports).
	Batch(ctx context.Context, fn func(context.Context) error) error
}

// Store persists programmes with their options and contributing departments (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, p Programme) error                      // ErrCodeTaken on a duplicate code
	Get(ctx context.Context, id uuid.UUID) (Programme, error)           // ErrNotFound
	GetForUpdate(ctx context.Context, id uuid.UUID) (Programme, error)  // locks the row until the Tx ends
	List(ctx context.Context, f Filter, limit int) ([]Programme, error) // without options and contributors
	Update(ctx context.Context, p Programme) error                      // ErrStaleVersion unless still at p.Version-1
	Delete(ctx context.Context, p Programme) error                      // drafts only; ErrStaleVersion otherwise
	CountOpenInDepartment(ctx context.Context, department uuid.UUID) (int, error)
	CountOpenByDepartment(ctx context.Context) (map[uuid.UUID]int, error)
	IDsInDepartment(ctx context.Context, department uuid.UUID) ([]uuid.UUID, error)
	TakenCodes(ctx context.Context, codes []string) ([]string, error)
}

// Departments answers questions about the org structure (M01).
type Departments interface {
	IsActiveDepartment(ctx context.Context, id uuid.UUID) (bool, error)
	ActiveDepartmentsByCode(ctx context.Context, codes []string) (map[string]uuid.UUID, error)
}

// Students answers "how many students are still studying in this programme?" (M06).
type Students interface {
	CurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error)
}
