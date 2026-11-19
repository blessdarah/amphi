package roles

import (
	"context"
	"time"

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
	Tx     Tx
	Store  Store
	Units  Units
	Access access.Authorizer
	Clock  clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Who may do what (A-02):
//   - role.assign (system administrator only): grant, change and revoke every role.
//   - role.read (system administrator, registrar, Vice-Chancellor): see everyone's
//     assignments and the people list. Anyone may see their own assignments.
//   - Nobody grants, changes or revokes their own assignments.

// Assign grants a role over a scope to a person with an account.
func (s *Service) Assign(ctx context.Context, user uuid.UUID, roleKey string, scopeID *uuid.UUID,
	validFrom, validTo *time.Time, acting bool, reason string) (Assignment, error) {
	var a Assignment
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		role, ok := Lookup(roleKey)
		if !ok {
			return &apperr.Error{Code: ErrUnknownRole.Code, Status: ErrUnknownRole.Status, Params: map[string]any{"role": roleKey}}
		}
		if err := access.Require(ctx, s.d.Access, access.RoleAssign,
			access.Resource{Type: "role_assignment", OrgUnit: scopeID}); err != nil {
			return err
		}
		p, err := s.d.Store.User(ctx, user)
		if err != nil {
			return err
		}
		if !p.Active {
			return ErrUnknownUser
		}
		if scopeID != nil && role.Scope != ScopeInstitution {
			scope, ok, err := s.d.Units.ActiveUnitScope(ctx, *scopeID)
			if err != nil {
				return err
			}
			if !ok || scope != role.Scope {
				return &apperr.Error{Code: ErrWrongScope.Code, Status: ErrWrongScope.Status,
					Params: map[string]any{"role": role.Key, "expected": role.Scope}}
			}
		}
		if a, err = New(ids.New(), user, userID(ctx), role, scopeID, validFrom, validTo, acting, reason, s.d.Clock.Now()); err != nil {
			return err
		}
		if held, err := s.d.Store.Overlaps(ctx, a); err != nil {
			return err
		} else if held {
			return ErrAlreadyHeld
		}
		if err := s.d.Store.Insert(ctx, a); err != nil {
			return err
		}
		return s.record(ctx, "role.assign", EventAssigned, nil, a, a.Reason)
	})
	return a, err
}

// Get returns one assignment: your own, or anyone's with role.read.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Assignment, error) {
	if err := signedIn(ctx); err != nil {
		return Assignment{}, err
	}
	var a Assignment
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		if a, err = s.d.Store.Get(ctx, id); err != nil {
			return err
		}
		if a.UserID == userID(ctx) {
			return nil
		}
		return access.Require(ctx, s.d.Access, access.RoleRead, access.Resource{Type: "role_assignment", ID: a.ID})
	})
	return a, err
}

// Filter narrows List. Empty fields match everything.
type Filter struct {
	UserID  *uuid.UUID
	Role    string
	ScopeID *uuid.UUID
	State   string     // scheduled, active, expired, revoked, current
	Roles   []string   // only these roles (Holders only); nil: any
	Before  *uuid.UUID // last id of the previous page (newest first)
}

type Page struct {
	Items      []Assignment
	NextBefore *uuid.UUID
}

// List finds assignments by person, role, unit or state, newest first. Anyone may list
// their own (UserID = themselves); listing others needs role.read.
func (s *Service) List(ctx context.Context, f Filter, limit int) (Page, error) {
	if err := signedIn(ctx); err != nil {
		return Page{}, err
	}
	var p Page
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if f.UserID == nil || *f.UserID != userID(ctx) {
			if err := access.Require(ctx, s.d.Access, access.RoleRead, access.Resource{Type: "role_assignment"}); err != nil {
				return err
			}
		}
		items, err := s.d.Store.List(ctx, f, s.d.Clock.Now(), limit+1)
		if err != nil {
			return err
		}
		if len(items) > limit {
			items = items[:limit]
			next := items[limit-1].ID
			p.NextBefore = &next
		}
		p.Items = items
		return nil
	})
	return p, err
}

// ChangeEnd sets a new end date on a current assignment (nil removes it, except for acting roles).
func (s *Service) ChangeEnd(ctx context.Context, id uuid.UUID, version int, validTo *time.Time) (Assignment, error) {
	return s.change(ctx, id, version, "role.change_end", EventChanged, "", func(ctx context.Context, a *Assignment, _ Role) error {
		return a.ChangeEnd(validTo, userID(ctx), s.d.Clock.Now())
	})
}

