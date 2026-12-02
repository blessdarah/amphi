//go:build integration

package database_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"unisys/internal/database"
)

// RLS harness (ADR-002, LLD Platform §Tests). Catalogue-driven: every table with a
// tenant_id column is checked, so a new table is covered without writing a test.
// Needs a migrated and seeded database (make migrate-up seed).

func pools(t *testing.T) (owner, app *pgxpool.Pool) {
	t.Helper()
	ownerURL, appURL := os.Getenv("DATABASE_OWNER_URL"), os.Getenv("DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("DATABASE_OWNER_URL and DATABASE_URL not set")
	}
	ctx := context.Background()
	var err error
	if owner, err = pgxpool.New(ctx, ownerURL); err != nil {
		t.Fatal(err)
	}
	if app, err = pgxpool.New(ctx, appURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Close(); app.Close() })
	return owner, app
}

// tenantTables are the tables with tenant_id; partitions only when asked (the app role reaches
// a partitioned table's partitions only through their parent, audit_log).
func tenantTables(t *testing.T, owner *pgxpool.Pool, partitions bool) []string {
	t.Helper()
	rows, err := owner.Query(context.Background(), `
		select c.relname from pg_class c
		join pg_namespace n on n.oid = c.relnamespace and n.nspname = 'public'
		join pg_attribute a on a.attrelid = c.oid and a.attname = 'tenant_id' and not a.attisdropped
		where c.relkind in ('r','p') and c.relname <> all($1) and ($2 or not c.relispartition) order by 1`,
		database.GlobalTables, partitions)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) < 10 {
		t.Fatalf("only %d tenant tables found; is the database migrated?", len(tables))
	}
	return tables
}

func tenantIDs(t *testing.T, owner *pgxpool.Pool) []string {
	rows, err := owner.Query(context.Background(), `select id::text from tenants order by slug`)
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	if len(ids) < 2 {
		t.Skip("need two seeded tenants (make seed)")
	}
	return ids
}

func TestEveryTenantTableHasIsolationPolicy(t *testing.T) {
	owner, _ := pools(t)
	for _, tbl := range tenantTables(t, owner, true) {
		var using, check bool
		err := owner.QueryRow(context.Background(), `
			select p.polqual is not null, p.polwithcheck is not null
			from pg_policy p join pg_class c on c.oid = p.polrelid
			where c.relname = $1 and p.polname = 'tenant_isolation'`, tbl).Scan(&using, &check)
		if err != nil {
			t.Errorf("%s: no tenant_isolation policy (%v)", tbl, err)
			continue
		}
		if !using || !check {
			t.Errorf("%s: policy must have USING and WITH CHECK (using=%v check=%v)", tbl, using, check)
		}
	}
}

func TestAppRoleSeesOnlyItsTenant(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	tables := tenantTables(t, owner, false)
	ids := tenantIDs(t, owner)

	for _, tbl := range tables {
		t.Run(tbl, func(t *testing.T) {
			// No tenant set → nothing visible (fails closed).
			var n int
			if err := app.QueryRow(ctx, `select count(*) from `+pgx.Identifier{tbl}.Sanitize()).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Fatalf("%d rows visible with no tenant set", n)
			}
			// Tenant A set → no row of another tenant visible.
			for _, a := range ids {
				err := pgx.BeginTxFunc(ctx, app, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
					if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, a); err != nil {
						return err
					}
					return tx.QueryRow(ctx, `select count(*) from `+pgx.Identifier{tbl}.Sanitize()+` where tenant_id <> $1::uuid`, a).Scan(&n)
				})
				if err != nil {
					t.Fatal(err)
				}
				if n != 0 {
					t.Fatalf("tenant %s sees %d rows of other tenants", a, n)
				}
			}
		})
	}
}

func TestAppRoleCannotWriteIntoAnotherTenant(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	ids := tenantIDs(t, owner)
	err := pgx.BeginTxFunc(ctx, app, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, ids[0]); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into persons (id, tenant_id, family_name, given_names, date_of_birth)
			values (gen_random_uuid(), $1::uuid, 'X', 'Y', '2000-01-01')`, ids[1])
		return err
	})
	if err == nil {
		t.Fatal("insert for another tenant succeeded")
	}
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	owner, app := pools(t)
	ctx := context.Background()
	ids := tenantIDs(t, owner)
	err := pgx.BeginTxFunc(ctx, app, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, ids[0]); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update audit_log set reason = 'tamper'`)
		return err
	})
	if err == nil {
		t.Fatal("app role could UPDATE audit_log")
	}
}
