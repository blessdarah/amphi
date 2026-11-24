// Command devtool is for local development only: seed tenants, users and fake data.
//
//	devtool seed      idempotent; safe to run repeatedly
//	devtool users     print the seeded sign-in accounts
//	devtool keycloak  write tools/keycloak/<tenant>-realm.json (committed; regenerate after changing logins)
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintf(os.Stderr, "devtool: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string) error {
	if env := getenv("APP_ENV"); env != "local" && env != "test" {
		return errors.New("devtool only runs with APP_ENV=local or test")
	}
	if len(args) == 0 {
		return errors.New("usage: devtool seed | users | keycloak | keycloak-sync [--fix-ids] | licence <slug> [M05 M06 …]")
	}
	switch args[0] {
	case "keycloak":
		return writeRealms("tools/keycloak")
	case "keycloak-sync": // add seeded logins missing from the running Keycloak (no container restart)
		return syncLogins(ctx, getenv, len(args) > 1 && args[1] == "--fix-ids")
	case "users":
		printUsers()
		return nil
	case "licence":
		if len(args) < 2 {
			return errors.New("usage: devtool licence <slug> [M05 M06 …]: the modules the school bought; none lists them")
		}
		pool, err := pgxpool.New(ctx, getenv("DATABASE_OWNER_URL"))
		if err != nil {
			return err
		}
		defer pool.Close()
		return licence(ctx, pool, args[1], args[2:])
	case "seed":
		pool, err := pgxpool.New(ctx, getenv("DATABASE_OWNER_URL"))
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := seedGlobal(ctx, pool); err != nil {
			return err
		}
		for _, t := range tenants {
			if err := seedTenant(ctx, pool, t); err != nil {
				return fmt.Errorf("seed %s: %w", t.Slug, err)
			}
		}
		fmt.Println("seeded: uba.localhost (50 students), inst.localhost (5 students)")
		printUsers()
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func printUsers() {
	fmt.Println("\nSign-in accounts (Keycloak at http://localhost:8081, password: password):")
	for _, t := range tenants {
		for _, u := range t.Logins {
			fmt.Printf("  %-6s %-10s %s\n", t.Slug, u.Username, u.Note)
		}
	}
}
