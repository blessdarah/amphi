package me

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/audit"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
)

type Deps struct {
	Tx       Tx
	Accounts Accounts
	Roles    Roles
	Units    Units
	Staff    StaffRecords
	Students Students
	Modules  Modules
	Clock    clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// SetLocale saves the signed-in user's preferred language: "en", "fr", or "" to go back to the
// institution's default. Anyone signed in can change their own; it is audited on the account.
// Saving the language it already has changes nothing. Returns the whole view, as Get does.
func (s *Service) SetLocale(ctx context.Context, locale string) (Me, error) {
	a, ok := actor.From(ctx)
	if !ok || a.Kind != actor.KindUser {
		return Me{}, apperr.Unauthorized()
	}
	if locale != "" && locale != "en" && locale != "fr" {
		return Me{}, apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": "locale", "rule": "en, fr or null"})
	}
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		m, err := s.d.Accounts.Account(ctx, a.UserID)
		if err != nil || m.Locale == locale {
			return err
		}
		if err := s.d.Accounts.SetLocale(ctx, a.UserID, locale); err != nil {
			return err
		}
		return audit.Record(ctx, "user.locale", "user", a.UserID, map[string]any{"locale": m.Locale},
			map[string]any{"locale": locale}, "")
	})
	if err != nil {
		return Me{}, err
	}
	return s.Get(ctx)
}

// Get is the signed-in user's view of themselves. Anyone signed in can call it.
func (s *Service) Get(ctx context.Context) (Me, error) {
	a, ok := actor.From(ctx)
	if !ok || a.Kind != actor.KindUser {
		return Me{}, apperr.Unauthorized()
	}
	var m Me
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		if m, err = s.d.Accounts.Account(ctx, a.UserID); err != nil {
			return err
		}
		if m.Roles, err = s.d.Roles.ActiveFor(ctx, a.UserID, s.d.Clock.Now()); err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, r := range m.Roles {
			if r.Unit != nil {
				ids = append(ids, r.Unit.ID)
			}
		}
		if len(ids) > 0 {
			units, err := s.d.Units.Units(ctx, ids)
			if err != nil {
				return err
			}
			for i, r := range m.Roles {
				if r.Unit == nil {
					continue
				}
				if u, ok := units[r.Unit.ID]; ok {
					m.Roles[i].Unit = &u
				}
			}
		}
		if m.Staff, err = s.d.Staff.ForUser(ctx, a.UserID); err != nil {
			return err
		}
		m.Student, err = s.d.Students.ForPerson(ctx, m.PersonID)
		return err
	})
	if err != nil {
		return Me{}, err
	}
	m.Modules = s.d.Modules.On(ctx)
	return m, nil
}
