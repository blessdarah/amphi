package fee

import (
	"context"

	"unisys/internal/access"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/i18n"
)

type Deps struct {
	Tx       Tx
	Invoices InvoiceRepo
	Students StudentDirectory
	Holds    HoldReader
	Calendar CalendarReader
	Access   access.Authorizer
	Clock    clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// GetMyFees is S-06: the student's invoice for the current year, instalments and active holds.
func (s *Service) GetMyFees(ctx context.Context) (FeesView, error) {
	a, ok := actor.From(ctx)
	if !ok || a.Kind != actor.KindUser {
		return FeesView{}, apperr.Unauthorized()
	}
	var v FeesView
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		studentID, err := s.d.Students.CurrentFor(ctx, a.PersonID)
		if err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, access.FeeInvoiceRead,
			access.Resource{Type: "invoice", OwnerID: &a.PersonID}); err != nil {
			return err
		}
		year, err := s.d.Calendar.CurrentYear(ctx)
		if err != nil {
			return err
		}
		inv, err := s.d.Invoices.CurrentForStudent(ctx, studentID, year.ID)
		if err != nil {
			return err
		}
		holds, err := s.d.Holds.ListActive(ctx, studentID)
		if err != nil {
			return err
		}
		v = buildView(year, inv, holds, s.d.Calendar.Today(ctx), s.d.Clock.Now(), i18n.LocaleFrom(ctx))
		return nil
	})
	return v, err
}
