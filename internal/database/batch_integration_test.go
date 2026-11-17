//go:build integration

package database_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/platform/config"
	"unisys/internal/tenancy"
)

var errRollback = errors.New("roll back: test writes must not stay in the database")

func batchDB(t *testing.T) (*database.DB, context.Context) {
	t.Helper()
	owner, _ := pools(t)
	ids := tenantIDs(t, owner)
	db, err := database.Open(context.Background(), config.DBConfig{URL: os.Getenv("DATABASE_URL"), MaxConns: 4, StatementTimeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, tenancy.With(context.Background(), tenancy.Tenant{ID: uuid.MustParse(ids[0])})
}

const insertAudit = `insert into audit_log (id, tenant_id, actor_kind, action, entity_type, entity_id)
	values (gen_random_uuid(), nullif(current_setting('app.tenant_id', true), '')::uuid, 'system', 'test.batch', 'test', gen_random_uuid())`

func count(t *testing.T, ctx context.Context) (n int) {
	t.Helper()
	if err := database.Conn(ctx).QueryRow(ctx, `select count(*) from audit_log where action = 'test.batch'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBatchSendsQueuedWritesTogether(t *testing.T) {
	db, ctx := batchDB(t)
	err := db.Tx(ctx, func(ctx context.Context) error {
		before := count(t, ctx)
		err := db.Batch(ctx, func(bctx context.Context) error {
			for range 3 {
				if _, err := database.Conn(bctx).Exec(bctx, insertAudit); err != nil {
					return err
				}
			}
			if after := count(t, ctx); after != before { // queued, not sent yet
				t.Errorf("rows visible before the batch was sent: %d → %d", before, after)
			}
			// Reads can't be queued.
			if err := database.Conn(bctx).QueryRow(bctx, `select 1`).Scan(new(int)); !errors.Is(err, database.ErrReadInBatch) {
				t.Errorf("read in batch: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if after := count(t, ctx); after != before+3 {
			t.Errorf("after the batch: %d, want %d", after, before+3)
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
}

func TestBatchErrorNamesTheStatement(t *testing.T) {
	db, ctx := batchDB(t)
	err := db.Tx(ctx, func(ctx context.Context) error {
		return db.Batch(ctx, func(bctx context.Context) error {
			c := database.Conn(bctx)
			_, _ = c.Exec(bctx, insertAudit)
			_, _ = c.Exec(bctx, `insert into audit_log (id) values (null)`) // not null violation
			_, _ = c.Exec(bctx, insertAudit)
			return nil
		})
	})
	var be *database.BatchError
	if !errors.As(err, &be) || be.Index != 1 {
		t.Fatalf("want BatchError at index 1, got %v", err)
	}
	if err := db.Batch(ctx, func(context.Context) error { return nil }); err == nil {
		t.Error("Batch outside Tx should fail")
	}
}

// Logs how long 8,000 writes take one by one and as one batch: about what a 2,000-row
// course import writes (course + audit + outbox per row). Both are rolled back.
func TestBatchTiming(t *testing.T) {
	db, ctx := batchDB(t)
	const n = 8000
	timeIt := func(batched bool) time.Duration {
		start := time.Now()
		err := db.Tx(ctx, func(ctx context.Context) error {
			write := func(ctx context.Context) error {
				for range n {
					if _, err := database.Conn(ctx).Exec(ctx, insertAudit); err != nil {
						return err
					}
				}
				return nil
			}
			var err error
			if batched {
				err = db.Batch(ctx, write)
			} else {
				err = write(ctx)
			}
			if err != nil {
				return err
			}
			return errRollback
		})
		if !errors.Is(err, errRollback) {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	oneByOne, batched := timeIt(false), timeIt(true)
	t.Logf("%d writes: one by one %v, batched %v (%.1fx)", n, oneByOne.Round(time.Millisecond),
		batched.Round(time.Millisecond), float64(oneByOne)/float64(batched))
}
