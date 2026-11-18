package campus

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/ids"
	"unisys/internal/tenancy"
)

type Deps struct {
	Tx     Tx
	Store  Store
	Units  Units
	Access access.Authorizer
	Clock  clock.Clock
}

// Service manages campuses (A-01 step 2). Who:
//   - campus.manage (the system administrator): create, edit, archive, reactivate;
//   - orgunit.manage (the registrar): which campuses a unit is on (A-03);
//   - anyone signed in reads both.
type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// MaxUnitCampuses bounds one unit's list.
const MaxUnitCampuses = 20

func (s *Service) Create(ctx context.Context, code string, in Input) (Campus, error) {
	var c Campus
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.CampusManage); err != nil {
			return err
		}
		tz := clock.Douala.String()
		if t, ok := tenancy.From(ctx); ok && t.TimeZone != nil {
			tz = t.TimeZone.String()
		}
		var err error
		if c, err = New(ids.New(), code, in, tz, s.d.Clock.Now()); err != nil {
			return err
		}
		if c.IsMain, err = s.d.Store.HasMain(ctx); err != nil { // the first campus is the main one
			return err
		}
		c.IsMain = !c.IsMain
		if err := s.d.Store.Insert(ctx, c); err != nil {
			return err
		}
		return s.record(ctx, "campus.create", EventCreated, nil, c, "")
	})
	return c, err
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (Campus, error) {
	var c Campus
	err := s.read(ctx, func(ctx context.Context) error {
		var err error
		c, err = s.d.Store.Get(ctx, id, false)
		return err
	})
	return c, err
}

func (s *Service) List(ctx context.Context, status *Status) ([]Campus, error) {
	var out []Campus
	err := s.read(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.d.Store.List(ctx, status)
		return err
	})
	return out, err
}

// Edit changes names, town or time zone. An edit that changes nothing writes nothing.
func (s *Service) Edit(ctx context.Context, id uuid.UUID, version int, nameEN, nameFR, town, tz *string) (Campus, error) {
	return s.change(ctx, id, version, "campus.update", EventChanged, "", func(c *Campus) (bool, error) {
		return c.Edit(nameEN, nameFR, town, tz)
	})
}

func (s *Service) Archive(ctx context.Context, id uuid.UUID, version int, reason string) (Campus, error) {
	return s.change(ctx, id, version, "campus.archive", EventArchived, reason, func(c *Campus) (bool, error) {
		return true, c.Archive(time.Now())
	})
}

func (s *Service) Reactivate(ctx context.Context, id uuid.UUID, version int) (Campus, error) {
	return s.change(ctx, id, version, "campus.reactivate", EventReactivated, "", func(c *Campus) (bool, error) {
		return true, c.Reactivate()
	})
}

// MakeMain makes a campus the main one (A-01 step 3); the one that was main stops being main.
func (s *Service) MakeMain(ctx context.Context, id uuid.UUID, version int) (Campus, error) {
	var c Campus
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.d.Store.Get(ctx, id, true); err != nil {
			return err
		}
		if err := s.require(ctx, access.CampusManage); err != nil {
			return err
		}
		if c.Version != version {
			return ErrStaleVersion
		}
		if c.IsMain {
			return nil
		}
		if err := c.CanBeMain(); err != nil {
			return err
		}
		before := c
		if _, err := s.d.Store.MakeMain(ctx, c); err != nil {
			return err
		}
		c.IsMain, c.Version = true, c.Version+1
		return s.record(ctx, "campus.make_main", EventChanged, &before, c, "")
	})
	return c, err
}

// UnitCampuses lists the campuses a unit is on.
func (s *Service) UnitCampuses(ctx context.Context, unit uuid.UUID) ([]Campus, error) {
	var out []Campus
	err := s.read(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.d.Store.UnitCampuses(ctx, unit)
		return err
	})
	return out, err
}

// SetUnitCampuses replaces the campuses an active unit is on. Each must exist and be active,
// unless the unit is already on it. An empty list takes the unit off every campus.
func (s *Service) SetUnitCampuses(ctx context.Context, unit uuid.UUID, campusIDs []uuid.UUID) ([]Campus, error) {
	slices.SortFunc(campusIDs, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	campusIDs = slices.Compact(campusIDs)
	if len(campusIDs) > MaxUnitCampuses {
		return nil, invalid("campusIds", "at most 20")
	}
	var out []Campus
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage, access.Resource{Type: "org_unit", OrgUnit: &unit}); err != nil {
			return err
		}
		ok, err := s.d.Units.IsActiveUnit(ctx, unit)
		if err != nil {
			return err
		}
		if !ok {
			return ErrUnknownUnit
		}
		before, err := s.d.Store.UnitCampuses(ctx, unit)
		if err != nil {
			return err
		}
		current := make([]uuid.UUID, 0, len(before))
		for _, c := range before {
			current = append(current, c.ID)
		}
		chosen := make([]Campus, 0, len(campusIDs))
		for _, id := range campusIDs {
			c, err := s.d.Store.Get(ctx, id, false)
			if err != nil {
				return err
			}
			chosen = append(chosen, c)
		}
		if err := CheckForUnit(chosen, current); err != nil {
			return err
		}
		if err := s.d.Store.SetUnitCampuses(ctx, unit, campusIDs); err != nil {
			return err
		}
		if out, err = s.d.Store.UnitCampuses(ctx, unit); err != nil {
			return err
		}
		return audit.Record(ctx, "orgunit.campuses", "org_unit", unit, codes(before), codes(out), "")
	})
	return out, err
}

// IsActiveCampus is offered to other modules. Call inside a Tx.
func (s *Service) IsActiveCampus(ctx context.Context, id uuid.UUID) (bool, error) {
	c, err := s.d.Store.Get(ctx, id, false)
	if err == ErrNotFound {
		return false, nil
	}
	return err == nil && c.Status == StatusActive, err
}

// ---------- shared ----------

func (s *Service) change(ctx context.Context, id uuid.UUID, version int, action, event, reason string,
	apply func(c *Campus) (bool, error)) (Campus, error) {
	var c Campus
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.d.Store.Get(ctx, id, true); err != nil {
			return err
		}
		if err := s.require(ctx, access.CampusManage); err != nil {
			return err
		}
		if c.Version != version {
			return ErrStaleVersion
		}
		before := c
		changed, err := apply(&c)
		if err != nil || !changed {
			return err
		}
		if err := s.d.Store.Update(ctx, c); err != nil {
			return err
		}
		return s.record(ctx, action, event, &before, c, reason)
	})
	return c, err
}

func (s *Service) read(ctx context.Context, fn func(ctx context.Context) error) error {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return apperr.Unauthorized()
	}
	return s.d.Tx.ReadTx(ctx, fn)
}

func (s *Service) require(ctx context.Context, act access.Action) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "campus"})
}

func (s *Service) record(ctx context.Context, action, event string, before *Campus, after Campus, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "campus", after.ID, b, after, reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, Event{Type: event, CampusID: after.ID, Code: after.Code, Status: after.Status,
		TimeZone: after.TimeZone, Version: after.Version}, int64(after.Version))
}

func codes(cs []Campus) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Code)
	}
	return out
}
