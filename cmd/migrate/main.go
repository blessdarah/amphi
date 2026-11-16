// Command migrate applies the embedded schema migrations as the owner role and
// verifies RLS and grants. Deploy order: migrate up → migrate verify → worker → api.
//
//	migrate up | down | status | version | verify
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
		return errors.New("usage: migrate up|down|status|version|verify")
	}
	ownerURL := getenv("DATABASE_OWNER_URL")
	if ownerURL == "" {
		return errors.New("DATABASE_OWNER_URL is required")
	}
	if args[0] == "verify" {
		return verify(ctx, ownerURL, getenv("DATABASE_URL"))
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

// verify asserts: RLS forced on every tenant table, the app role can't bypass RLS,
// and audit_log has no UPDATE/DELETE grant for the app role.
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
