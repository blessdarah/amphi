//go:build integration

package server

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Going live is one way, so this test never touches the seeded schools: it creates its own
// onboarding school (a registrar and a bursar, no structure) through the owner role, and
// removes it again at the end.
func TestInstitutionGoLive(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	registrar, bursar := as(t, a, slug, "registrar"), as(t, a, slug, "bursar")
	code := fmt.Sprintf("G%c%c%c", 'A'+rand.IntN(26), 'A'+rand.IntN(26), 'A'+rand.IntN(26))

	// Anyone signed in reads the profile and checklist.
	st, b := bursar.do("GET", "/v1/institution", nil)
	if st != 200 || b["slug"] != slug || b["status"] != "onboarding" || b["ready"] != false || b["nameFr"] != "École jetable" {
		t.Fatalf("get: %d %v", st, b)
	}
	if got := checks(b); !reflect.DeepEqual(got, map[string]bool{"active_faculty": false, "active_department": false, "academic_year_published": false}) {
		t.Fatalf("checks: %v", got)
	}

	// Only the registrar takes the school live.
	if st, b := bursar.do("POST", "/v1/institution/go-live", map[string]any{}); st != 403 || b["code"] != "access.denied" {
		t.Fatalf("bursar go-live: %d %v", st, b)
	}

	// Not ready: no structure yet.
	st, b = registrar.do("POST", "/v1/institution/go-live", nil)
	if st != 409 || b["code"] != "institution.not_ready" ||
		!reflect.DeepEqual(b["params"].(map[string]any)["failed"], []any{"active_faculty", "active_department", "academic_year_published"}) {
		t.Fatalf("not ready: %d %v", st, b)
	}

	// Load the structure as it exists: while onboarding, faculties are active straight away.
	st, f := registrar.do("POST", "/v1/faculties", map[string]any{"code": code, "nameEn": "Faculty of Arts", "nameFr": "Faculté des Arts"})
	if st != 201 || f["status"] != "active" {
		t.Fatalf("faculty: %d %v", st, f)
	}
	st, b = registrar.do("POST", "/v1/institution/go-live", nil)
	if st != 409 || !reflect.DeepEqual(b["params"].(map[string]any)["failed"], []any{"active_department", "academic_year_published"}) {
		t.Fatalf("faculty but no department: %d %v", st, b)
	}
	if st, b := registrar.do("POST", "/v1/departments", map[string]any{"facultyId": f["id"], "code": code + "D",
		"nameEn": "History", "nameFr": "Histoire"}); st != 201 {
		t.Fatalf("department: %d %v", st, b)
	}
	if st, b := bursar.do("GET", "/v1/institution", nil); st != 200 || b["ready"] != false {
		t.Fatalf("structure but no calendar: %d %v", st, b)
	}
	// The Director of Academic Affairs publishes the year's calendar.
	daa := as(t, a, slug, "daa")
	st, y := daa.do("POST", "/v1/academic-years", map[string]any{"code": "2026/27", "startsOn": "2026-09-01", "endsOn": "2027-07-31"})
	if st != 201 {
		t.Fatalf("year: %d %v", st, y)
	}
	st, y = daa.do("POST", "/v1/academic-years/"+y["id"].(string)+"/semesters", map[string]any{"version": y["version"],
		"number": 1, "nameEn": "First semester", "nameFr": "Premier semestre", "startsOn": "2026-09-01", "endsOn": "2027-01-31"})
	if st != 200 {
		t.Fatalf("semester: %d %v", st, y)
	}
	if st, b := daa.do("POST", "/v1/academic-years/"+y["id"].(string)+"/publish", map[string]any{"version": y["version"]}); st != 200 {
		t.Fatalf("publish: %d %v", st, b)
	}
	if st, b := bursar.do("GET", "/v1/institution", nil); st != 200 || b["ready"] != true {
		t.Fatalf("ready now: %d %v", st, b)
	}

	// Ready: it goes live.
	st, b = registrar.do("POST", "/v1/institution/go-live", map[string]any{"reason": "set-up signed off"})
	if st != 200 || b["status"] != "active" || b["ready"] != true {
		t.Fatalf("go-live: %d %v", st, b)
	}
	// This instance forgot its cached tenant, so the next request already sees it live.
	if st, b := bursar.do("GET", "/v1/institution", nil); st != 200 || b["status"] != "active" || len(b["checks"].([]any)) != 0 {
		t.Fatalf("after go-live: %d %v", st, b)
	}

	// One way only.
	if st, b := registrar.do("POST", "/v1/institution/go-live", nil); st != 409 || b["code"] != "institution.not_onboarding" {
		t.Fatalf("second go-live: %d %v", st, b)
	}

	// Live: a new faculty is a proposal for the VC.
	if st, f := registrar.do("POST", "/v1/faculties", map[string]any{"code": code + "P", "nameEn": "Faculty of Law", "nameFr": "Faculté de Droit"}); st != 201 || f["status"] != "proposed" {
		t.Fatalf("faculty after go-live: %d %v", st, f)
	}

	// Audited and published in the same transaction.
	tenantID := tenantBySlug(t, a, slug).ID
	var action, reason, entityType string
	var events int
	err := a.db.ReadTx(asTenant(t, a, slug), func(ctx context.Context) error {
		if err := connQueryRow(ctx, `select action, reason, entity_type from audit_log where entity_id = $1`, tenantID).
			Scan(&action, &reason, &entityType); err != nil {
			return err
		}
		return connQueryRow(ctx, `select count(*) from outbox_events where type = 'foundation.InstitutionWentLive.v1' and aggregate_id = $1`,
			tenantID).Scan(&events)
	})
	if err != nil || action != "institution.go_live" || entityType != "tenant" || reason != "set-up signed off" || events != 1 {
		t.Fatalf("audit %q %q %q, events %d, %v", action, entityType, reason, events, err)
	}
}

func checks(b map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, c := range b["checks"].([]any) {
		m := c.(map[string]any)
		out[m["name"].(string)] = m["ok"].(bool)
	}
	return out
}

// throwawaySchool creates an onboarding tenant with users "registrar", "bursar" and "sysadmin" (ids from
// seedID, like the seed, so `as` works) and deletes it, with everything it wrote, at the end.
func throwawaySchool(t *testing.T) string {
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
			pid, uid := seedID(slug, "person:"+u.login), seedID(slug, "user:"+u.login)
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
		if err := dropTenant(ctx, pool, tid); err != nil {
			t.Logf("could not remove throwaway school %s: %v", slug, err)
		}
	})
	return slug
}

// dropTenant deletes every row of one tenant. Tables are retried until foreign keys allow
// it, so no list of tables (or their order) has to be kept here.
func dropTenant(ctx context.Context, pool *pgxpool.Pool, tid uuid.UUID) error {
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
