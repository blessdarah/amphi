package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"unisys/internal/platform/objectstore"
)

// auditPrune drops the audit log's months older than the hot window once every school's copy
// of the month is safely in the archive (migration 00038). It runs as the owner role: the app can
// never delete audit entries. For each month it checks, school by school, that
//   - audit_archives records the month,
//   - the record's entry count equals the rows still in the database, and
//   - the object is in the bucket at the recorded size, and its content has the recorded hash;
//
// only then is the partition detached, counted again under the lock, dropped, and the records
// marked pruned. With -dry-run
// it prints what it would do.
//
//	migrate audit-prune [-hot 24] [-dry-run]
func auditPrune(ctx context.Context, ownerURL string, args []string, getenv func(string) string) error {
	fs := flag.NewFlagSet("audit-prune", flag.ContinueOnError)
	hot := fs.Int("hot", envInt(getenv("AUDIT_HOT_MONTHS"), 24), "months kept in the database")
	dry := fs.Bool("dry-run", false, "print what would be dropped, change nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *hot < 1 {
		return errors.New("audit-prune: -hot must be at least 1")
	}
	pool, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	var store bucket
	if getenv("S3_ENDPOINT") != "" {
		store = objectstore.New(objectstore.Config{Endpoint: getenv("S3_ENDPOINT"), Region: or(getenv("S3_REGION"), "us-east-1"),
			Bucket: or(getenv("S3_BUCKET"), "unisys"), AccessKey: getenv("S3_ACCESS_KEY"), SecretKey: getenv("S3_SECRET_KEY")})
	}
	now := time.Now().UTC()
	cutoff := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -*hot, 0)
	return prune(ctx, pool, store, cutoff, *dry, func(s string) { fmt.Println("audit-prune: " + s) })
}

// prune drops the months that end on or before cutoff and whose every school's archive checks
// out; say reports each month's outcome.
func prune(ctx context.Context, pool *pgxpool.Pool, store bucket, cutoff time.Time, dry bool, say func(string)) error {
	months, err := oldPartitions(ctx, pool, cutoff)
	if err != nil {
		return err
	}
	if len(months) == 0 {
		say("nothing before " + cutoff.Format("2006-01"))
		return nil
	}
	tenants, err := allTenants(ctx, pool)
	if err != nil {
		return err
	}
	for _, p := range months {
		why, err := monthUnsafe(ctx, pool, store, tenants, p)
		if err != nil {
			return err
		}
		switch {
		case why != "":
			say(fmt.Sprintf("keep %s: %s", p.name, why))
		case dry:
			say("would drop " + p.name)
		default:
			if err := dropMonth(ctx, pool, tenants, p); err != nil {
				return fmt.Errorf("drop %s: %w", p.name, err)
			}
			say("dropped " + p.name)
		}
	}
	return nil
}

// bucket is the archive as prune reads it: an object's size, and its content to check the hash.
type bucket interface {
	Size(ctx context.Context, key string) (int64, bool, error)
	Get(ctx context.Context, key string) (io.ReadCloser, bool, error)
}

type partition struct {
	name  string
	month time.Time
}

var partitionName = regexp.MustCompile(`^audit_log_y(\d{4})m(\d{2})$`)

// oldPartitions are audit_log's monthly partitions that end on or before cutoff, oldest first.
func oldPartitions(ctx context.Context, pool *pgxpool.Pool, cutoff time.Time) ([]partition, error) {
	rows, err := pool.Query(ctx, `select c.relname from pg_inherits i join pg_class c on c.oid = i.inhrelid
	  where i.inhparent = 'audit_log'::regclass`)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var out []partition
	for _, n := range names {
		m := partitionName.FindStringSubmatch(n)
		if m == nil {
			continue // the default partition stays
		}
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		start := time.Date(y, time.Month(mo), 1, 0, 0, 0, 0, time.UTC)
		if !start.AddDate(0, 1, 0).After(cutoff) {
			out = append(out, partition{name: n, month: start})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].month.Before(out[j].month) })
	return out, nil
}

