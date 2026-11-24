package outbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"unisys/internal/database"
	"unisys/internal/platform/clock"
)

// Options tune the dispatcher. Zero values take the defaults.
type Options struct {
	Batch          int           // events per claim (100)
	Poll           time.Duration // fallback when no NOTIFY arrives (2 s)
	Lease          time.Duration // how long a claim holds an event (2 min)
	HandlerTimeout time.Duration // per subscriber (20 s, under the worker's stop grace)
	Concurrency    int           // events delivered at once (4)
	MaxAttempts    int           // then the event is dead-lettered (10)
	Clock          clock.Clock
	Tenant         *uuid.UUID            // only this school's events (tests); nil = all
	Metrics        prometheus.Registerer // where to register the dispatcher's metrics; nil = nowhere
}

func (o Options) withDefaults() Options {
	if o.Batch <= 0 {
		o.Batch = 100
	}
	if o.Poll <= 0 {
		o.Poll = 2 * time.Second
	}
	if o.Lease <= 0 {
		o.Lease = 2 * time.Minute
	}
	if o.HandlerTimeout <= 0 {
		o.HandlerTimeout = 20 * time.Second
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 4
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = 10
	}
	if o.Clock == nil {
		o.Clock = clock.System{}
	}
	return o
}

const (
	lagEvery     = 15 * time.Second // how often the backlog gauges are refreshed
	lagLogEvery  = time.Minute
	lagAlert     = 30 * time.Second // ADR-004: alert when the oldest pending event is older
	finishWithin = 5 * time.Second  // recording an outcome, even during shutdown
	maxErrorText = 2000
)

// Dispatcher delivers pending events (runs in cmd/worker, ADR-004).
//
//  1. Wake on LISTEN outbox, or every poll interval.
//  2. Claim due events in one short transaction: attempts+1, next_attempt_at = the lease's end.
//  3. Per event × subscriber: its tenant, its own Tx, inbox_handled, then the handler.
//  4. All succeeded → delivered_at. Failure → backoff 2ⁿ s (max 10 min), dead-letter after 10.
//  5. Order within an aggregate: an event waits while an earlier one is undelivered.
//
// No transaction stays open across handlers. If a worker dies, its leases expire and another
// takes over; inbox_handled stops a subscriber's work from happening twice.
type Dispatcher struct {
	pool     *pgxpool.Pool
	store    store
	deliver  Deliverer
	o        Options
	m        metrics
	lastLoop atomic.Int64 // unix nanos of the last sign of progress
	lagLog   time.Time    // last lag warning; only the Run goroutine touches it
}

// NewDispatcher builds a dispatcher on the platform pool, delivering to r's subscribers.
func NewDispatcher(db *database.DB, r *Registry, tenants TenantLoader, o Options) *Dispatcher {
	o = o.withDefaults()
	return &Dispatcher{
		pool:    db.Platform(),
		store:   pgStore{db.Platform()},
		o:       o,
		m:       newMetrics(o.Metrics),
		deliver: localDeliverer{db: db, registry: r, tenants: tenants, timeout: o.HandlerTimeout}}
}

var errNoPlatformPool = errors.New("outbox: the dispatcher needs DATABASE_PLATFORM_URL")

// Run blocks until ctx is cancelled.
func (d *Dispatcher) Run(ctx context.Context) error {
	if d.pool == nil {
		return errNoPlatformPool
	}
	wake := make(chan struct{}, 1)
	var wg sync.WaitGroup
	wg.Go(func() { ; d.listen(ctx, wake) })
	defer wg.Wait()

	poll := time.NewTicker(d.o.Poll)
	defer poll.Stop()
	lag := time.NewTicker(lagEvery)
	defer lag.Stop()
	d.reportLag(ctx)
	for {
		d.drain(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-lag.C:
			d.reportLag(ctx)
		case <-wake:
		case <-poll.C:
		}
	}
}

// drain claims until nothing is due: delivering an event can make the next one of its
// aggregate due straight away.
func (d *Dispatcher) drain(ctx context.Context) {
	for ctx.Err() == nil {
		n, err := d.RunOnce(ctx)
		d.touch()
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "outbox dispatch failed", "err", err)
		}
		if err != nil || n == 0 {
			return
		}
	}
}

// RunOnce claims one batch and delivers it, returning how many events it claimed.
func (d *Dispatcher) RunOnce(ctx context.Context) (int, error) {
	now := d.o.Clock.Now()
	batch, err := d.store.claim(ctx, now, now.Add(d.o.Lease), d.o.Batch, d.o.Tenant)
	if err != nil {
		return 0, err
	}
	slices.SortFunc(batch, func(a, b claimed) int {
		if c := a.OccurredAt.Compare(b.OccurredAt); c != 0 {
			return c
		}
		return slices.Compare(a.ID[:], b.ID[:])
	})

	// A claim holds at most one event per aggregate, so these can run side by side.
	slots := make(chan struct{}, d.o.Concurrency)
	var wg sync.WaitGroup
	for _, e := range batch {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			d.process(ctx, e)
			d.touch()
		}()
	}
	wg.Wait()
	return len(batch), nil
}

