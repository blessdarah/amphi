//go:build integration

// Package platform tests the plumbing against the real database.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/audit"
	"unisys/internal/database"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/server"
	"unisys/internal/server/servertest"
	"unisys/internal/tenancy"
)

// The dispatcher against Postgres (ADR-004). Events are due an hour from now and the test's
// dispatcher runs on a clock set to then, so a worker running locally (make dev) never claims
// them, and each test only sees its own throwaway school.

type testClock struct{ ns atomic.Int64 }

func (c *testClock) Now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *testClock) advance(d time.Duration) { c.ns.Add(int64(d)) }

type rig struct {
	t    *testing.T
	a    *server.App
	slug string
	tid  uuid.UUID
	due  time.Time
	clk  *testClock
	reg  *outbox.Registry
}

func newRig(t *testing.T) *rig {
	a := servertest.Start(t)
	slug := servertest.ThrowawaySchool(t)
	r := &rig{t: t, a: a, slug: slug, tid: servertest.TenantBySlug(t, a, slug).ID, clk: &testClock{},
		due: time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond), reg: outbox.NewRegistry()}
	r.clk.ns.Store(r.due.UnixNano())
	return r
}

func (r *rig) dispatcher(o outbox.Options) *outbox.Dispatcher {
	o.Clock, o.Tenant = r.clk, &r.tid
	return outbox.NewDispatcher(r.a.DB(), r.reg, r.a.Tenants(), o)
}

// drain runs the dispatcher until nothing is due at the current test time.
func (r *rig) drain(d *outbox.Dispatcher) {
	r.t.Helper()
	for {
		n, err := d.RunOnce(context.Background())
		if err != nil {
			r.t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

func (r *rig) insert(typ string, aggregate uuid.UUID, seq int64) uuid.UUID {
	r.t.Helper()
	id := uuid.New()
	servertest.Owner(r.t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, tid uuid.UUID) error {
		_, err := tx.Exec(ctx, `insert into outbox_events (id, tenant_id, type, aggregate_id, aggregate_seq, payload, occurred_at, next_attempt_at)
			values ($1, $2, $3, $4, $5, '{"n":1}', clock_timestamp(), $6)`, id, tid, typ, aggregate, seq, r.due)
		return err
	})
	return id
}

type eventState struct {
	delivered bool
	dead      bool
	attempts  int
	next      time.Time
	lastError string
}

func (r *rig) state(id uuid.UUID) eventState {
	r.t.Helper()
	var s eventState
	var msg *string
	servertest.Owner(r.t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select delivered_at is not null, dead_lettered, attempts, next_attempt_at, last_error
			from outbox_events where id = $1`, id).Scan(&s.delivered, &s.dead, &s.attempts, &s.next, &msg)
	})
	if msg != nil {
		s.lastError = *msg
	}
	return s
}

func (r *rig) handledBy(id uuid.UUID) int {
	r.t.Helper()
	var n int
	servertest.Owner(r.t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select count(*) from inbox_handled where event_id = $1`, id).Scan(&n)
	})
	return n
}

func TestOutboxDelivery(t *testing.T) {
	r := newRig(t)
	var runs atomic.Int32
	var got outbox.Envelope
	var tenantSetting string
	var who actor.Actor
	r.reg.Subscribe("test.Happened.v1", "test.first", func(ctx context.Context, e outbox.Envelope) error {
		runs.Add(1)
		got = e
		who, _ = actor.From(ctx)
		return database.Conn(ctx).QueryRow(ctx, `select current_setting('app.tenant_id')`).Scan(&tenantSetting)
	})
	agg := uuid.New()
	id := r.insert("test.Happened.v1", agg, 1)
	other := r.insert("test.NobodyListens.v1", uuid.New(), 1)
	d := r.dispatcher(outbox.Options{})
	r.drain(d)

	if runs.Load() != 1 || got.ID != id || got.AggregateID != agg || got.Seq != 1 || got.TenantID != r.tid {
		t.Fatalf("delivered %d times: %+v", runs.Load(), got)
	}
	var payload map[string]int
	if err := json.Unmarshal(got.Payload, &payload); err != nil || payload["n"] != 1 {
		t.Fatalf("payload %s: %v", got.Payload, err)
	}
	if tenantSetting != r.tid.String() || who.Kind != actor.KindSystem {
		t.Fatalf("ran as tenant %q, actor %+v", tenantSetting, who)
	}
	if s := r.state(id); !s.delivered || s.attempts != 1 || r.handledBy(id) != 1 {
		t.Fatalf("state: %+v", s)
	}
	if s := r.state(other); !s.delivered {
		t.Fatalf("an event nobody subscribes to is done at once: %+v", s)
	}

	// Delivered again (a crash before delivered_at was written): the handler doesn't run twice.
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `update outbox_events set delivered_at = null, next_attempt_at = $2 where id = $1`, id, r.due)
		return err
	})
	r.drain(d)
	if runs.Load() != 1 || !r.state(id).delivered {
		t.Fatalf("redelivery ran the handler: %d", runs.Load())
	}
}

