package course

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
	// Batch queues every write made in fn and sends them in one round trip (imports).
	// Call inside Tx; reads inside fn fail.
	Batch(ctx context.Context, fn func(context.Context) error) error
}

// Store persists courses (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, c Course) error                     // ErrCodeTaken on a duplicate code
	Get(ctx context.Context, id uuid.UUID) (Course, error)          // ErrNotFound; deleted courses are not found
	GetForUpdate(ctx context.Context, id uuid.UUID) (Course, error) // locks the row until the Tx ends
	List(ctx context.Context, f Filter, limit int) ([]Course, error)
	Update(ctx context.Context, c Course) error // ErrStaleVersion unless the row is still at c.Version-1
	CountActiveInDepartment(ctx context.Context, department uuid.UUID) (int, error)
	CountActiveByDepartment(ctx context.Context) (map[uuid.UUID]int, error)
	TakenCodes(ctx context.Context, codes []string) ([]string, error) // which of codes any course uses, deleted ones included
	ByIDs(ctx context.Context, ids []uuid.UUID) ([]Course, error)     // deleted courses are left out
}

// Departments answers "can courses be created in this department?" (M01 owns the structure).
type Departments interface {
	IsActiveDepartment(ctx context.Context, id uuid.UUID) (bool, error)
	// ActiveDepartmentsByCode maps each code that names an active department to its id;
	// other codes are left out. Used by imports, where people know codes, not ids.
	ActiveDepartmentsByCode(ctx context.Context, codes []string) (map[string]uuid.UUID, error)
}

// UsageChecker answers "is this course used by an approved curriculum?" (M02 owns curricula).
type UsageChecker interface {
	InUse(ctx context.Context, courseID uuid.UUID) (bool, error)
}
