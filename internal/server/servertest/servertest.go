//go:build integration

// Package servertest is the harness for the integration tests in internal/server/itest: it
// builds the real app against the migrated, seeded database (make migrate-up seed), signs
// requests in as seeded users, and makes throwaway schools for tests that change a school.
// Only token verification is faked: the "token" is the user's OIDC subject, used as-is.
package servertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"unisys/internal/database"
	"unisys/internal/identity"
	"unisys/internal/platform/config"
	"unisys/internal/server"
	"unisys/internal/tenancy"
)

// The seeded ids are deterministic (cmd/devtool/seed.go uses the same namespace).
var seedNS = uuid.MustParse("6f1c3c56-2f7e-4a43-9d5b-1d1a3b0f7a10")

// SeedID is the id the seed gives name in tenant, e.g. SeedID("uba", "user:registrar").
func SeedID(tenant, name string) uuid.UUID { return uuid.NewSHA1(seedNS, []byte(tenant+":"+name)) }

// Query runs a query on the transaction in ctx (database.Tx or ReadTx).
func Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return database.Conn(ctx).Query(ctx, sql, args...)
}

// QueryRow runs one query on the transaction in ctx (database.Tx or ReadTx).
func QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return database.Conn(ctx).QueryRow(ctx, sql, args...)
}

type subjectVerifier struct{}

func (subjectVerifier) Verify(_ context.Context, t tenancy.Tenant, raw string) (identity.Claims, error) {
	return identity.Claims{Subject: raw}, nil
}

