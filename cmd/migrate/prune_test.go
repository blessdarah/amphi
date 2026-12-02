//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fakeBucket map[string][]byte

func (f fakeBucket) Size(_ context.Context, key string) (int64, bool, error) {
	b, ok := f[key]
	return int64(len(b)), ok, nil
}

func (f fakeBucket) Get(_ context.Context, key string) (io.ReadCloser, bool, error) {
	b, ok := f[key]
	if !ok {
		return nil, false, nil
	}
	return io.NopCloser(bytes.NewReader(b)), true, nil
}

// audit-prune keeps a month a school hasn't archived, or whose archive doesn't match, and drops
// it (marking the archive pruned) once every school's copy checks out. It works on January 2001,
// a month no other test writes to.
func TestAuditPrune(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_OWNER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var tid uuid.UUID
	if err := pool.QueryRow(ctx, `select id from tenants order by id limit 1`).Scan(&tid); err != nil {
		t.Skip("no school in the database")
	}
	month := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	cutoff := month.AddDate(0, 1, 0)
	asSchool := func(fn func(pgx.Tx) error) {
		t.Helper()
		if err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, tid.String()); err != nil {
				return err
			}
			return fn(tx)
		}); err != nil {
			t.Fatal(err)
		}
	}
	asSchool(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select audit_log_partition($1)`, month); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from audit_archives where month = $1`, month); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from audit_digests where day >= $1 and day < $2`, month, cutoff); err != nil {
			return err
		}
		for i := range 2 {
			if _, err := tx.Exec(ctx, `insert into audit_log (id, tenant_id, occurred_at, actor_kind, action, entity_type, entity_id)
				values ($1, $2, $3, 'system', 'test.prune', 'test', $4)`, uuid.New(), tid, month.Add(time.Duration(i)*time.Hour), uuid.New()); err != nil {
				return err
			}
		}
		return nil
	})
	run := func(bucket fakeBucket, dry bool) string {
		t.Helper()
		var out []string
		if err := prune(ctx, pool, bucket, cutoff, dry, func(s string) { out = append(out, s) }); err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, "\n")
	}

	if got := run(fakeBucket{}, false); !strings.Contains(got, "keep audit_log_y2001m01") || !strings.Contains(got, "no archive") {
		t.Fatalf("unarchived: %s", got)
	}
	key := "audit/test/2001-01.jsonl.gz"
	file := []byte("0123456789") // 10 bytes, as the archive record says
	sum := sha256.Sum256(file)
	asSchool(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into audit_archives (tenant_id, month, object_key, sha256, entries, bytes)
			values ($1, $2, $3, 'x', 1, 10)`, tid, month, key)
		return err
	})
	if got := run(fakeBucket{key: file}, false); !strings.Contains(got, "the daily digests don't cover the month yet") {
		t.Fatalf("not hashed: %s", got)
	}
	asSchool(func(tx pgx.Tx) error {
		for d := month; d.Before(cutoff); d = d.AddDate(0, 0, 1) {
			if _, err := tx.Exec(ctx, `insert into audit_digests (tenant_id, day, entries, hash, prev_hash) values ($1, $2, 0, 'h', 'p')`,
				tid, d); err != nil {
				return err
			}
		}
		return nil
	})
	if got := run(fakeBucket{key: file}, false); !strings.Contains(got, "archive holds 1 entries, the database 2") {
		t.Fatalf("count mismatch: %s", got)
	}
	asSchool(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update audit_archives set entries = 2 where month = $1`, month)
		return err
	})
	if got := run(fakeBucket{}, false); !strings.Contains(got, "missing from the bucket") {
		t.Fatalf("missing object: %s", got)
	}
	// Right size, wrong content: the recorded hash ('x') doesn't match.
	if got := run(fakeBucket{key: file}, false); !strings.Contains(got, "no longer matches the hash") {
		t.Fatalf("hash mismatch: %s", got)
	}
	asSchool(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update audit_archives set sha256 = $2 where month = $1`, month, hex.EncodeToString(sum[:]))
		return err
	})
	if got := run(fakeBucket{key: file}, true); !strings.Contains(got, "would drop audit_log_y2001m01") {
		t.Fatalf("dry run: %s", got)
	}
	// A row written after the checks (here, between them and the drop) is caught under the
	// detach lock: nothing is dropped.
	asSchool(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into audit_log (id, tenant_id, occurred_at, actor_kind, action, entity_type, entity_id)
			values ($1, $2, $3, 'system', 'test.late', 'test', $4)`, uuid.New(), tid, month.Add(5*time.Hour), uuid.New())
		return err
	})
	if err := dropMonth(ctx, pool, []uuid.UUID{tid}, partition{name: "audit_log_y2001m01", month: month}); err == nil ||
		!strings.Contains(err.Error(), "3 entries under the lock, the archive holds 2") {
		t.Fatalf("late row: %v", err)
	}
	var still bool
	if err := pool.QueryRow(ctx, `select to_regclass('audit_log_y2001m01') is not null`).Scan(&still); err != nil || !still {
		t.Fatalf("partition gone after a refused drop: %v", err)
	}
	asSchool(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from audit_log where action = 'test.late' and occurred_at >= $1 and occurred_at < $2`, month, cutoff)
		return err
	})
	if got := run(fakeBucket{key: file}, false); !strings.Contains(got, "dropped audit_log_y2001m01") {
		t.Fatalf("drop: %s", got)
	}
	var gone bool
	if err := pool.QueryRow(ctx, `select to_regclass('audit_log_y2001m01') is null`).Scan(&gone); err != nil || !gone {
		t.Fatalf("partition still there: %v", err)
	}
	asSchool(func(tx pgx.Tx) error {
		var pruned *time.Time
		if err := tx.QueryRow(ctx, `select pruned_at from audit_archives where month = $1`, month).Scan(&pruned); err != nil {
			return err
		}
		if pruned == nil {
			t.Error("archive not marked pruned")
		}
		if _, err := tx.Exec(ctx, `delete from audit_archives where month = $1`, month); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `delete from audit_digests where day >= $1 and day < $2`, month, cutoff)
		return err
	})
}
