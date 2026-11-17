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
	"unisys/internal/tenancy"
)

type Deps struct {
	Tx         Tx
	Store      Store
	Courses    CourseCounter
	Programmes ProgrammeCounter
	Access     access.Authorizer
	Clock      clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Every write follows the same shape inside one transaction:
// load (locked) → access.Require → domain rule → store → audit → outbox.

// kind says which units an endpoint deals with, so /departments/{id} never exposes a
// faculty and /faculties/{id} never exposes a department.
type kind func(Unit) bool

var (
	departments kind = func(u Unit) bool { return u.Type == TypeDepartment }
	faculties   kind = Unit.IsFaculty
)

// ---------- faculties and schools ----------

// onboardingReason is recorded in the audit log for units created during set-up.
const onboardingReason = "initial setup: institution onboarding"

// CreateFaculty adds a faculty or school (US-M01-05). What it creates depends on where the
// institution is in its life (tenant status):
//   - onboarding: the structure already exists in real life, so the faculty is active
//     straight away and the audit log says why. This is how a university is first loaded.
//   - active: it is a structural change, so it is a proposal for the VC (State Machines §2.3).
//
// The rule follows the tenant, not the request, so a live institution can't skip approval.
func (s *Service) CreateFaculty(ctx context.Context, typ Type, code, nameEN, nameFR string) (Unit, error) {
	var u Unit
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage, access.Resource{Type: "org_unit"}); err != nil {
			return err
		}
		var err error
		if t, _ := tenancy.From(ctx); t.Status == tenancy.StatusOnboarding {
			if u, err = EstablishedFaculty(ids.New(), typ, code, nameEN, nameFR, s.d.Clock.Now()); err != nil {
				return err
			}
			if err := s.d.Store.Insert(ctx, u); err != nil {
				return err
			}
			return s.record(ctx, "orgunit.create", EventCreated, nil, u, onboardingReason)
		}
		if u, err = NewFaculty(ids.New(), typ, code, nameEN, nameFR, userID(ctx), s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Insert(ctx, u); err != nil {
			return err
		}
		return s.record(ctx, "orgunit.propose", EventCreated, nil, u, "")
	})
	return u, err
}

// GetFaculty returns one faculty or school, in any status.
func (s *Service) GetFaculty(ctx context.Context, id uuid.UUID) (Unit, error) {
	return s.get(ctx, id, faculties)
}

// ListFaculties searches faculties and schools, ordered by code. Filter.Types narrows to one of them.
func (s *Service) ListFaculties(ctx context.Context, f Filter, limit int) (Page, error) {
	if len(f.Types) == 0 {
		f.Types = []Type{TypeFaculty, TypeSchool}
	}
	f.ParentID = nil
	return s.list(ctx, f, limit)
}

// RenameFaculty changes the names of an active or proposed faculty.
func (s *Service) RenameFaculty(ctx context.Context, id uuid.UUID, version int, nameEN, nameFR *string) (Unit, error) {
	return s.change(ctx, id, version, faculties, access.OrgUnitManage, "orgunit.rename", EventRenamed, "",
		func(_ context.Context, u *Unit) error { return u.Rename(nameEN, nameFR, s.d.Clock.Now()) })
}

// ApproveFaculty is the VC's approval of a proposal: the faculty becomes active.
func (s *Service) ApproveFaculty(ctx context.Context, id uuid.UUID, version int) (Unit, error) {
	return s.change(ctx, id, version, faculties, access.OrgUnitApprove, "orgunit.approve", EventApproved, "",
		func(ctx context.Context, u *Unit) error { return u.Approve(userID(ctx), s.d.Clock.Now()) })
}

// RefuseFaculty is the VC's refusal of a proposal. The code can then be proposed again.
func (s *Service) RefuseFaculty(ctx context.Context, id uuid.UUID, version int, reason string) (Unit, error) {
	return s.change(ctx, id, version, faculties, access.OrgUnitApprove, "orgunit.refuse", EventRefused, reason,
		func(ctx context.Context, u *Unit) error { return u.Refuse(userID(ctx), reason, s.d.Clock.Now()) })
}

// ArchiveFaculty takes a faculty out of use once none of its departments is active.
func (s *Service) ArchiveFaculty(ctx context.Context, id uuid.UUID, version int, reason string) (Unit, error) {
	return s.change(ctx, id, version, faculties, access.OrgUnitManage, "orgunit.archive", EventArchived, reason,
		func(ctx context.Context, u *Unit) error {
			n, err := s.d.Store.CountActiveChildren(ctx, u.ID) // ctx is the transaction's
			if err != nil {
				return err
			}
			return u.Archive(Usage{ActiveDepartments: n}, s.d.Clock.Now())
		})
}

