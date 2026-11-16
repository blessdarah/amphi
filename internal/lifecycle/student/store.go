package student

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// PGStore wraps the sqlc code in ./db. It never opens transactions: it uses database.Conn(ctx).
// TODO(M06): replace with sqlc queries once the students migration lands.
type PGStore struct{}

func NewStore() *PGStore { return &PGStore{} }

var errNotImplemented = errors.New("student store: not implemented")

func (PGStore) Get(context.Context, uuid.UUID) (Student, error) { return Student{}, errNotImplemented }
func (PGStore) ByPerson(context.Context, uuid.UUID) (Student, error) {
	return Student{}, errNotImplemented
}
