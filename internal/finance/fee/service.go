package fee

import (
	"context"

	"unisys/internal/access"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx       Tx
	Store    Store
	Students StudentDirectory
	Holds    Holds
	Access   access.Authorizer
	Clock    clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// FeesView is the S-06 read model: "see my fees and holds".
type FeesView struct {
	Invoices    []Invoice
	ActiveHolds int
}

// MyFees is the S-06 use case (GET /v1/me/fees).
func (s *Service) MyFees(ctx context.Context) (FeesView, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return FeesView{}, apperr.Unauthorized()
	}
	var v FeesView
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		st, err := s.d.Students.CurrentFor(ctx, a.PersonID)
		if err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, access.FeeInvoiceRead,
			access.Resource{Type: "student", ID: st.ID, OwnerID: &st.PersonID}); err != nil {
			return err
		}
		if v.Invoices, err = s.d.Store.InvoicesFor(ctx, st.ID); err != nil {
			return err
		}
		v.ActiveHolds, err = s.d.Holds.ActiveCount(ctx, st.ID)
		return err
	})
	return v, err
}