// ---------- departments ----------

// CreateDepartment adds an active department under an active faculty or school (US-M01-05).
func (s *Service) CreateDepartment(ctx context.Context, faculty uuid.UUID, code, nameEN, nameFR string) (Unit, error) {
	var u Unit
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.OrgUnitManage, access.Resource{Type: "org_unit"}); err != nil {
			return err
		}
		parent, err := s.d.Store.GetForUpdate(ctx, faculty) // locked so it can't be archived meanwhile
		if err == ErrNotFound || (err == nil && (parent.Status != StatusActive || !parent.IsFaculty())) {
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
	return s.get(ctx, id, departments)
}

// ListDepartments searches departments by faculty, status, code or name, ordered by code.
func (s *Service) ListDepartments(ctx context.Context, f Filter, limit int) (Page, error) {
	f.Types = []Type{TypeDepartment}
	return s.list(ctx, f, limit)
}

// RenameDepartment changes a department's names. Moving it to another faculty is a dated,
// approved change (BR-FND-003) and is not done here.
func (s *Service) RenameDepartment(ctx context.Context, id uuid.UUID, version int, nameEN, nameFR *string) (Unit, error) {
	return s.change(ctx, id, version, departments, access.OrgUnitManage, "orgunit.rename", EventRenamed, "",
		func(_ context.Context, u *Unit) error { return u.Rename(nameEN, nameFR, s.d.Clock.Now()) })
}

// ArchiveDepartment takes a department out of use once it owns no active courses (US-M01-08).
func (s *Service) ArchiveDepartment(ctx context.Context, id uuid.UUID, version int, reason string) (Unit, error) {
	return s.change(ctx, id, version, departments, access.OrgUnitManage, "orgunit.archive", EventArchived, reason,
		func(ctx context.Context, u *Unit) error {
			courses, err := s.d.Courses.ActiveCourses(ctx, u.ID) // ctx is the transaction's
			if err != nil {
				return err
			}
			programmes, err := s.d.Programmes.OpenProgrammes(ctx, u.ID)
			if err != nil {
				return err
			}
			return u.Archive(Usage{ActiveCourses: courses, OpenProgrammes: programmes}, s.d.Clock.Now())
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

// UnitKind is offered to other modules (roles' scope check): the type of an active unit,
// and false when the id is not an active unit. Call inside a Tx.
func (s *Service) UnitKind(ctx context.Context, id uuid.UUID) (Type, bool, error) {
	u, err := s.d.Store.Get(ctx, id)
	if err == ErrNotFound {
		return "", false, nil
	}
	if err != nil || u.Status != StatusActive {
		return "", false, err
	}
	return u.Type, true, nil
}

// ---------- shared ----------

// Filter narrows List. Empty fields match everything.
type Filter struct {
	Types    []Type
	ParentID *uuid.UUID
	Status   *Status
	Query    string  // code prefix, or part of either name
	After    *string // last code of the previous page
}

type Page struct {
	Items     []Unit
	NextAfter *string // pass as Filter.After for the next page; nil on the last page
}

func (s *Service) get(ctx context.Context, id uuid.UUID, k kind) (Unit, error) {
	if err := signedIn(ctx); err != nil {
		return Unit{}, err
	}
	var u Unit
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		u, err = s.load(ctx, id, k, false)
		return err
	})
	return u, err
}

func (s *Service) list(ctx context.Context, f Filter, limit int) (Page, error) {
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

func (s *Service) change(ctx context.Context, id uuid.UUID, version int, k kind, act access.Action,
	action, event, reason string, apply func(ctx context.Context, u *Unit) error) (Unit, error) {
	var u Unit
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if u, err = s.load(ctx, id, k, true); err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, act,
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

// load reads a unit (locking it for a change) and reports a unit of the wrong kind as not found.
func (s *Service) load(ctx context.Context, id uuid.UUID, k kind, lock bool) (Unit, error) {
	get := s.d.Store.Get
	if lock {
		get = s.d.Store.GetForUpdate
	}
	u, err := get(ctx, id)
	if err == nil && !k(u) {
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

func userID(ctx context.Context) uuid.UUID {
	a, _ := actor.From(ctx)
	return a.UserID
}
