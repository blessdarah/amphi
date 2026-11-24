//go:build integration

package finance

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/server/servertest"
)

// futureYears adds two academic years far ahead at uba, so the test owns everything it writes,
// and removes them and their fee structures afterwards.
func futureYears(t *testing.T, tenant uuid.UUID) (uuid.UUID, uuid.UUID, int) {
	t.Helper()
	url := os.Getenv("DATABASE_OWNER_URL")
	if url == "" {
		t.Skip("DATABASE_OWNER_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	inTenant := func(fn func(pgx.Tx) error) error {
		return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
				return err
			}
			return fn(tx)
		})
	}
	first := 2100 + rand.IntN(4000)*2
	a, b := uuid.New(), uuid.New()
	err = inTenant(func(tx pgx.Tx) error {
		for i, id := range []uuid.UUID{a, b} {
			y := first + i
			if _, err := tx.Exec(ctx, `insert into academic_years (id, tenant_id, code, starts_on, ends_on, status)
				values ($1, $2, $3, make_date($4, 9, 1), make_date($5, 7, 31), 'draft')`,
				id, tenant, fmt.Sprintf("%d/%02d", y, (y+1)%100), y, y+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer func() { _ = conn.Close(ctx) }()
		years := []uuid.UUID{a, b}
		err := inTenant(func(tx pgx.Tx) error {
			for _, q := range []string{
				`delete from fee_structure_items where tenant_id = $1 and structure_id in (select id from fee_structures where academic_year_id = any($2))`,
				`delete from fee_structure_instalments where tenant_id = $1 and structure_id in (select id from fee_structures where academic_year_id = any($2))`,
				`delete from fee_structures where tenant_id = $1 and academic_year_id = any($2)`,
				`delete from academic_years where tenant_id = $1 and id = any($2)`,
			} {
				if _, err := tx.Exec(ctx, q, tenant, years); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	return a, b, first
}

// deanElsewhere makes the seeded faculty officer Dean of Arts for this test.
func deanElsewhere(t *testing.T, tenant uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	grant := uuid.New()
	inTenant := func(q string, args ...any) error {
		return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, q, args...)
			return err
		})
	}
	user := servertest.SeedID("uba", "user:officer")
	if err := inTenant(`insert into role_assignments (id, tenant_id, user_id, role, scope_type, scope_id, valid_from, granted_by)
		values ($1, $2, $3, 'dean', 'faculty', $4, '2026-01-01', $3)`, grant, tenant, user, servertest.SeedID("uba", "faculty:FA")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer func() { _ = conn.Close(ctx) }()
		if err := inTenant(`delete from role_assignments where tenant_id = $1 and id = $2`, tenant, grant); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
}

// A-09: the Bursar's whole path through a fee structure, in years only this test uses.
func TestFeeStructures(t *testing.T) {
	a := integrationApp(t)
	tenant := tenantBySlug(t, a, "uba")
	yearA, yearB, first := futureYears(t, tenant.ID)
	bursar, cashier := servertest.As(t, a, "uba", "bursar"), servertest.As(t, a, "uba", "cashier")
	vc, dean, student := servertest.As(t, a, "uba", "vc"), servertest.As(t, a, "uba", "dean_sc"), servertest.As(t, a, "uba", "student01")
	programme := servertest.SeedID("uba", "programme:BSc-CSC").String()
	body := map[string]any{"academicYearId": yearA.String(), "programmeId": programme, "level": 200, "category": "evening"}

	// Only the Bursar writes; the VC and Deans read; a student or cashier does neither.
	for name, c := range map[string]servertest.Caller{"cashier": cashier, "vc": vc, "dean": dean, "student": student} {
		if st, b := c.Do("POST", "/v1/fee-structures", body); st != 403 {
			t.Fatalf("%s create: %d %v", name, st, b)
		}
	}
	for name, c := range map[string]servertest.Caller{"cashier": cashier, "student": student} {
		if st, b := c.Do("GET", "/v1/fee-structures?academicYearId="+yearA.String(), nil); st != 403 {
			t.Fatalf("%s list: %d %v", name, st, b)
		}
	}

	st, v := bursar.Do("POST", "/v1/fee-structures", body)
	if st != 201 || v["status"] != "draft" || v["phase"] != "draft" || v["number"] != 1.0 {
		t.Fatalf("create: %d %v", st, v)
	}
	id := v["id"].(string)
	path := "/v1/fee-structures/" + id
	if st, b := bursar.Do("POST", "/v1/fee-structures", body); st != 409 || b["code"] != "fee.structure_exists" {
		t.Fatalf("second draft: %d %v", st, b)
	}
	if st, b := bursar.Do("POST", "/v1/fee-structures", map[string]any{"academicYearId": yearA.String(), "programmeId": programme,
		"level": 900, "category": "evening"}); st != 422 {
		t.Fatalf("level above the programme: %d %v", st, b)
	}

	// An empty draft can't be published, and says why.
	if st, b := bursar.Do("POST", path+"/publish", map[string]any{"version": 1}); st != 422 || b["code"] != "fee.structure_incomplete" {
		t.Fatalf("publish empty: %d %v", st, b)
	}

	due := func(y int, m, d int) string { return fmt.Sprintf("%04d-%02d-%02d", y, m, d) }
	contents := map[string]any{"version": 1,
		"items": []map[string]any{{"code": "tuition", "amount": 300000}, {"code": "medical", "amount": 50000}},
		"instalments": []map[string]any{
			{"percent": 33.33, "dueOn": due(first, 10, 15), "blocksRegistration": true},
			{"percent": 66.67, "dueOn": due(first+1, 1, 15), "blocksRegistration": false},
		}}
	st, v = bursar.Do("PUT", path, contents)
	if st != 200 || v["version"] != 2.0 || v["total"] != 350000.0 {
		t.Fatalf("save: %d %v", st, v)
	}
	if st, b := bursar.Do("PUT", path, contents); st != 409 || b["code"] != "conflict.stale_version" {
		t.Fatalf("stale save: %d %v", st, b)
	}

	// The sample invoice: the instalments add up to the total.
	st, p := vc.Do("GET", path+"/preview", nil)
	if st != 200 || p["ready"] != true || p["total"] != 350000.0 {
		t.Fatalf("preview: %d %v", st, p)
	}
	ins := p["instalments"].([]any)
	if ins[0].(map[string]any)["amount"] != 116655.0 || ins[1].(map[string]any)["amount"] != 233345.0 {
		t.Fatalf("split: %v", ins)
	}

	st, v = bursar.Do("POST", path+"/publish", map[string]any{"version": 2})
	if st != 200 || v["status"] != "published" || v["phase"] != "approved" || v["publishedBy"] == nil {
		t.Fatalf("publish: %d %v", st, v)
	}
	contents["version"] = 3.0
	if st, b := bursar.Do("PUT", path, contents); st != 409 || b["code"] != "fee.structure_published_immutable" {
		t.Fatalf("edit published: %d %v", st, b)
	}
	if st, b := bursar.Do("DELETE", path+"?version=3", nil); st != 409 {
		t.Fatalf("delete published: %d %v", st, b)
	}

	// A change is a new version; publishing it supersedes the old one.
	st, nv := bursar.Do("POST", path+"/new-version", nil)
	if st != 201 || nv["number"] != 2.0 || nv["status"] != "draft" {
		t.Fatalf("new version: %d %v", st, nv)
	}
	if st, b := bursar.Do("POST", path+"/new-version", nil); st != 409 {
		t.Fatalf("second open draft: %d %v", st, b)
	}
	nid := nv["id"].(string)
	if st, b := bursar.Do("POST", "/v1/fee-structures/"+nid+"/publish", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("publish v2: %d %v", st, b)
	}
	if st, b := dean.Do("GET", path, nil); st != 200 || b["status"] != "superseded" || b["total"] != 350000.0 {
		t.Fatalf("v1 after v2: %d %v", st, b)
	}

	// A Dean of another faculty doesn't see it, in any view.
	deanElsewhere(t, tenant.ID)
	other := servertest.As(t, a, "uba", "officer")
	if st, b := other.Do("GET", path, nil); st != 403 {
		t.Fatalf("other Dean get: %d %v", st, b)
	}
	if st, b := other.Do("GET", path+"/preview", nil); st != 403 {
		t.Fatalf("other Dean preview: %d %v", st, b)
	}
	if st, b := other.Do("GET", "/v1/fee-structures?academicYearId="+yearA.String(), nil); st != 200 || len(b["items"].([]any)) != 0 {
		t.Fatalf("other Dean list: %d %v", st, b)
	}
	if st, b := other.Do("GET", "/v1/fee-structures/coverage?academicYearId="+yearA.String(), nil); st != 200 {
		t.Fatalf("other Dean coverage: %d %v", st, b)
	} else {
		for _, x := range b["cells"].([]any) {
			if x.(map[string]any)["programmeId"] == programme {
				t.Fatalf("other Dean sees the programme: %v", x)
			}
		}
	}

	// The matrix shows the published cell and counts the rest as missing.
	st, cov := vc.Do("GET", "/v1/fee-structures/coverage?academicYearId="+yearA.String(), nil)
	if st != 200 || cov["missing"].(float64) < 1 {
		t.Fatalf("coverage: %d %v", st, cov)
	}
	found := false
	for _, x := range cov["cells"].([]any) {
		c := x.(map[string]any)
		if c["programmeId"] == programme && c["level"] == 200.0 && c["category"] == "evening" {
			found = c["state"] == "published" && c["publishedId"] == nid
		}
	}
	if !found {
		t.Fatalf("coverage cell: %v", cov["cells"])
	}

	// Copy to next year: one draft, dates a year on. Copying again skips it.
	copyBody := map[string]any{"fromYearId": yearA.String(), "toYearId": yearB.String()}
	st, c := bursar.Do("POST", "/v1/fee-structures/copy", copyBody)
	if st != 200 || len(c["created"].([]any)) != 1 {
		t.Fatalf("copy: %d %v", st, c)
	}
	made := c["created"].([]any)[0].(map[string]any)
	if made["status"] != "draft" || made["number"] != 1.0 || made["instalments"].([]any)[0].(map[string]any)["dueOn"] != due(first+1, 10, 15) {
		t.Fatalf("copied: %v", made)
	}
	st, c = bursar.Do("POST", "/v1/fee-structures/copy", copyBody)
	if st != 200 || len(c["created"].([]any)) != 0 || c["skipped"].([]any)[0].(map[string]any)["reason"] != "exists" {
		t.Fatalf("copy again: %d %v", st, c)
	}

	// A draft can be deleted, with the version the caller saw.
	mid := "/v1/fee-structures/" + made["id"].(string)
	if st, b := bursar.Do("DELETE", mid+"?version=9", nil); st != 409 {
		t.Fatalf("stale delete: %d %v", st, b)
	}
	if st, b := bursar.Do("DELETE", mid+"?version=1", nil); st != 204 {
		t.Fatalf("delete: %d %v", st, b)
	}
	if st, _ := bursar.Do("GET", mid, nil); st != 404 {
		t.Fatalf("deleted still there: %d", st)
	}
}
