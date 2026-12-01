package server

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/tenancy"
)

// moduleTenants lists the schools that have a module switched on, for jobs that run across
// schools (admission.Tenants). It reads tenants as the platform role, like the resolver.
type moduleTenants struct {
	db      *database.DB
	tenants *tenancy.PGResolver
}

func (m moduleTenants) WithModule(ctx context.Context, code string) ([]tenancy.Tenant, error) {
	rows, err := m.db.Platform().Query(ctx, `select id from tenants
		where status in ('onboarding', 'active') and $1 = any(enabled_modules) order by slug`, code)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	out := make([]tenancy.Tenant, 0, len(ids))
	for _, id := range ids {
		t, err := m.tenants.ByID(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// All is every school, whatever its status (the audit log's storage jobs: a suspended school's
// log is kept too).
func (m moduleTenants) All(ctx context.Context) ([]tenancy.Tenant, error) {
	rows, err := m.db.Platform().Query(ctx, `select id from tenants order by slug`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	out := make([]tenancy.Tenant, 0, len(ids))
	for _, id := range ids {
		t, err := m.tenants.ByID(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
