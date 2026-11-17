//go:build integration

package database_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/platform/config"
	"unisys/internal/tenancy"
)

// ReadTx is REPEATABLE READ: a write committed while it runs is invisible until it ends.
func TestReadTxSeesOneSnapshot(t *testing.T) {
	owner, _ := pools(t) // the owner role can read tenants; the app role can't
	ids := tenantIDs(t, owner)
	db, err := database.Open(context.Background(), config.DBConfig{URL: os.Getenv("DATABASE_URL"), MaxConns: 4, StatementTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := tenancy.With(context.Background(), tenancy.Tenant{ID: uuid.MustParse(ids[0])})
	count := func(ctx context.Context) (n int) {
		if err := database.Conn(ctx).QueryRow(ctx, `select count(*) from audit_log`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var before, during int
	err = db.ReadTx(ctx, func(rctx context.Context) error {
		before = count(rctx)
		// Another transaction commits a row while this one is still open.
		if err := db.Tx(ctx, func(wctx context.Context) error {
			_, err := database.Conn(wctx).Exec(wctx,
				`insert into audit_log (id, tenant_id, actor_kind, action, entity_type, entity_id)
				 values (gen_random_uuid(), $1, 'system', 'test.snapshot', 'test', gen_random_uuid())`, ids[0])
			return err
		}); err != nil {
			return err
		}
		during = count(rctx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if during != before {
		t.Fatalf("ReadTx saw a concurrent commit: %d rows before, %d during", before, during)
	}

	var after int
	if err := db.ReadTx(ctx, func(rctx context.Context) error { after = count(rctx); return nil }); err != nil {
		t.Fatal(err)
	}
	if after != before+1 {
		t.Fatalf("next ReadTx should see the commit: %d before, %d after", before, after)
	}
}
