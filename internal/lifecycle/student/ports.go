package student

import (
	"context"

	"github.com/google/uuid"
)

// Tx runs a use case in one transaction (implemented by *database.DB).
type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store is the repository for the Student aggregate (implemented in store.go).
type Store interface {
	Get(ctx context.Context, id uuid.UUID) (Student, error)
	ByPerson(ctx context.Context, personID uuid.UUID) (Student, error)
}
