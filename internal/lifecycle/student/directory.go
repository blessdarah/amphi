package student

import (
	"context"

	"github.com/google/uuid"
)

// Directory is what other modules read. It exposes plain methods; consumers wrap
// them in their own ports (e.g. fee.StudentDirectory). Must be called inside a Tx.
type Directory struct{ store Store }

func NewDirectory(s Store) *Directory { return &Directory{store: s} }

func (d *Directory) Basic(ctx context.Context, id uuid.UUID) (Student, error) {
	return d.store.Get(ctx, id)
}

func (d *Directory) CurrentFor(ctx context.Context, personID uuid.UUID) (Student, error) {
	return d.store.ByPerson(ctx, personID)
}
