package staff

import (
	"context"
	"errors"
	"log/slog"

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
	Tx       Tx
	Store    Store
	Identity IdentityProvider
	Roles    Roles
	Access   access.Authorizer
	Clock    clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Who (A-04, with the roles decision of 17 Nov 2026): staff.manage, the system administrator
// only, invites and changes accounts. staff.read (system administrator, registrar,
// Vice-Chancellor, Director of HR) lists and reads them. Nobody suspends, reactivates or
// deactivates their own account.
//
// The identity provider is called over the network. Inviting creates the login first, then
// saves the account, and deletes the login again if saving fails; the invite email goes
// last and its failure doesn't undo the account (resend it). Other changes call the
// provider inside the transaction, after the row is saved, so a provider failure rolls the
// change back.

// Invited is the result of an invite: the account, and whether the invite email went out.
type Invited struct {
	Member     Member
	InviteSent bool
}

// Invite creates a staff member's account and sends them the invite (A-04).
func (s *Service) Invite(ctx context.Context, d Details) (Invited, error) {
	realm := tenantSlug(ctx)
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.StaffManage, access.Resource{Type: "staff"}); err != nil {
			return err
		}
		var err error
		if d, err = d.Check(); err != nil {
			return err
		}
		return s.checkUnique(ctx, d.StaffNumber, d.Email, uuid.Nil)
	})
	if err != nil {
		return Invited{}, err
	}

	subject, err := s.d.Identity.CreateLogin(ctx, realm, login(d))
	if err != nil {
		return Invited{}, providerError(err)
	}

	var m Member
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		var err error
		if m, err = New(ids.New(), ids.New(), subject, d, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Insert(ctx, m); err != nil {
			return err
		}
		return s.record(ctx, "staff.invite", EventInvited, nil, m, "")
	})
	if err != nil {
		if derr := s.d.Identity.DeleteLogin(ctx, realm, subject); derr != nil {
			slog.ErrorContext(ctx, "staff: login left at the identity provider after a failed save",
				"realm", realm, "subject", subject, "err", derr)
		}
		return Invited{}, err
	}

	sent := true
	if err := s.d.Identity.SendInvite(ctx, realm, subject, InviteLifetime); err != nil {
		slog.WarnContext(ctx, "staff: invite email not sent; resend it", "user", m.UserID, "err", err)
		sent = false
	}
	return Invited{Member: m, InviteSent: sent}, nil
}

// Get returns one staff member.
func (s *Service) Get(ctx context.Context, userID uuid.UUID) (Member, error) {
	var m Member
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.StaffRead, access.Resource{Type: "staff"}); err != nil {
			return err
		}
		var err error
		m, err = s.d.Store.Get(ctx, userID)
		return err
	})
	return m, err
}

// Filter narrows List. Empty fields match everything.
type Filter struct {
	Status   Status
	Contract Contract
	Query    string  // part of a name or email, or a staff number prefix
	After    *Member // last member of the previous page (ordered by family name, given names)
}

type Page struct {
	Items []Member
	Next  *Member
}

// List finds staff by status, contract or name, ordered by family name.
func (s *Service) List(ctx context.Context, f Filter, limit int) (Page, error) {
	var p Page
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.StaffRead, access.Resource{Type: "staff"}); err != nil {
			return err
		}
		items, err := s.d.Store.List(ctx, f, limit+1)
		if err != nil {
			return err
		}
		if len(items) > limit {
			items = items[:limit]
			last := items[limit-1]
			p.Next = &last
		}
		p.Items = items
		return nil
	})
	return p, err
}

// Update edits a staff member's details; the login follows when its fields change.
func (s *Service) Update(ctx context.Context, userID uuid.UUID, version int, c Changes) (Member, error) {
	return s.change(ctx, userID, version, "staff.update", EventUpdated, "",
		func(ctx context.Context, m *Member) error {
			before := *m
			if err := m.Edit(c); err != nil {
				return err
			}
			number, email := "", ""
			if m.StaffNumber != before.StaffNumber {
				number = m.StaffNumber
			}
			if m.Email != before.Email {
				email = m.Email
			}
			return s.checkUnique(ctx, number, email, m.PersonID)
		},
		func(ctx context.Context, before, m Member) error {
			if !m.LoginChanged(before) {
				return nil
			}
			return s.d.Identity.UpdateLogin(ctx, tenantSlug(ctx), m.Subject, login(details(m)))
		})
}

// ResendInvite sends an invited member a fresh link (A-04 "Invites pending").
func (s *Service) ResendInvite(ctx context.Context, userID uuid.UUID, version int) (Member, error) {
	return s.change(ctx, userID, version, "staff.resend_invite", EventInvited, "",
		func(_ context.Context, m *Member) error { return m.ResendInvite(s.d.Clock.Now()) },
		func(ctx context.Context, _, m Member) error {
			return s.d.Identity.SendInvite(ctx, tenantSlug(ctx), m.Subject, InviteLifetime)
		})
}

