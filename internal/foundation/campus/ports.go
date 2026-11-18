package campus

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists campuses and which units are on them (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, c Campus) error                       // ErrCodeTaken on a duplicate code
	Get(ctx context.Context, id uuid.UUID, lock bool) (Campus, error) // ErrNotFound
	List(ctx context.Context, status *Status) ([]Campus, error)
	Update(ctx context.Context, c Campus) error
	HasMain(ctx context.Context) (bool, error)
	MakeMain(ctx context.Context, c Campus) (*uuid.UUID, error) // returns the campus that stopped being main // ErrStaleVersion unless the row is still at c.Version-1
	UnitCampuses(ctx context.Context, unit uuid.UUID) ([]Campus, error)
	SetUnitCampuses(ctx context.Context, unit uuid.UUID, campuses []uuid.UUID) error
}

// Units answers "is this an active faculty, school, department or centre?" (orgunit, M01).
type Units interface {
	IsActiveUnit(ctx context.Context, id uuid.UUID) (bool, error)
}
