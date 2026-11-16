package fee

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

type Store interface {
	InvoicesFor(ctx context.Context, studentID uuid.UUID) ([]Invoice, error)
}

// Student is the slice of a student record fee needs.
type Student struct {
	ID       uuid.UUID
	PersonID uuid.UUID
}

// StudentDirectory is consumer-defined: only the methods fee uses.
// Implemented in server/adapters.go over student.Directory.
type StudentDirectory interface {
	CurrentFor(ctx context.Context, personID uuid.UUID) (Student, error)
}

// Holds is what fee needs from the hold module.
type Holds interface {
	ActiveCount(ctx context.Context, studentID uuid.UUID) (int, error)
}
