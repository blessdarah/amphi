package server

import (
	"context"
	"errors"
	"time"

	"unisys/internal/foundation/staff"
	"unisys/internal/platform/config"
	"unisys/internal/platform/keycloak"
)

// newIdentityProvider picks how staff logins are managed at the OIDC provider (ADR-006).
// With KEYCLOAK_ADMIN_URL set it is Keycloak's admin API; without it, inviting and changing
// staff logins fail with 502 staff.identity_provider_unavailable (nothing is changed).
func newIdentityProvider(cfg config.Config) staff.IdentityProvider {
	if !cfg.Keycloak.Configured() {
		return unavailableProvider{}
	}
	return keycloakProvider{c: keycloak.New(cfg.Keycloak, nil)}
}

// inviteActions are what the invite email asks the person to do: set a password (they
// never had one) and confirm the address the invite reached.
var inviteActions = []string{"UPDATE_PASSWORD", "VERIFY_EMAIL"}

// keycloakProvider adapts the Keycloak admin client → staff.IdentityProvider. The realm is
// the school's slug.
type keycloakProvider struct{ c *keycloak.Client }

func (p keycloakProvider) CreateLogin(ctx context.Context, realm string, l staff.Login) (string, error) {
	id, err := p.c.CreateUser(ctx, realm, kcUser(l))
	return id, kcError(err)
}

func (p keycloakProvider) SendInvite(ctx context.Context, realm, subject string, lifetime time.Duration) error {
	return kcError(p.c.SendActionsEmail(ctx, realm, subject, inviteActions, lifetime))
}

func (p keycloakProvider) UpdateLogin(ctx context.Context, realm, subject string, l staff.Login) error {
	return kcError(p.c.UpdateUser(ctx, realm, subject, kcUser(l)))
}

func (p keycloakProvider) SetEnabled(ctx context.Context, realm, subject string, enabled bool) error {
	return kcError(p.c.SetEnabled(ctx, realm, subject, enabled))
}

func (p keycloakProvider) DeleteLogin(ctx context.Context, realm, subject string) error {
	return kcError(p.c.DeleteUser(ctx, realm, subject))
}

func kcUser(l staff.Login) keycloak.User {
	return keycloak.User{Username: l.Username, Email: l.Email, FirstName: l.GivenNames, LastName: l.FamilyName, Locale: l.Locale}
}

func kcError(err error) error {
	if errors.Is(err, keycloak.ErrConflict) {
		return staff.ErrLoginExists
	}
	return err
}

// errNoIdentityProvider: no admin access to the identity provider is configured.
var errNoIdentityProvider = errors.New("identity provider admin access is not configured (KEYCLOAK_ADMIN_URL)")

type unavailableProvider struct{}

func (unavailableProvider) CreateLogin(context.Context, string, staff.Login) (string, error) {
	return "", errNoIdentityProvider
}
func (unavailableProvider) SendInvite(context.Context, string, string, time.Duration) error {
	return errNoIdentityProvider
}
func (unavailableProvider) UpdateLogin(context.Context, string, string, staff.Login) error {
	return errNoIdentityProvider
}
func (unavailableProvider) SetEnabled(context.Context, string, string, bool) error {
	return errNoIdentityProvider
}
func (unavailableProvider) DeleteLogin(context.Context, string, string) error {
	return errNoIdentityProvider
}
