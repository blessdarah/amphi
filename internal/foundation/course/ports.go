package course

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists courses (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, c Course) error                     // ErrCodeTaken on a duplicate code
	Get(ctx context.Context, id uuid.UUID) (Course, error)          // ErrNotFound; deleted courses are not found
	GetForUpdate(ctx context.Context, id uuid.UUID) (Course, error) // locks the row until the Tx ends
	List(ctx context.Context, f Filter, limit int) ([]Course, error)
	Update(ctx context.Context, c Course) error // ErrStaleVersion unless the row is still at c.Version-1
	OrgUnitExists(ctx context.Context, id uuid.UUID) (bool, error)
}

// UsageChecker answers "is this course used by an approved curriculum?" (M02 owns curricula).
type UsageChecker interface {
	InUse(ctx context.Context, courseID uuid.UUID) (bool, error)
}