// Revoke ends a current assignment now. The last current holder of a critical role
// (system administrator, Vice-Chancellor, registrar, bursar) can't be revoked.
func (s *Service) Revoke(ctx context.Context, id uuid.UUID, version int, reason string) (Assignment, error) {
	return s.change(ctx, id, version, "role.revoke", EventRevoked, reason, func(ctx context.Context, a *Assignment, r Role) error {
		if r.Critical && a.StateAt(s.d.Clock.Now()) == StateActive {
			n, err := s.d.Store.CountOtherCurrentHolders(ctx, a.Role, a.ID, s.d.Clock.Now())
			if err != nil {
				return err
			}
			if n == 0 {
				return ErrLastHolder
			}
		}
		return a.Revoke(userID(ctx), reason, s.d.Clock.Now())
	})
}

// EndAllFor revokes every current assignment of a user whose account is being deactivated
// (A-02: "person leaves → all assignments end the same day"). Offered to the staff module;
// call inside its transaction, after it checked staff.manage. Refuses with role.last_holder
// when the person is the last current holder of a critical role: appoint someone else first.
func (s *Service) EndAllFor(ctx context.Context, user uuid.UUID, reason string) (int, error) {
	now := s.d.Clock.Now()
	current, err := s.d.Store.List(ctx, Filter{UserID: &user, State: "current"}, now, 1000)
	if err != nil {
		return 0, err
	}
	for _, a := range current {
		before := a
		if r, ok := Lookup(a.Role); ok && r.Critical && a.StateAt(now) == StateActive {
			n, err := s.d.Store.CountOtherCurrentHolders(ctx, a.Role, a.ID, now)
			if err != nil {
				return 0, err
			}
			if n == 0 {
				return 0, &apperr.Error{Code: ErrLastHolder.Code, Status: ErrLastHolder.Status, Params: map[string]any{"role": a.Role}}
			}
		}
		if err := a.Revoke(userID(ctx), reason, now); err != nil {
			return 0, err
		}
		if err := s.d.Store.Update(ctx, a); err != nil {
			return 0, err
		}
		if err := s.record(ctx, "role.revoke", EventRevoked, &before, a, reason); err != nil {
			return 0, err
		}
	}
	return len(current), nil
}

// People lists people with an account, for choosing whom to appoint. Needs role.read.
func (s *Service) People(ctx context.Context, query string, after *uuid.UUID, limit int) ([]Person, *uuid.UUID, error) {
	if err := signedIn(ctx); err != nil {
		return nil, nil, err
	}
	var out []Person
	var next *uuid.UUID
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.RoleRead, access.Resource{Type: "user"}); err != nil {
			return err
		}
		people, err := s.d.Store.Users(ctx, query, after, limit+1)
		if err != nil {
			return err
		}
		if len(people) > limit {
			people = people[:limit]
			n := people[limit-1].UserID
			next = &n
		}
		out = people
		return nil
	})
	return out, next, err
}

func (s *Service) change(ctx context.Context, id uuid.UUID, version int, action, event, reason string,
	apply func(ctx context.Context, a *Assignment, r Role) error) (Assignment, error) {
	var a Assignment
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if a, err = s.d.Store.GetForUpdate(ctx, id); err != nil {
			return err
		}
		role, ok := Lookup(a.Role)
		if !ok { // granted outside the catalogue (e.g. student, adviser): not managed here
			role = Role{Key: a.Role, Scope: a.Scope, Critical: true}
		}
		if err := access.Require(ctx, s.d.Access, access.RoleAssign,
			access.Resource{Type: "role_assignment", ID: a.ID, OrgUnit: a.ScopeID}); err != nil {
			return err
		}
		if a.Version != version {
			return ErrStaleVersion
		}
		before := a
		if err := apply(ctx, &a, role); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, a); err != nil {
			return err
		}
		return s.record(ctx, action, event, &before, a, reason)
	})
	return a, err
}

func (s *Service) record(ctx context.Context, action, event string, before *Assignment, after Assignment, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "role_assignment", after.ID, b, after, reason); err != nil {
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
