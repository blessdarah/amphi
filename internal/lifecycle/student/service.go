package student

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx     Tx
	Store  Store
	Access access.Authorizer
	Clock  clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Get is a sample query: access → read in ReadTx.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Student, error) {
	var st Student
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		if st, err = s.d.Store.Get(ctx, id); err != nil {
			return err
		}
		return access.Require(ctx, s.d.Access, access.StudentProfileRead, access.Resource{Type: "student", ID: st.ID, OwnerID: &st.PersonID})
	})
	return st, err
}
