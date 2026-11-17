package programme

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
	Tx          Tx
	Store       Store
	Departments Departments
	Students    Students
	Access      access.Authorizer
	Clock       clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Roles (PRD M02): the HOD (own department) and the faculty's Vice-Dean for programmes
// edit programmes (programme.manage); the Dean approves them (programme.approve).
// Everyone signed in can read them. Every write follows the same shape in one transaction:
// load (locked) → access.Require → domain rule → store → audit → outbox.

// onboardingReason is recorded for programmes created active while the institution is set up.
const onboardingReason = "initial setup: institution onboarding"

// Create adds a programme to a department (US-M02-01). It is a draft for the Dean, unless
// the institution is still onboarding: then its programmes already run, so it is active.
func (s *Service) Create(ctx context.Context, department uuid.UUID, code string, d Details) (Programme, error) {
	var p Programme
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.ProgrammeManage,
			access.Resource{Type: "programme", OrgUnit: &department}); err != nil {
			return err
		}
		if err := s.checkDepartments(ctx, department, d.Contributors); err != nil {
			return err
		}
		var err error
		if p, err = New(ids.New(), department, code, d, onboarding(ctx), s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Insert(ctx, p); err != nil {
			return err
		}
		reason := ""
		if p.Status == StatusActive {
			reason = onboardingReason
		}
		return s.record(ctx, "programme.create", EventCreated, nil, p, reason)
	})
	return p, err
}

// Get returns one programme with its options and contributing departments.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Programme, error) {
	if err := signedIn(ctx); err != nil {
		return Programme{}, err
	}
	var p Programme
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		p, err = s.d.Store.Get(ctx, id)
		return err
	})
	return p, err
}

// Filter narrows List. Empty fields match everything.
type Filter struct {
	DepartmentID *uuid.UUID
	Status       *Status
	Cycle        *Cycle
	Query        string  // code prefix, or part of either name
	After        *string // last code of the previous page
}

type Page struct {
	Items     []Programme
	NextAfter *string
}

// List searches programmes by department, status, cycle, code or name, ordered by code.
func (s *Service) List(ctx context.Context, f Filter, limit int) (Page, error) {
	if err := signedIn(ctx); err != nil {
		return Page{}, err
	}
	var p Page
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		items, err := s.d.Store.List(ctx, f, limit+1)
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

// Update edits a programme (structure only while it is a draft).
func (s *Service) Update(ctx context.Context, id uuid.UUID, version int, c Changes) (Programme, error) {
	return s.change(ctx, id, version, access.ProgrammeManage, "programme.update", EventUpdated, "",
		func(ctx context.Context, p *Programme) error {
			if c.Contributors != nil {
				if err := s.checkDepartments(ctx, p.DepartmentID, *c.Contributors); err != nil {
					return err
				}
			}
			return p.Edit(c, s.d.Clock.Now())
		})
}

// Activate is the Dean's approval: a draft opens for intake, or a closed programme reopens.
func (s *Service) Activate(ctx context.Context, id uuid.UUID, version int) (Programme, error) {
	return s.change(ctx, id, version, access.ProgrammeApprove, "programme.activate", EventActivated, "",
		func(_ context.Context, p *Programme) error { return p.Activate(s.d.Clock.Now()) })
}

// Close stops new intake; current students carry on.
func (s *Service) Close(ctx context.Context, id uuid.UUID, version int, reason string) (Programme, error) {
	return s.change(ctx, id, version, access.ProgrammeApprove, "programme.close", EventClosed, reason,
		func(_ context.Context, p *Programme) error { return p.Close(s.d.Clock.Now()) })
}

// Retire ends a programme once no student is still studying in it.
func (s *Service) Retire(ctx context.Context, id uuid.UUID, version int, reason string) (Programme, error) {
	return s.change(ctx, id, version, access.ProgrammeApprove, "programme.retire", EventRetired, reason,
		func(ctx context.Context, p *Programme) error {
			n, err := s.d.Students.CurrentInProgramme(ctx, p.ID) // ctx is the transaction's
			if err != nil {
				return err
			}
			return p.Retire(n, s.d.Clock.Now())
		})
}

// Delete removes a draft that never went active.
func (s *Service) Delete(ctx context.Context, id uuid.UUID, version int) error {
	return s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		p, err := s.d.Store.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, access.ProgrammeManage,
			access.Resource{Type: "programme", ID: p.ID, OrgUnit: &p.DepartmentID}); err != nil {
			return err
		}
		if p.Version != version {
			return ErrStaleVersion
		}
		if err := p.CanDelete(); err != nil {
			return err
		}
		if err := s.d.Store.Delete(ctx, p); err != nil {
			return err
		}
		// The row is gone; the event still needs the next sequence number (outbox is unique per aggregate).
		gone := p
		gone.Version++
		return s.record(ctx, "programme.delete", EventDeleted, &p, gone, "")
	})
}

// CountOpenInDepartment is offered to other modules (orgunit's archive check, BR-FND-002). Call inside a Tx.
func (s *Service) CountOpenInDepartment(ctx context.Context, department uuid.UUID) (int, error) {
	return s.d.Store.CountOpenInDepartment(ctx, department)
}

func (s *Service) change(ctx context.Context, id uuid.UUID, version int, act access.Action, action, event, reason string,
	apply func(ctx context.Context, p *Programme) error) (Programme, error) {
	var p Programme
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if p, err = s.d.Store.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if err := access.Require(ctx, s.d.Access, act,
			access.Resource{Type: "programme", ID: p.ID, OrgUnit: &p.DepartmentID}); err != nil {
			return err
		}
		if p.Version != version {
			return ErrStaleVersion
		}
		before := p
		if err := apply(ctx, &p); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, p); err != nil {
			return err
		}
		return s.record(ctx, action, event, &before, p, reason)
	})
	return p, err
}

// checkDepartments: the owner and every contributor must be active departments.
func (s *Service) checkDepartments(ctx context.Context, owner uuid.UUID, contributors []uuid.UUID) error {
	for _, id := range append([]uuid.UUID{owner}, contributors...) {
		ok, err := s.d.Departments.IsActiveDepartment(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return &apperr.Error{Code: ErrUnknownDepartment.Code, Status: ErrUnknownDepartment.Status,
				Params: map[string]any{"departmentId": id}}
		}
	}
	return nil
}

func (s *Service) record(ctx context.Context, action, event string, before *Programme, after Programme, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "programme", after.ID, b, after, reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, changed(event, after), int64(after.Version))
}

func onboarding(ctx context.Context) bool {
	t, _ := tenancy.From(ctx)
	return t.Status == tenancy.StatusOnboarding
}

func signedIn(ctx context.Context) error {
	if a, ok := actor.From(ctx); !ok || a.Kind != actor.KindUser {
		return apperr.Unauthorized()
	}
	return nil
}