// Start builds the app against the database in DATABASE_URL (skips the test without one),
// runs the start-up checks and signs requests in with the subject as the token.
func Start(t *testing.T) *server.App {
	t.Helper()
	if os.Getenv("DATABASE_URL") == "" {
		t.Skip("DATABASE_URL not set")
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	a, err := server.Build(context.Background(), cfg, "api-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if err := a.StartupChecks(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.UseVerifier(subjectVerifier{})
	return a
}

// TenantBySlug resolves a school by its slug, as the middleware would.
func TenantBySlug(t *testing.T, a *server.App, slug string) tenancy.Tenant {
	t.Helper()
	tn, err := a.TenantByHost(context.Background(), slug+".localhost")
	if err != nil {
		t.Fatal(err)
	}
	return tn
}

// Caller sends API requests signed in as one user of one school.
type Caller struct {
	T      *testing.T
	A      *server.App
	Host   string
	Token  string
	Locale string // Accept-Language when set
}

// Do sends a JSON request and decodes the JSON answer.
func (c Caller) Do(method, path string, body any) (int, map[string]any) {
	c.T.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = c.Host
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if c.Locale != "" {
		req.Header.Set("Accept-Language", c.Locale)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	c.A.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// As signs in as a seeded (or throwaway-school) user: As(t, a, "uba", "registrar").
func As(t *testing.T, a *server.App, tenant, user string) Caller {
	return Caller{T: t, A: a, Host: tenant + ".localhost", Token: SeedID(tenant, "user:"+user).String()}
}

// AsTenant is a context in school slug, for a.DB().ReadTx and the like.
func AsTenant(t *testing.T, a *server.App, slug string) context.Context {
	return tenancy.With(context.Background(), TenantBySlug(t, a, slug))
}

// Clone copies a request body so a test can change one field.
func Clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Upload posts content as the multipart field "file".
func (c Caller) Upload(path, filename string, content []byte) (int, map[string]any) {
	c.T.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		c.T.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = w.Close()
	req := httptest.NewRequest("POST", path, &buf)
	req.Host = c.Host
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	c.A.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// Letters returns n random upper-case letters: codes are never reused, so each run needs fresh ones.
func Letters(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('A' + rand.IntN(26))
	}
	return string(b)
}

// LicenceModules stands in for provisioning: the school bought these modules (none switched on).
func LicenceModules(t *testing.T, slug string, codes ...string) {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(context.Background(), `update tenants set licensed_modules = $2 where slug = $1`, slug, codes); err != nil {
		t.Fatal(err)
	}
}

// ThrowawaySchool creates an onboarding tenant with users "registrar", "bursar", "sysadmin" and "daa" (ids from
// SeedID, like the seed, so As works) and deletes it, with everything it wrote, at the end.
func ThrowawaySchool(t *testing.T) string {
	t.Helper()
	url := os.Getenv("DATABASE_OWNER_URL")
	if url == "" {
		t.Skip("DATABASE_OWNER_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	slug := fmt.Sprintf("golive%06d", rand.IntN(1_000_000))
	tid := uuid.New()

	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into tenants (id, slug, name_en, name_fr, kind, status)
			values ($1, $2, 'Throwaway School', 'École jetable', 'university', 'onboarding')`, tid, slug); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into tenant_domains (domain, tenant_id, kind) values ($1, $2, 'primary')`,
			slug+".localhost", tid); err != nil {
			return err
		}
		// RLS is forced even for the owner: set the tenant for the tenant tables.
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			return err
		}
		for _, u := range []struct{ login, role string }{{"registrar", "registrar"}, {"bursar", "bursar"}, {"sysadmin", "system_admin"}, {"daa", "director_academic_affairs"}} {
			pid, uid := SeedID(slug, "person:"+u.login), SeedID(slug, "user:"+u.login)
			if _, err := tx.Exec(ctx, `insert into persons (id, tenant_id, family_name, given_names, date_of_birth)
				values ($1, $2, 'Test', $3, '1980-01-01')`, pid, tid, u.login); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into users (id, tenant_id, person_id, oidc_subject) values ($1, $2, $3, $4)`,
				uid, tid, pid, uid.String()); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by)
				values ($1, $2, $3, $4, 'institution', '2026-01-01', $3)`, uuid.New(), tid, uid, u.role); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := DropTenant(ctx, pool, tid); err != nil {
			t.Logf("could not remove throwaway school %s: %v", slug, err)
		}
	})
	return slug
}

// DropTenant deletes every row of one tenant. Tables are retried until foreign keys allow
// it, so no list of tables (or their order) has to be kept here.
func DropTenant(ctx context.Context, pool *pgxpool.Pool, tid uuid.UUID) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select c.table_name from information_schema.columns c
			join information_schema.tables t using (table_schema, table_name)
			where c.table_schema = 'public' and c.column_name = 'tenant_id' and t.table_type = 'BASE TABLE'
			  and c.table_name <> 'tenant_domains'`)
		if err != nil {
			return err
		}
		tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for len(tables) > 0 {
			var left []string
			for _, tbl := range tables {
				err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { // savepoint: a failed delete doesn't abort tx
					_, err := sp.Exec(ctx, fmt.Sprintf(`delete from %s where tenant_id = $1`, pgx.Identifier{tbl}.Sanitize()), tid)
					return err
				})
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "23503" { // still referenced: try again next pass
					left = append(left, tbl)
				} else if err != nil {
					return err
				}
			}
			if len(left) == len(tables) { // a whole pass deleted nothing: a cycle, or a table outside the list
				return fmt.Errorf("foreign keys still block %v", tables)
			}
			tables = left
		}
		if _, err := tx.Exec(ctx, `delete from tenant_domains where tenant_id = $1`, tid); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `delete from tenants where id = $1`, tid)
		return err
	})
}

// Owner runs fn on a throwaway school's rows, as the database owner (RLS set to the school).
func Owner(t *testing.T, a *server.App, slug string, fn func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error) {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var tid uuid.UUID
	if err := pool.QueryRow(ctx, `select id from tenants where slug = $1`, slug).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
			return err
		}
		return fn(ctx, tx, tid)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// AddPeople gives a throwaway school more people with accounts; role "" means none.
func AddPeople(t *testing.T, a *server.App, slug string, people map[string]string) {
	Owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for login, role := range people {
			pid, uid := SeedID(slug, "person:"+login), SeedID(slug, "user:"+login)
			if _, err := tx.Exec(ctx, `insert into persons (id, tenant_id, family_name, given_names, date_of_birth)
				values ($1, $2, 'Test', $3, '1980-01-01')`, pid, tid, login); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into users (id, tenant_id, person_id, oidc_subject) values ($1, $2, $3, $4)`,
				uid, tid, pid, uid.String()); err != nil {
				return err
			}
			if role == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into role_assignments (id, tenant_id, user_id, role, scope_type, valid_from, granted_by)
				values ($1, $2, $3, $4, 'institution', '2026-01-01', $3)`, uuid.New(), tid, uid, role); err != nil {
				return err
			}
		}
		return nil
	})
}