func allTenants(ctx context.Context, pool *pgxpool.Pool) ([]uuid.UUID, error) {
	rows, err := pool.Query(ctx, `select id from tenants order by id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// monthUnsafe says why a month can't go yet ("" when every school's copy checks out).
func monthUnsafe(ctx context.Context, pool *pgxpool.Pool, store bucket, tenants []uuid.UUID, p partition) (string, error) {
	for _, t := range tenants {
		var rows int
		var key, sum string
		var entries int
		var bytes int64
		var archived, digested bool
		err := asTenant(ctx, pool, t, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, fmt.Sprintf(`select count(*) from %s`, pgx.Identifier{p.name}.Sanitize())).Scan(&rows); err != nil {
				return err
			}
			var err error
			if digested, err = monthDigested(ctx, tx, p.month); err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `select object_key, sha256, entries, bytes from audit_archives where month = $1`, p.month).
				Scan(&key, &sum, &entries, &bytes)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			archived = err == nil
			return err
		})
		if err != nil {
			return "", err
		}
		switch {
		case rows == 0:
			continue
		case !archived:
			return fmt.Sprintf("school %s has %d entries and no archive", t, rows), nil
		case !digested:
			return fmt.Sprintf("school %s: the daily digests don't cover the month yet", t), nil
		case entries != rows:
			return fmt.Sprintf("school %s: archive holds %d entries, the database %d", t, entries, rows), nil
		case store == nil:
			return "S3_ENDPOINT is not set, so the archive can't be checked", nil
		}
		size, ok, err := store.Size(ctx, key)
		if err != nil {
			return "", err
		}
		if !ok || size != bytes {
			return fmt.Sprintf("school %s: %s is missing from the bucket or its size changed", t, key), nil
		}
		// The size can match a replaced or damaged file: read it back and check the recorded hash.
		got, err := objectHash(ctx, store, key)
		if err != nil {
			return "", err
		}
		if got != sum {
			return fmt.Sprintf("school %s: %s no longer matches the hash recorded when it was archived", t, key), nil
		}
	}
	return "", nil
}

// objectHash is the SHA-256 of an object's content, hex; "" when there is no such object.
func objectHash(ctx context.Context, store bucket, key string) (string, error) {
	body, ok, err := store.Get(ctx, key)
	if err != nil || !ok {
		return "", err
	}
	defer func() { _ = body.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, body); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// monthDigested is whether the school's digest chain covers the month: a digest for every day
// from the month's start (or the chain's first day, when the chain starts inside the month and no
// entry of the month comes before it) to its end. Pruned before it is hashed, a month's entries
// would never be in the chain.
func monthDigested(ctx context.Context, tx pgx.Tx, month time.Time) (bool, error) {
	end := month.AddDate(0, 1, 0)
	var first *time.Time
	if err := tx.QueryRow(ctx, `select min(day) from audit_digests`).Scan(&first); err != nil || first == nil {
		return false, err
	}
	lo := month
	if first.After(lo) {
		var before int
		if err := tx.QueryRow(ctx, `select count(*) from audit_log where occurred_at >= $1 and occurred_at < $2`, month, *first).
			Scan(&before); err != nil || before > 0 {
			return false, err
		}
		lo = *first
	}
	if !lo.Before(end) {
		return false, nil
	}
	var n int
	if err := tx.QueryRow(ctx, `select count(*) from audit_digests where day >= $1 and day < $2`, lo, end).Scan(&n); err != nil {
		return false, err
	}
	return n == int(end.Sub(lo).Hours()/24), nil
}

// dropMonth detaches and drops the partition and marks every school's archive of it pruned.
func dropMonth(ctx context.Context, pool *pgxpool.Pool, tenants []uuid.UUID, p partition) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		name := pgx.Identifier{p.name}.Sanitize()
		// Detaching locks the partition against writes until the end of this transaction. The
		// checks ran before it, so count again under the lock: a row written since (an owner's
		// backfill, a transaction that began in the month) would otherwise be dropped unarchived.
		if _, err := tx.Exec(ctx, `alter table audit_log detach partition `+name); err != nil {
			return err
		}
		for _, t := range tenants {
			if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, t.String()); err != nil {
				return err
			}
			var rows, entries int
			if err := tx.QueryRow(ctx, `select count(*) from `+name).Scan(&rows); err != nil {
				return err
			}
			if rows == 0 {
				continue
			}
			err := tx.QueryRow(ctx, `select entries from audit_archives where month = $1`, p.month).Scan(&entries)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && entries != rows) {
				return fmt.Errorf("school %s: %d entries under the lock, the archive holds %d; nothing dropped", t, rows, entries)
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `drop table `+name); err != nil {
			return err
		}
		for _, t := range tenants {
			if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, t.String()); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update audit_archives set pruned_at = now() where month = $1`, p.month); err != nil {
				return err
			}
		}
		return nil
	})
}

// asTenant runs fn with app.tenant_id set, so the tenant policy shows that school's rows.
func asTenant(ctx context.Context, pool *pgxpool.Pool, t uuid.UUID, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select set_config('app.tenant_id', $1, true)`, t.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

func envInt(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
