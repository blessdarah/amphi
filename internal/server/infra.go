package server

import (
	"context"
	"time"

	"unisys/internal/access"
	"unisys/internal/database"
	"unisys/internal/foundation/staff"
	"unisys/internal/identity"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/config"
	"unisys/internal/tenancy"
)

// infra holds the shared infrastructure every module is built from.
type infra struct {
	db               *database.DB
	tenants          *tenancy.PGResolver
	access           *access.PGAuthorizer
	clock            clock.Clock
	auth             identity.Verifier
	webAuth          *identity.Web          // web app sign-in and sessions (ADR-003 §9)
	identityProvider staff.IdentityProvider // identityProvider manages logins at the OIDC provider (staff invites, ADR-006).
	// TODO: object store (files.NewS3), River client, tenant secrets (KMS).
}

func buildInfra(ctx context.Context, cfg config.Config, a *App) (*infra, error) {
	verifier, err := identity.NewOIDCVerifier(cfg.OIDC.IssuerTemplate, cfg.OIDC.Audience)
	if err != nil {
		return nil, err
	}
	// The superadmin role (manual testing with one account) never counts in production.
	access.EnableSuperAdmin(cfg.Env != "production")
	db, err := database.Open(ctx, cfg.DB)
	if err != nil {
		return nil, err
	}
	a.onClose(db.Close)
	return &infra{
		db:      db,
		tenants: tenancy.NewResolver(db.Platform(), 60*time.Second),
		access:  access.New(),
		clock:   clock.System{},
		auth:    verifier,
		webAuth: identity.NewWeb(identity.WebConfig{
			IssuerTemplate: cfg.OIDC.IssuerTemplate,
			ClientID:       cfg.OIDC.WebClientID,
			ClientSecret:   cfg.OIDC.WebClientSecret,
			Secure:         cfg.Env == "staging" || cfg.Env == "production",
		},
			db,
			identity.Users{},
			identity.WebSessions{},
		),

		identityProvider: newIdentityProvider(cfg),
	}, nil
}
