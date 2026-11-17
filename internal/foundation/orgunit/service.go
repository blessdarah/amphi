package orgunit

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
	Tx      Tx
	Store   Store
	Courses CourseCounter
	Access  access.Authorizer
	Clock   clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Every write follows the same shape inside one transaction:
// load (locked) → access.Require → domain rule → store → audit → outbox.

// CreateDepartment adds an active department under an active faculty or school (US-M01-05).
func (s *Service) CreateDepartment(ctx context.Context, faculty uuid.UUID, code, nameEN, nameFR string) (Unit, error) {
	var u Unit
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage, access.Resource{Type: "org_unit"}); err != nil {
			return err
		}
		parent, err := s.d.Store.GetForUpdate(ctx, faculty) // locked so it can't be archived meanwhile
		if err == ErrNotFound || (err == nil && (parent.Status != StatusActive ||
			(parent.Type != TypeFaculty && parent.Type != TypeSchool))) {
			return ErrUnknownFaculty
		} else if err != nil {
			return err
		}
		if u, err = NewDepartment(ids.New(), faculty, code, nameEN, nameFR, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Insert(ctx, u); err != nil {
			return err
		}
		return s.record(ctx, "orgunit.create", EventCreated, nil, u, "")
	})
	return u, err
}

// GetDepartment returns one department. Anyone signed in at the institution can browse the structure (US-M01-10).
func (s *Service) GetDepartment(ctx context.Context, id uuid.UUID) (Unit, error) {
	if err := signedIn(ctx); err != nil {
		return Unit{}, err
	}
	var u Unit
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		u, err = s.department(ctx, id, false)
		return err
	})
	return u, err
}

// Filter narrows List. Empty fields match everything.
type Filter struct {
	Type     Type
	ParentID *uuid.UUID
	Status   *Status
	Query    string  // code prefix, or part of either name
	After    *string // last code of the previous page
}

type Page struct {
	Items     []Unit
	NextAfter *string // pass as Filter.After for the next page; nil on the last page
}

// ListDepartments searches departments by faculty, status, code or name, ordered by code.
func (s *Service) ListDepartments(ctx context.Context, f Filter, limit int) (Page, error) {
	if err := signedIn(ctx); err != nil {
		return Page{}, err
	}
	f.Type = TypeDepartment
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

// RenameDepartment changes a department's names. Moving it to another faculty is a dated,
// approved change (BR-FND-003) and is not done here.
func (s *Service) RenameDepartment(ctx context.Context, id uuid.UUID, version int, nameEN, nameFR *string) (Unit, error) {
	return s.change(ctx, id, version, "orgunit.rename", EventRenamed, "", func(_ context.Context, u *Unit) error {
		return u.Rename(nameEN, nameFR, s.d.Clock.Now())
	})
}

// ArchiveDepartment takes a department out of use once it owns no active courses (US-M01-08).
func (s *Service) ArchiveDepartment(ctx context.Context, id uuid.UUID, version int, reason string) (Unit, error) {
	return s.change(ctx, id, version, "orgunit.archive", EventArchived, reason, func(ctx context.Context, u *Unit) error {
		n, err := s.d.Courses.ActiveCourses(ctx, u.ID) // ctx is the transaction's
		if err != nil {
			return err
		}
		return u.Archive(n, s.d.Clock.Now())
	})
}

// IsActiveDepartment is offered to other modules (course's department check). Call inside a Tx.
func (s *Service) IsActiveDepartment(ctx context.Context, id uuid.UUID) (bool, error) {
	u, err := s.d.Store.Get(ctx, id)
	if err == ErrNotFound {
		return false, nil
	}
	return err == nil && u.Type == TypeDepartment && u.Status == StatusActive, err
}

func (s *Service) change(ctx context.Context, id uuid.UUID, version int, action, event, reason string,
	apply func(ctx context.Context, u *Unit) error) (Unit, error) {
	var u Unit
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if u, err = s.department(ctx, id, true); err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage,
			access.Resource{Type: "org_unit", ID: u.ID, OrgUnit: &u.ID}); err != nil {
			return err
		}
		if u.Version != version {
			return ErrStaleVersion
		}
		before := u
		if err := apply(ctx, &u); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, u); err != nil {
			return err
		}
		return s.record(ctx, action, event, &before, u, reason)
	})
	return u, err
}

// department loads a unit and reports any non-department as not found, so
// /departments/{id} never exposes a faculty.
func (s *Service) department(ctx context.Context, id uuid.UUID, lock bool) (Unit, error) {
	get := s.d.Store.Get
	if lock {
		get = s.d.Store.GetForUpdate
	}
	u, err := get(ctx, id)
	if err == nil && u.Type != TypeDepartment {
		return Unit{}, ErrNotFound
	}
	return u, err
}

func (s *Service) record(ctx context.Context, action, event string, before *Unit, after Unit, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "org_unit", after.ID, b, after, reason); err != nil {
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
