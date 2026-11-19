package setup

import (
	"context"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
)

// Tx is the transaction runner (implemented by *database.DB).
type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store keeps the progress row (implemented by PGStore).
type Store interface {
	Get(ctx context.Context, lock bool) (Progress, error) // zero Progress when not started
	Save(ctx context.Context, p Progress, oldVersion int) (bool, error)
}

type Deps struct {
	Tx     Tx
	Store  Store
	Access access.Authorizer
	Clock  clock.Clock
}

// Service runs the wizard's progress. Everything needs institution.settings.manage (the system
// administrator, who runs set-up).
type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

func (s *Service) user(ctx context.Context) (actor.Actor, error) {
	a, ok := actor.From(ctx)
	if !ok || a.Kind != actor.KindUser {
		return actor.Actor{}, apperr.Unauthorized()
	}
	return a, access.Require(ctx, s.d.Access, access.InstitutionSettingsManage, access.Resource{Type: "tenant"})
}

// GetProgress reads the progress.
func (s *Service) GetProgress(ctx context.Context) (Progress, error) {
	var p Progress
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if _, err := s.user(ctx); err != nil {
			return err
		}
		var err error
		p, err = s.d.Store.Get(ctx, false)
		return err
	})
	return p, err
}

// Open claims the wizard for the caller (setup.locked if someone else has it).
func (s *Service) Open(ctx context.Context) (Progress, error) {
	return s.change(ctx, "", func(p Progress, a actor.Actor) (Progress, error) {
		return p.Claim(a.UserID, s.d.Clock.Now())
	})
}

// Saved records a saved step.
func (s *Service) Saved(ctx context.Context, step int) (Progress, error) {
	return s.change(ctx, "", func(p Progress, a actor.Actor) (Progress, error) {
		return p.Saved(a.UserID, step, s.d.Clock.Now())
	})
}

// SetFirstYear sets the year the school is set up for, as part of saving step 4.
func (s *Service) SetFirstYear(ctx context.Context, y string) (Progress, error) {
	return s.change(ctx, "", func(p Progress, a actor.Actor) (Progress, error) {
		p, err := p.Claim(a.UserID, s.d.Clock.Now())
		if err != nil {
			return p, err
		}
		return p.SetFirstYear(y)
	})
}

// Exit gives the lock back (Save and exit).
func (s *Service) Exit(ctx context.Context) (Progress, error) {
	return s.change(ctx, "", func(p Progress, a actor.Actor) (Progress, error) {
		return p.Release(a.UserID), nil
	})
}

// Finish closes the wizard. The caller checks the review first (nothing left to fix).
func (s *Service) Finish(ctx context.Context) (Progress, error) {
	return s.change(ctx, "setup.finish", func(p Progress, a actor.Actor) (Progress, error) {
		if _, err := p.Claim(a.UserID, s.d.Clock.Now()); err != nil {
			return p, err
		}
		return p.Finish(s.d.Clock.Now()), nil
	})
}

func (s *Service) change(ctx context.Context, auditAction string, fn func(Progress, actor.Actor) (Progress, error)) (Progress, error) {
	var out Progress
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		a, err := s.user(ctx)
		if err != nil {
			return err
		}
		before, err := s.d.Store.Get(ctx, true)
		if err != nil {
			return err
		}
		after, err := fn(before, a)
		if err != nil {
			return err
		}
		now := s.d.Clock.Now()
		after.Version, after.UpdatedAt, after.UpdatedBy = before.Version+1, &now, &a.UserID
		if ok, err := s.d.Store.Save(ctx, after, before.Version); err != nil {
			return err
		} else if !ok {
			return ErrStaleVersion
		}
		if auditAction != "" {
			if err := audit.Record(ctx, auditAction, "tenant", a.UserID, before, after, ""); err != nil {
				return err
			}
		}
		out, err = s.d.Store.Get(ctx, false) // with the names
		return err
	})
	return out, err
}
