package institution

import (
	"context"
	"strings"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx        Tx
	Store     Store
	Structure Structure
	Cache     TenantCache // may be nil
	Access    access.Authorizer
	Clock     clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// View is the profile with the go-live checklist, computed when read.
type View struct {
	Profile Profile
	Checks  []Check
}

// Get returns the current school's profile and, while it is onboarding, the readiness checks.
// Anyone signed in can read it.
func (s *Service) Get(ctx context.Context) (View, error) {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return View{}, apperr.Unauthorized()
	}
	var v View
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		if v.Profile, err = s.d.Store.Profile(ctx); err != nil || v.Profile.Status != StatusOnboarding {
			return err // the checklist only matters until the school goes live
		}
		v.Checks, err = s.checks(ctx)
		return err
	})
	return v, err
}

// GoLive takes the school from onboarding to active (one way). From then on structural
// changes such as new faculties are proposals for the VC (see orgunit.Service.CreateFaculty).
//
// This instance's tenant cache is cleared after the commit so its next request sees the new
// status; other instances see it once their cache entry expires (60 s, internal/server/infra.go).
func (s *Service) GoLive(ctx context.Context, reason string) (View, error) {
	var v View
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.InstitutionGoLive, access.Resource{Type: "tenant"}); err != nil {
			return err
		}
		before, err := s.d.Store.Profile(ctx)
		if err != nil {
			return err
		}
		var checks []Check
		if before.Status == StatusOnboarding { // no point checking a school that can't go live
			if checks, err = s.checks(ctx); err != nil {
				return err
			}
		}
		after, err := before.GoLive(checks)
		if err != nil {
			return err
		}
		// The function only flips a row that is still onboarding, so of two concurrent calls one wins.
		if changed, err := s.d.Store.Activate(ctx); err != nil {
			return err
		} else if !changed {
			return ErrNotOnboarding
		}
		if err := audit.Record(ctx, string(access.InstitutionGoLive), "tenant", after.ID, before, after,
			strings.TrimSpace(reason)); err != nil {
			return err
		}
		v = View{Profile: after, Checks: checks}
		// Going live happens once per tenant, so the aggregate sequence is always 1.
		return outbox.Publish(ctx, WentLive{TenantID: after.ID, Slug: after.Slug, At: s.d.Clock.Now()}, 1)
	})
	if err != nil {
		return View{}, err
	}
	if s.d.Cache != nil {
		s.d.Cache.Forget(v.Profile.ID)
	}
	return v, nil
}

// checks runs the go-live checklist, in a fixed order. Call inside a Tx.
// To add a check: a name in institution.go, a port method, and a line here.
func (s *Service) checks(ctx context.Context) ([]Check, error) {
	list := []struct {
		name string
		run  func(context.Context) (bool, error)
	}{
		{CheckActiveFaculty, s.d.Structure.HasActiveFaculty},
		{CheckActiveDepartment, s.d.Structure.HasActiveDepartment},
		// TODO(M01): {CheckAcademicYearPublished, s.d.Calendar.HasPublishedYear} once years can be published.
	}
	out := make([]Check, 0, len(list))
	for _, c := range list {
		ok, err := c.run(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, Check{Name: c.name, OK: ok})
	}
	return out, nil
}
