//go:build integration

package foundation

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/foundation/auditlog"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/objectstore"
)

// fakeArchive keeps what the archive job puts, by key.
type fakeArchive struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (f *fakeArchive) Put(_ context.Context, key, _ string, body io.Reader, size int64) error {
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if int64(len(b)) != size {
		return io.ErrShortWrite
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objs[key] = b
	return nil
}

// The audit log's storage (migration 00038): partitions are made ahead; each school's days are
// hashed in a chain that Verify checks, and a changed entry breaks its day; months past the hot
// window go to the archive as gzipped JSON lines with the hash recorded, once each.
func TestAuditStorage(t *testing.T) {
	a := integrationApp(t)
	slug := throwawaySchool(t)
	now := time.Now().UTC()
	month := func(back int) time.Time {
		m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		return m.AddDate(0, -back, 0)
	}
	old1, old2 := month(30).AddDate(0, 0, 2), month(27).AddDate(0, 0, 5)
	recent := now.AddDate(0, 0, -2)
	var tamper uuid.UUID
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		for _, m := range []time.Time{old1, old2, recent} {
			if _, err := tx.Exec(ctx, `select audit_log_partition($1)`, m); err != nil {
				return err
			}
		}
		add := func(at time.Time, n int) error {
			for i := range n {
				id := uuid.New()
				if at.Equal(recent) && i == 0 {
					tamper = id
				}
				if _, err := tx.Exec(ctx, `insert into audit_log (id, tenant_id, occurred_at, actor_kind, action, entity_type,
					entity_id, after, reason) values ($1, $2, $3, 'system', 'staff.update', 'staff', $4, '{"StaffNumber":"T-1"}', 'test')`,
					id, tid, at.Add(time.Duration(i)*time.Minute), uuid.New()); err != nil {
					return err
				}
			}
			return nil
		}
		for _, x := range []struct {
			at time.Time
			n  int
		}{{old1, 3}, {old2, 2}, {recent, 4}} {
			if err := add(x.at, x.n); err != nil {
				return err
			}
		}
		return nil
	})

	arch := &fakeArchive{objs: map[string][]byte{}}
	jobs := a.AuditJobs(arch, 24)
	ctx := actor.With(asTenant(t, a, slug), actor.System(actor.KindJob))

	// Partitions ahead: three months on exist.
	parts := auditlog.PoolPartitions{Pool: a.DB().Pool()}
	if _, err := parts.AddPartitions(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	ahead := month(-3)
	var exists bool
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select to_regclass($1) is not null`, "audit_log_y"+ahead.Format("2006")+"m"+ahead.Format("01")).Scan(&exists)
	})
	if !exists {
		t.Fatalf("no partition for %s", ahead.Format("2006-01"))
	}

	// Nothing is archived before the chain covers it.
	if got, err := jobs.ArchiveOld(ctx); err != nil || got != 0 {
		t.Fatalf("archived %d months before any digest: %v", got, err)
	}

	// Digests: every day from the first entry to yesterday, once (a long history over a few runs).
	total := 0
	for run := 0; run < 10; run++ {
		n, err := jobs.Digest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
		total += n
	}
	if want := int(utcDay(now).Sub(utcDay(old1)).Hours() / 24); total != want {
		t.Fatalf("digested %d days, want %d", total, want)
	}
	if broken, err := jobs.Verify(ctx, old1, now); err != nil || len(broken) != 0 {
		t.Fatalf("verify: %v %+v", err, broken)
	}

	// Archive: the two old months, once each, hashed as recorded.
	got, err := jobs.ArchiveOld(ctx)
	if err != nil || got != 2 {
		t.Fatalf("archived %d: %v", got, err)
	}
	if again, err := jobs.ArchiveOld(ctx); err != nil || again != 0 {
		t.Fatalf("archived again %d: %v", again, err)
	}
	key := "audit/" + slug + "/" + old1.Format("2006-01") + ".jsonl.gz"
	body, ok := arch.objs[key]
	if !ok {
		t.Fatalf("no %s in %v", key, keys(arch.objs))
	}
	var recorded string
	var entries int
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select sha256, entries from audit_archives where month = $1`,
			time.Date(old1.Year(), old1.Month(), 1, 0, 0, 0, 0, time.UTC)).Scan(&recorded, &entries)
	})
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != recorded || entries != 3 {
		t.Fatalf("recorded %s/%d, file %x", recorded, entries, sum)
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(zr)
	lines := 0
	for sc.Scan() {
		var l map[string]any
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil || l["action"] != "staff.update" || l["reason"] != "test" {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		lines++
	}
	if lines != 3 {
		t.Fatalf("%d lines", lines)
	}

	// A changed entry breaks its day's digest.
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `update audit_log set reason = 'rewritten' where id = $1`, tamper)
		return err
	})
	broken, err := jobs.Verify(ctx, old1, now)
	if err != nil || len(broken) != 1 || !broken[0].Day.Equal(utcDay(recent)) || broken[0].Why != auditlog.BrokenChanged {
		t.Fatalf("after a rewrite: %v %+v", err, broken)
	}

	// A day cut out of the chain (its entries and digest deleted together) is missing, even when
	// the range starts right after it; a digest whose link was rewritten is unlinked.
	cut := utcDay(old2).AddDate(0, 0, 1)
	owner(t, a, slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `delete from audit_digests where day = $1`, cut)
		return err
	})
	broken, err = jobs.Verify(ctx, cut.AddDate(0, 0, 1), cut.AddDate(0, 0, 3))
	if err != nil || len(broken) != 1 || broken[0].Why != auditlog.BrokenUnlinked {
		t.Fatalf("range after the cut: %v %+v", err, broken)
	}
	broken, err = jobs.Verify(ctx, cut.AddDate(0, 0, -3), cut.AddDate(0, 0, 3))
	if err != nil || len(broken) != 2 || broken[0].Why != auditlog.BrokenMissing || !broken[0].Day.Equal(cut) ||
		broken[1].Why != auditlog.BrokenUnlinked {
		t.Fatalf("range over the cut: %v %+v", err, broken)
	}
}

// The archive's real bucket, when one is configured (S3_ENDPOINT): a put object is there at its size.
func TestAuditArchiveBucket(t *testing.T) {
	if os.Getenv("S3_ENDPOINT") == "" {
		t.Skip("no S3_ENDPOINT")
	}
	s3 := objectstore.New(objectstore.Config{Endpoint: os.Getenv("S3_ENDPOINT"), Region: os.Getenv("S3_REGION"),
		Bucket: os.Getenv("S3_BUCKET"), AccessKey: os.Getenv("S3_ACCESS_KEY"), SecretKey: os.Getenv("S3_SECRET_KEY")})
	key := "audit/test/" + uuid.NewString() + ".jsonl.gz"
	data := []byte(strings.Repeat("{}\n", 100))
	if err := s3.Put(context.Background(), key, "application/gzip", bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	if size, ok, err := s3.Size(context.Background(), key); err != nil || !ok || size != int64(len(data)) {
		t.Fatalf("size %d %v %v", size, ok, err)
	}
}

func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