func TestOutboxRetriesOnlyTheFailedSubscriber(t *testing.T) {
	r := newRig(t)
	var good, bad atomic.Int32
	entity := uuid.New()
	r.reg.Subscribe("test.Happened.v1", "test.good", func(context.Context, outbox.Envelope) error { good.Add(1); return nil })
	r.reg.Subscribe("test.Happened.v1", "test.bad", func(ctx context.Context, _ outbox.Envelope) error {
		if bad.Add(1) == 1 { // writes, then fails: the write must roll back
			if err := audit.Record(ctx, "test.write", "test", entity, nil, map[string]int{"n": 1}, ""); err != nil {
				return err
			}
			return errors.New("first time fails")
		}
		return nil
	})
	id := r.insert("test.Happened.v1", uuid.New(), 1)
	d := r.dispatcher(outbox.Options{})
	r.drain(d)

	s := r.state(id)
	if s.delivered || s.attempts != 1 || !s.next.Equal(r.due.Add(2*time.Second)) || s.lastError == "" {
		t.Fatalf("after a failure: %+v (due %v)", s, r.due)
	}
	if n := r.handledBy(id); n != 1 || good.Load() != 1 {
		t.Fatalf("the good subscriber is done: inbox %d, ran %d", n, good.Load())
	}
	var audits int
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select count(*) from audit_log where entity_id = $1`, entity).Scan(&audits)
	})
	if audits != 0 {
		t.Fatal("a failed handler's writes must roll back")
	}

	r.drain(d) // not due yet
	if bad.Load() != 1 {
		t.Fatal("retried before its backoff")
	}
	r.clk.advance(3 * time.Second)
	r.drain(d)
	if s := r.state(id); !s.delivered || s.attempts != 2 || s.lastError != "" || good.Load() != 1 || bad.Load() != 2 {
		t.Fatalf("after retry: %+v, good %d, bad %d", s, good.Load(), bad.Load())
	}
}

func TestOutboxKeepsAggregateOrder(t *testing.T) {
	r := newRig(t)
	var mu sync.Mutex
	var seen []int64
	failFirst := true
	r.reg.Subscribe("test.Happened.v1", "test.order", func(_ context.Context, e outbox.Envelope) error {
		mu.Lock()
		defer mu.Unlock()
		if e.Seq == 1 && failFirst {
			failFirst = false
			return errors.New("not yet")
		}
		seen = append(seen, e.Seq)
		return nil
	})
	agg := uuid.New()
	first := r.insert("test.Happened.v1", agg, 1) // sequence numbers may have gaps
	second := r.insert("test.Happened.v1", agg, 3)
	third := r.insert("test.Happened.v1", agg, 7)
	d := r.dispatcher(outbox.Options{})
	r.drain(d)
	if len(seen) != 0 || r.state(second).attempts != 0 {
		t.Fatalf("later events ran while the first is failing: %v", seen)
	}
	r.clk.advance(3 * time.Second)
	r.drain(d)
	if len(seen) != 3 || seen[0] != 1 || seen[1] != 3 || seen[2] != 7 {
		t.Fatalf("order: %v", seen)
	}
	for _, id := range []uuid.UUID{first, second, third} {
		if !r.state(id).delivered {
			t.Fatalf("%s not delivered", id)
		}
	}
}

func TestOutboxDeadLetter(t *testing.T) {
	r := newRig(t)
	var after atomic.Int32
	r.reg.Subscribe("test.Poison.v1", "test.poison", func(context.Context, outbox.Envelope) error { return errors.New("always") })
	r.reg.Subscribe("test.After.v1", "test.after", func(context.Context, outbox.Envelope) error { after.Add(1); return nil })
	agg := uuid.New()
	poison := r.insert("test.Poison.v1", agg, 1)
	blocked := r.insert("test.After.v1", agg, 2)
	free := r.insert("test.After.v1", uuid.New(), 1)
	d := r.dispatcher(outbox.Options{MaxAttempts: 3})
	for range 4 {
		r.drain(d)
		r.clk.advance(time.Minute)
	}
	if s := r.state(poison); !s.dead || s.delivered || s.attempts != 3 || s.lastError == "" {
		t.Fatalf("poison: %+v", s)
	}
	if s := r.state(blocked); s.delivered || s.attempts != 0 {
		t.Fatalf("a later event of a dead-lettered aggregate must wait: %+v", s)
	}
	if s := r.state(free); !s.delivered || after.Load() != 1 {
		t.Fatalf("other aggregates keep flowing: %+v, ran %d", s, after.Load())
	}
}

func TestOutboxLeaseExpires(t *testing.T) {
	r := newRig(t)
	var runs atomic.Int32
	r.reg.Subscribe("test.Happened.v1", "test.lease", func(context.Context, outbox.Envelope) error { runs.Add(1); return nil })
	id := r.insert("test.Happened.v1", uuid.New(), 1)
	// A worker claimed it and died: attempts raised, leased for two minutes, nothing else.
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		_, err := tx.Exec(ctx, `update outbox_events set attempts = 1, next_attempt_at = $2 where id = $1`, id, r.due.Add(2*time.Minute))
		return err
	})
	d := r.dispatcher(outbox.Options{})
	r.drain(d)
	if runs.Load() != 0 {
		t.Fatal("claimed during another worker's lease")
	}
	r.clk.advance(2*time.Minute + time.Second)
	r.drain(d)
	if s := r.state(id); !s.delivered || s.attempts != 2 || runs.Load() != 1 {
		t.Fatalf("after the lease: %+v, ran %d", s, runs.Load())
	}
}

func TestOutboxConcurrentWorkers(t *testing.T) {
	r := newRig(t)
	var mu sync.Mutex
	runs := map[uuid.UUID]int{}
	r.reg.Subscribe("test.Happened.v1", "test.concurrent", func(_ context.Context, e outbox.Envelope) error {
		mu.Lock()
		defer mu.Unlock()
		runs[e.ID]++
		return nil
	})
	ids := make([]uuid.UUID, 0, 40)
	for range 40 {
		ids = append(ids, r.insert("test.Happened.v1", uuid.New(), 1))
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		d := r.dispatcher(outbox.Options{Batch: 5})
		go func() { defer wg.Done(); r.drain(d) }()
	}
	wg.Wait()
	r.drain(r.dispatcher(outbox.Options{})) // whatever a worker skipped while another held it
	for _, id := range ids {
		if runs[id] != 1 || !r.state(id).delivered {
			t.Fatalf("%s ran %d times, %+v", id, runs[id], r.state(id))
		}
	}
}

func TestOutboxWakesOnNotify(t *testing.T) {
	r := newRig(t)
	done := make(chan struct{}, 1)
	r.reg.Subscribe("test.Happened.v1", "test.notify", func(context.Context, outbox.Envelope) error {
		done <- struct{}{}
		return nil
	})
	d := r.dispatcher(outbox.Options{Poll: time.Hour}) // only NOTIFY can wake it
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- d.Run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for d.Alive(ctx) != nil && time.Now().Before(deadline) { // first loop finished
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // LISTEN is up
	r.insert("test.Happened.v1", uuid.New(), 1)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("NOTIFY did not wake the dispatcher")
	}
	cancel()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
}

// The platform role may change delivery state only.
func TestOutboxPlatformGrant(t *testing.T) {
	r := newRig(t)
	id := r.insert("test.Happened.v1", uuid.New(), 1)
	for _, sql := range []string{
		`update outbox_events set payload = '{}' where id = $1`,
		`update outbox_events set type = 'x' where id = $1`,
		`update outbox_events set tenant_id = gen_random_uuid() where id = $1`,
		`delete from outbox_events where id = $1`,
	} {
		_, err := r.a.DB().Platform().Exec(context.Background(), sql, id)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "42501" {
			t.Errorf("%s: want permission denied, got %v", sql, err)
		}
	}
}

// Publishing in a transaction that rolls back leaves no event.
func TestOutboxPublishRollsBack(t *testing.T) {
	r := newRig(t)
	agg := uuid.New()
	ctx := tenancy.With(context.Background(), servertest.TenantBySlug(t, r.a, r.slug))
	err := r.a.DB().Tx(ctx, func(ctx context.Context) error {
		if err := outbox.Publish(ctx, testEvent{agg}, 1); err != nil {
			return err
		}
		return errors.New("use case failed")
	})
	if err == nil || err.Error() != "use case failed" {
		t.Fatal(err)
	}
	var n int
	servertest.Owner(t, r.a, r.slug, func(ctx context.Context, tx pgx.Tx, _ uuid.UUID) error {
		return tx.QueryRow(ctx, `select count(*) from outbox_events where aggregate_id = $1`, agg).Scan(&n)
	})
	if n != 0 {
		t.Fatalf("%d events survived the rollback", n)
	}
}

type testEvent struct{ id uuid.UUID }

func (testEvent) EventType() string        { return "test.Happened.v1" }
func (e testEvent) AggregateID() uuid.UUID { return e.id }
