package rules

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists versions (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, v Version) error                     // ErrOpenChange when the scope already has a draft or pending change
	Get(ctx context.Context, id uuid.UUID) (Version, error)          // ErrNotFound
	GetForUpdate(ctx context.Context, id uuid.UUID) (Version, error) // locks the row until the Tx ends
	List(ctx context.Context, f Filter, limit int) ([]Version, error)
	Approved(ctx context.Context) ([]Version, error) // every approved version, oldest year first
	Update(ctx context.Context, v Version) error     // ErrStaleVersion unless still at v.Version-1; ErrYearTaken
	Delete(ctx context.Context, v Version) error     // a draft at v.Version; ErrStaleVersion otherwise
	NextNumber(ctx context.Context) (int, error)     // the next university version number
	NextMinor(ctx context.Context, number int) (int, error)
}

// Faculties says whether an id is an active faculty or school (M01). Call inside a Tx.
type Faculties interface {
	IsFaculty(ctx context.Context, id uuid.UUID) (bool, error)
}

// Calendar says which academic year it is: the start year of the year covering today, or this
// calendar year when none does (M01). Call inside a Tx.
type Calendar interface {
	CurrentYear(ctx context.Context) (int, error)
}
