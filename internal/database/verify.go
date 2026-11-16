package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Schema safety checks, used by StartupChecks (api, worker) and `migrate verify`.

// RoleIsSafe fails if the connected role can bypass RLS.
func RoleIsSafe(ctx context.Context, pool *pgxpool.Pool) error {
	var name string
	var super, bypass bool
	if err := pool.QueryRow(ctx,
		`select rolname, rolsuper, rolbypassrls from pg_roles where rolname = current_user`).Scan(&name, &super, &bypass); err != nil {
		return fmt.Errorf("role check: %w", err)
	}
	if super || bypass {
		return fmt.Errorf("role %q can bypass RLS (superuser=%v bypassrls=%v); the app must use unisys_app", name, super, bypass)
	}
	return nil
}

// GlobalTables have a tenant_id column but are platform-wide lookups, read only through
// narrow views or the platform role (ADR-002). Adding a table here needs review.
var GlobalTables = []string{"tenant_domains"}

// UnprotectedTenantTables lists tables with a tenant_id column that lack enabled+forced RLS or a policy.
func UnprotectedTenantTables(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `
		select c.relname
		from pg_class c
		join pg_namespace n on n.oid = c.relnamespace and n.nspname = 'public'
		join pg_attribute a on a.attrelid = c.oid and a.attname = 'tenant_id' and not a.attisdropped
		where c.relkind in ('r', 'p')
		  and c.relname <> all($1)
		  and (not c.relrowsecurity or not c.relforcerowsecurity
		       or not exists (select 1 from pg_policy p where p.polrelid = c.oid))
		order by 1`, GlobalTables)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SchemaVersion is the latest applied goose migration.
func SchemaVersion(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var v int64
	err := pool.QueryRow(ctx, `select coalesce(max(version_id), 0) from goose_db_version where is_applied`).Scan(&v)
	return v, err
}
