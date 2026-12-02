// Command migrate applies the embedded schema migrations as the owner role and
// verifies RLS and grants. Deploy order: migrate up → migrate verify → worker → api.
//
//	migrate up | down | status | version | verify | audit-prune [-hot 24] [-dry-run]
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"unisys/db"
	"unisys/internal/database"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New("usage: migrate up|down|status|version|verify|audit-prune")
	}
	ownerURL := getenv("DATABASE_OWNER_URL")
	if ownerURL == "" {
		return errors.New("DATABASE_OWNER_URL is required")
	}
	switch args[0] {
	case "verify":
		return verify(ctx, ownerURL, getenv("DATABASE_URL"))
	case "audit-prune":
		return auditPrune(ctx, ownerURL, args[1:], getenv)
	}

	sqlDB, err := sql.Open("pgx", ownerURL)
	if err != nil {
		return err
	}
	defer func() { _ = sqlDB.Close() }()
	goose.SetBaseFS(db.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.RunContext(ctx, args[0], sqlDB, db.MigrationsDir, args[1:]...)
}

// verify asserts: RLS forced on every tenant table, the app role can't bypass RLS, audit_log has
// no UPDATE/DELETE grant for the app role, which has no rights at all on its partitions.
func verify(ctx context.Context, ownerURL, appURL string) error {
	owner, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer owner.Close()

	var errs []error
	if tables, err := database.UnprotectedTenantTables(ctx, owner); err != nil {
		errs = append(errs, err)
	} else if len(tables) > 0 {
		errs = append(errs, fmt.Errorf("tables without forced RLS: %v", tables))
	}
	var auditWrites bool
	if err := owner.QueryRow(ctx, `select has_table_privilege('unisys_app', 'audit_log', 'UPDATE')
	                                   or has_table_privilege('unisys_app', 'audit_log', 'DELETE')`).Scan(&auditWrites); err != nil {
		errs = append(errs, err)
	} else if auditWrites {
		errs = append(errs, errors.New("unisys_app can UPDATE or DELETE audit_log"))
	}
	// The audit log's partitions and its archive and digest records: the app writes the log only
	// through audit_log, and never changes or deletes what is written (migration 00038).
	var leaks []string
	if rows, err := owner.Query(ctx, `
		select c.relname from pg_inherits i join pg_class c on c.oid = i.inhrelid
		where i.inhparent = 'audit_log'::regclass
		  and (has_table_privilege('unisys_app', c.oid, 'SELECT') or has_table_privilege('unisys_app', c.oid, 'INSERT')
		       or has_table_privilege('unisys_app', c.oid, 'UPDATE') or has_table_privilege('unisys_app', c.oid, 'DELETE'))
		union all
		select t from unnest(array['audit_archives', 'audit_digests']) t
		where to_regclass(t) is not null
		  and (has_table_privilege('unisys_app', t, 'UPDATE') or has_table_privilege('unisys_app', t, 'DELETE'))
		order by 1`); err != nil {
		errs = append(errs, err)
	} else {
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err == nil {
				leaks = append(leaks, n)
			}
		}
		rows.Close()
	}
	if len(leaks) > 0 {
		errs = append(errs, fmt.Errorf("unisys_app can reach audit partitions or change audit records: %v", leaks))
	}
	if appURL != "" {
		app, err := pgxpool.New(ctx, appURL)
		if err != nil {
			return err
		}
		defer app.Close()
		if err := database.RoleIsSafe(ctx, app); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	fmt.Println("migrate verify: ok")
	return nil
}
