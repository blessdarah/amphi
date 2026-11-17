package course

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/ids"
)

type Deps struct {
	Tx          Tx
	Store       Store
	Usage       UsageChecker
	Departments Departments
	Access      access.Authorizer
	Clock       clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Every write follows the same shape inside one transaction:
// load (locked) → access.Require → domain rule → store → audit → outbox.
// If any step fails, nothing is saved, audited or announced.

// Create adds an active course to a department's bank (US-M03-01).
func (s *Service) Create(ctx context.Context, department uuid.UUID, code string, d Details) (Course, error) {
	var c Course
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.CourseManage,
			access.Resource{Type: "course", OrgUnit: &department}); err != nil {
			return err
		}
		if ok, err := s.d.Departments.IsActiveDepartment(ctx, department); err != nil {
			return err
		} else if !ok {
			return ErrUnknownDepartment
		}
		var err error
		if c, err = New(ids.New(), department, code, d, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Insert(ctx, c); err != nil {
			return err
		}
		return s.record(ctx, "course.create", EventCreated, nil, c, "")
	})
	return c, err
}

// Get returns one course. Anyone signed in at the institution can read the course bank (US-M03-08).
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Course, error) {
	if err := signedIn(ctx); err != nil {
		return Course{}, err
	}
	var c Course
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		c, err = s.d.Store.Get(ctx, id)
		return err
	})
	return c, err
}

// CountActiveInDepartment is offered to other modules (orgunit's archive check). Call inside a Tx.
func (s *Service) CountActiveInDepartment(ctx context.Context, department uuid.UUID) (int, error) {
	return s.d.Store.CountActiveInDepartment(ctx, department)
}

// Filter narrows List. Empty fields match everything.
type Filter struct {
	DepartmentID *uuid.UUID
	Status       *Status
	Credits      *int
	Query        string  // code prefix, or part of either title
	After        *string // last code of the previous page
}

type Page struct {
	Items     []Course
	NextAfter *string // pass as Filter.After for the next page; nil on the last page
}

// List searches the course bank by code, title, department, credits or status, ordered by code.
func (s *Service) List(ctx context.Context, f Filter, limit int) (Page, error) {
	if err := signedIn(ctx); err != nil {
		return Page{}, err
	}
	var p Page
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		items, err := s.d.Store.List(ctx, f, limit+1) // one extra row tells us whether there is a next page
		if err != nil {
			return err
		}
		if len(items) > limit {
			items = items[:limit]
			next := items[limit-1].Code
			p.NextAfter = &next
		}
		p.Items = items
		return nil
	})
	return p, err
}

// Update edits an active course. version is the version the caller last read.
func (s *Service) Update(ctx context.Context, id uuid.UUID, version int, ch Changes) (Course, error) {
	return s.change(ctx, id, version, "course.update", EventUpdated, "", func(c *Course, inUse bool) error {
		return c.Edit(ch, inUse, s.d.Clock.Now())
	})
}

// Retire takes a course out of use (US-M03-05).
func (s *Service) Retire(ctx context.Context, id uuid.UUID, version int, reason string) (Course, error) {
	return s.change(ctx, id, version, "course.retire", EventRetired, reason, func(c *Course, _ bool) error {
		return c.Retire(s.d.Clock.Now())
	})
}

// Delete removes a course that no curriculum uses. Its code stays reserved.
func (s *Service) Delete(ctx context.Context, id uuid.UUID, version int) error {
	_, err := s.change(ctx, id, version, "course.delete", EventDeleted, "", func(c *Course, inUse bool) error {
		return c.Delete(inUse, s.d.Clock.Now())
	})
	return err
}

func (s *Service) change(ctx context.Context, id uuid.UUID, version int, action, event, reason string,
	apply func(c *Course, inUse bool) error) (Course, error) {
	var c Course
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.d.Store.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, access.CourseManage,
			access.Resource{Type: "course", ID: c.ID, OrgUnit: &c.DepartmentID}); err != nil {
			return err
		}
		if c.Version != version {
			return ErrStaleVersion
		}
		inUse, err := s.d.Usage.InUse(ctx, c.ID)
		if err != nil {
			return err
		}
		before := c
		if err := apply(&c, inUse); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, c); err != nil {
			return err
		}
		return s.record(ctx, action, event, &before, c, reason)
	})
	return c, err
}

func (s *Service) record(ctx context.Context, action, event string, before *Course, after Course, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "course", after.ID, b, after, reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, changed(event, after), int64(after.Version))
}

func signedIn(ctx context.Context) error {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return apperr.Unauthorized()
	}
	return nil
}
