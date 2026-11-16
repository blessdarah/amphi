package outbox

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"unisys/internal/database"
)

// Dispatcher delivers pending events (runs in cmd/worker).
//
//  1. Wake on LISTEN outbox, or every poll interval.
//  2. SELECT … WHERE delivered_at IS NULL ORDER BY occurred_at LIMIT n FOR UPDATE SKIP LOCKED.
//  3. Per event × subscriber: tenancy.With → database.Tx → insert inbox_handled (conflict = done) → handler.
//  4. All succeeded → delivered_at. Failure → attempts++, backoff 2ⁿ s (max 10 min), dead-letter after 10.
//  5. Per-aggregate ordering: skip while an earlier aggregate_seq is undelivered.
type Dispatcher struct {
	db       *database.DB
	registry *Registry
	batch    int
	poll     time.Duration
	lastLoop atomic.Int64 // unix nanos of the last completed loop
}

func NewDispatcher(db *database.DB, r *Registry, batch int, poll time.Duration) *Dispatcher {
	return &Dispatcher{db: db, registry: r, batch: batch, poll: poll}
}

// Run blocks until ctx is cancelled.
func (d *Dispatcher) Run(ctx context.Context) error {
	t := time.NewTicker(d.poll)
	defer t.Stop()
	for {
		if err := d.dispatchOnce(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "outbox dispatch failed", "err", err)
		}
		d.lastLoop.Store(time.Now().UnixNano())
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

var errStalled = errors.New("outbox: dispatcher loop stalled")

// Alive is a readiness check: the loop has completed within 5 poll intervals
// (min 10 s). A stuck loop means events stop flowing, so the worker is not ready.
func (d *Dispatcher) Alive(context.Context) error {
	limit := max(5*d.poll, 10*time.Second)
	last := d.lastLoop.Load()
	if last == 0 || time.Since(time.Unix(0, last)) > limit {
		return errStalled
	}
	return nil
}

// TODO(ADR-004): implement steps 2–5 above, plus LISTEN wake-up and the
// outbox_oldest_pending_seconds metric.
func (d *Dispatcher) dispatchOnce(context.Context) error { return nil }