// process delivers one claimed event and records the outcome.
func (d *Dispatcher) process(ctx context.Context, e claimed) {
	now := d.o.Clock.Now()
	if ctx.Err() != nil || now.Add(d.o.HandlerTimeout).After(e.LeaseUntil) {
		d.m.outcome(e.Type, outcomeReleased)
		d.finish(ctx, "release", func(ctx context.Context) error { return d.store.release(ctx, e, now) })
		return
	}
	started := time.Now()
	err := d.deliver.Deliver(ctx, e.Envelope)
	d.m.took(e.Type, time.Since(started))
	now = d.o.Clock.Now()
	switch {
	case err == nil:
		d.m.outcome(e.Type, outcomeDelivered)
		d.finish(ctx, "mark delivered", func(ctx context.Context) error { return d.store.delivered(ctx, e, now) })
	case ctx.Err() != nil: // shutting down: not the event's fault
		d.m.outcome(e.Type, outcomeReleased)
		d.finish(ctx, "release", func(ctx context.Context) error { return d.store.release(ctx, e, now) })
	default:
		dead := e.Attempts >= d.o.MaxAttempts
		log, outcome := slog.WarnContext, outcomeRetried
		if dead {
			log, outcome = slog.ErrorContext, outcomeDeadLettered // someone has to look at this event
		}
		d.m.outcome(e.Type, outcome)
		log(ctx, "outbox delivery failed", "event_id", e.ID, "tenant_id", e.TenantID, "type", e.Type,
			"attempt", e.Attempts, "dead_lettered", dead, "err", err)
		msg := err.Error()
		if len(msg) > maxErrorText {
			msg = msg[:maxErrorText]
		}
		retry := now.Add(retryDelay(e.Attempts))
		d.finish(ctx, "mark failed", func(ctx context.Context) error { return d.store.failed(ctx, e, retry, dead, msg) })
	}
}

// finish records an outcome even if the worker is stopping. If it can't, the lease expires
// and the event is claimed again, which inbox_handled makes harmless.
func (d *Dispatcher) finish(ctx context.Context, what string, fn func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishWithin)
	defer cancel()
	if err := fn(ctx); err != nil {
		slog.ErrorContext(ctx, "outbox: could not "+what, "err", err)
	}
}

// listen wakes the loop on NOTIFY outbox. If the connection drops, polling carries on alone.
func (d *Dispatcher) listen(ctx context.Context, wake chan<- struct{}) {
	for ctx.Err() == nil {
		err := d.listenOnce(ctx, wake)
		if ctx.Err() != nil {
			return
		}
		slog.WarnContext(ctx, "outbox: LISTEN lost, polling until it is back", "err", err)
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

func (d *Dispatcher) listenOnce(ctx context.Context, wake chan<- struct{}) error {
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	defer func() { // close it, so a connection still listening never goes back in the pool
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = conn.Conn().Close(cctx)
	}()
	if _, err := conn.Exec(ctx, "listen outbox"); err != nil {
		return err
	}
	for {
		if _, err := conn.Conn().WaitForNotification(ctx); err != nil {
			return err
		}
		select {
		case wake <- struct{}{}:
		default: // a wake-up is already pending
		}
	}
}

// reportLag refreshes the backlog gauges (outbox_oldest_pending_seconds is the ADR-004 alert)
// and warns in the log at most once a minute while delivery is behind.
func (d *Dispatcher) reportLag(ctx context.Context) {
	l, err := d.store.lag(ctx, d.o.Clock.Now())
	if err != nil {
		if ctx.Err() == nil {
			slog.ErrorContext(ctx, "outbox: lag check failed", "err", err)
		}
		return
	}
	d.m.backlog(l)
	if (l.oldest > lagAlert || l.dead > 0) && time.Since(d.lagLog) >= lagLogEvery {
		d.lagLog = time.Now()
		slog.WarnContext(ctx, "outbox lag", "outbox_oldest_pending_seconds", int(l.oldest.Seconds()),
			"outbox_pending", l.pending, "outbox_dead_lettered", l.dead)
	}
}

func (d *Dispatcher) touch() { d.lastLoop.Store(time.Now().UnixNano()) }

var errStalled = errors.New("outbox: dispatcher loop stalled")

// Alive is a readiness check: the loop has shown progress recently. A stuck loop means events
// stop flowing, so the worker is not ready.
func (d *Dispatcher) Alive(context.Context) error {
	limit := max(5*d.o.Poll, d.o.HandlerTimeout+10*time.Second)
	last := d.lastLoop.Load()
	if last == 0 || time.Since(time.Unix(0, last)) > limit {
		return errStalled
	}
	return nil
}
