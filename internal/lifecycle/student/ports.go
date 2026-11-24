package student

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store is the repository for the Student aggregate (store.go).
type Store interface {
	Get(ctx context.Context, id uuid.UUID) (Student, error)
	IDByPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, error)
	IsEnrolledFor(ctx context.Context, id, yearID uuid.UUID) (bool, error)
	CountCurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error)
	AnyStudents(ctx context.Context) (bool, error)
	Categories(ctx context.Context) ([]string, error)
	CountCurrentByFaculty(ctx context.Context) (map[uuid.UUID]int, error)
	CountInProgrammes(ctx context.Context, programmes []uuid.UUID) (int, error)
	Holder(ctx context.Context, id uuid.UUID) (Holder, error) // ErrNotFound
}

// Calendar is what student needs from foundation.
type Calendar interface {
	CurrentYearID(ctx context.Context) (uuid.UUID, error)
}
