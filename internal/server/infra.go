package server

import (
	"context"
	"time"

	"unisys/internal/access"
	"unisys/internal/database"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/config"
	"unisys/internal/tenancy"
)

// infra holds the shared infrastructure every module is built from.
type infra struct {
	db      *database.DB
	tenants tenancy.Resolver
	access  *access.PGAuthorizer
	clock   clock.Clock
	// TODO: object store (files.NewS3), OIDC verifier, River client, tenant secrets (KMS).
}

func buildInfra(ctx context.Context, cfg config.Config, a *App) (*infra, error) {
	db, err := database.Open(ctx, cfg.DB)
	if err != nil {
		return nil, err
	}
	a.onClose(db.Close)
	return &infra{
		db:      db,
		tenants: tenancy.NewResolver(db.Platform(), 60*time.Second),
		access:  access.New(db),
		clock:   clock.System{},
	}, nil
}