// Suspend stops an account from signing in for now; roles are kept.
func (s *Service) Suspend(ctx context.Context, userID uuid.UUID, version int, reason string) (Member, error) {
	return s.change(ctx, userID, version, "staff.suspend", EventSuspended, reason,
		func(ctx context.Context, m *Member) error { return m.Suspend(actorID(ctx)) },
		func(ctx context.Context, _, m Member) error {
			return s.d.Identity.SetEnabled(ctx, tenantSlug(ctx), m.Subject, false)
		})
}

// Reactivate lets a suspended or deactivated account sign in again (a re-hire keeps its history).
func (s *Service) Reactivate(ctx context.Context, userID uuid.UUID, version int, reason string) (Member, error) {
	return s.change(ctx, userID, version, "staff.reactivate", EventReactivated, reason,
		func(ctx context.Context, m *Member) error { return m.Reactivate(actorID(ctx), s.d.Clock.Now()) },
		func(ctx context.Context, _, m Member) error {
			return s.d.Identity.SetEnabled(ctx, tenantSlug(ctx), m.Subject, true)
		})
}

// Deactivated is the result of a deactivation: the account, and how many roles ended.
type Deactivated struct {
	Member     Member
	RolesEnded int
}

// Deactivate closes the account of someone who left: their roles end the same day (A-02, A-04).
func (s *Service) Deactivate(ctx context.Context, userID uuid.UUID, version int, reason string) (Deactivated, error) {
	var ended int
	m, err := s.change(ctx, userID, version, "staff.deactivate", EventDeactivated, reason,
		func(ctx context.Context, m *Member) error {
			if err := m.Deactivate(actorID(ctx), s.d.Clock.Now()); err != nil {
				return err
			}
			n, err := s.d.Roles.EndAllFor(ctx, m.UserID, "account deactivated")
			ended = n
			return err
		},
		func(ctx context.Context, _, m Member) error {
			return s.d.Identity.SetEnabled(ctx, tenantSlug(ctx), m.Subject, false)
		})
	return Deactivated{Member: m, RolesEnded: ended}, err
}

func (s *Service) change(ctx context.Context, userID uuid.UUID, version int, action, event, reason string,
	apply func(ctx context.Context, m *Member) error, after func(ctx context.Context, before, m Member) error) (Member, error) {
	var m Member
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := access.Require(ctx, s.d.Access, access.StaffManage, access.Resource{Type: "staff", ID: userID}); err != nil {
			return err
		}
		var err error
		if m, err = s.d.Store.GetForUpdate(ctx, userID); err != nil {
			return err
		}
		if m.Version != version {
			return ErrStaleVersion
		}
		before := m
		if err := apply(ctx, &m); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, m); err != nil {
			return err
		}
		if err := s.record(ctx, action, event, &before, m, reason); err != nil {
			return err
		}
		if err := after(ctx, before, m); err != nil {
			return providerError(err)
		}
		return nil
	})
	return m, err
}

func (s *Service) checkUnique(ctx context.Context, number, email string, except uuid.UUID) error {
	if number != "" {
		if taken, err := s.d.Store.StaffNumberTaken(ctx, number, except); err != nil {
			return err
		} else if taken {
			return ErrStaffNumberTaken
		}
	}
	if email != "" {
		if taken, err := s.d.Store.EmailTaken(ctx, email, except); err != nil {
			return err
		} else if taken {
			return ErrEmailTaken
		}
	}
	return nil
}

func (s *Service) record(ctx context.Context, action, event string, before *Member, after Member, reason string) error {
	var b any
	if before != nil {
		b = *before
	}
	if err := audit.Record(ctx, action, "staff", after.UserID, b, after, reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, changed(event, after), int64(after.Version))
}

// providerError turns an identity-provider failure into an API error.
func providerError(err error) error {
	var ae *apperr.Error
	switch {
	case errors.As(err, &ae):
		return err
	case errors.Is(err, ErrLoginExists):
		return ErrLoginTaken
	}
	return ErrIdentityProvider.Wrap(err)
}

// login is what the provider gets. The username is the email address.
func login(d Details) Login {
	return Login{Username: d.Email, Email: d.Email, GivenNames: d.GivenNames, FamilyName: d.FamilyName, Locale: d.Locale}
}

func details(m Member) Details {
	return Details{GivenNames: m.GivenNames, FamilyName: m.FamilyName, StaffNumber: m.StaffNumber, Contract: m.Contract,
		Email: m.Email, Phone: m.Phone, Locale: m.Locale}
}

func tenantSlug(ctx context.Context) string {
	t, _ := tenancy.From(ctx)
	return t.Slug
}

func actorID(ctx context.Context) uuid.UUID {
	a, _ := actor.From(ctx)
	return a.UserID
}
