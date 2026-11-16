// Command devtool is for local development only: seed tenants, users and fake data.
//
//	devtool seed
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
	if getenv("APP_ENV") != "local" {
		return errors.New("devtool only runs with APP_ENV=local")
	}
	if len(args) == 0 || args[0] != "seed" {
		return errors.New("usage: devtool seed")
	}
	pool, err := pgxpool.New(ctx, getenv("DATABASE_OWNER_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	return seed(ctx, pool)
}

// Two tenants, so tenant isolation is visible from day one.
// TODO(S-06): faculties, programme, fee structure, 50 students, bursar, cashier, faculty officer.
const (
	ubaID  = "019a8000-0000-7000-8000-000000000001"
	instID = "019a8000-0000-7000-8000-000000000002"
)

func seed(ctx context.Context, pool *pgxpool.Pool) error {
	stmts := []string{
		`insert into tenants (id, slug, name_en, name_fr, kind, status) values
		  ($1, 'uba',  'University of Bamenda', 'Université de Bamenda', 'university', 'active'),
		  ($2, 'inst', 'Affiliated Institute',  'Institut affilié',      'affiliated_institute', 'active')
		 on conflict (id) do nothing`,
		`insert into tenant_domains (domain, tenant_id, kind) values
		  ('uba.localhost',  $1, 'primary'),
		  ('inst.localhost', $2, 'primary')
		 on conflict (domain) do nothing`,
		`insert into tenant_supervisions (parent_tenant_id, child_tenant_id, scope, valid_from)
		 select $1, $2, s, now() from unnest(array['programmes.read', 'results.read']) s
		 where not exists (select 1 from tenant_supervisions where parent_tenant_id = $1 and child_tenant_id = $2 and scope = s)`,
	}
	for _, q := range stmts {
		if _, err := pool.Exec(ctx, q, ubaID, instID); err != nil {
			return err
		}
	}
	fmt.Println("seeded tenants: uba.localhost, inst.localhost")
	return nil
}
