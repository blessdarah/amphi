package orgunit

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

// Store persists units and their org_closure rows (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, u Unit) error                     // also writes org_closure; ErrCodeTaken on a duplicate code
	Get(ctx context.Context, id uuid.UUID) (Unit, error)          // ErrNotFound
	GetForUpdate(ctx context.Context, id uuid.UUID) (Unit, error) // locks the row until the Tx ends
	List(ctx context.Context, f Filter, limit int) ([]Unit, error)
	Update(ctx context.Context, u Unit) error // ErrStaleVersion unless the row is still at u.Version-1
	CountActiveChildren(ctx context.Context, parent uuid.UUID) (int, error)
	ByCodes(ctx context.Context, codes []string) ([]Unit, error) // units holding these codes, refused ones excepted; locked for share
}

// ProgrammeCounter answers "how many programmes does this department still own?" (M02).
type ProgrammeCounter interface {
	OpenProgrammes(ctx context.Context, departmentID uuid.UUID) (int, error)
}

// CourseCounter answers "how many active courses does this department own?" (M03).
type CourseCounter interface {
	ActiveCourses(ctx context.Context, departmentID uuid.UUID) (int, error)
}
