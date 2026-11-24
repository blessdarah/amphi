package outbox

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// claimed is an event a worker holds until its lease ends. Attempts doubles as a fencing
// token: every claim raises it, so a worker whose lease expired and whose event was claimed
// again can no longer change that event's state.
type claimed struct {
	Envelope
	Attempts   int
	LeaseUntil time.Time
}

// store is the dispatcher's view of outbox_events: delivery state only, across tenants.
type store interface {
	claim(ctx context.Context, now, leaseUntil time.Time, limit int, tenant *uuid.UUID) ([]claimed, error)
	delivered(ctx context.Context, e claimed, at time.Time) error
	failed(ctx context.Context, e claimed, retryAt time.Time, dead bool, msg string) error
	release(ctx context.Context, e claimed, at time.Time) error
	lag(ctx context.Context, now time.Time) (lagStats, error)
}

// lagStats is how far behind delivery is.
type lagStats struct {
	oldest  time.Duration // age of the oldest live undelivered event
	pending int           // live undelivered events
	dead    int           // dead-lettered events
}

// pgStore runs on the unisys_platform pool, whose grant covers the delivery columns only
// (migration 00020).
type pgStore struct{ pool *pgxpool.Pool }

// claimSQL takes the oldest due events. An event waits while an earlier event of its
// aggregate is undelivered, dead-lettered ones included: order within an aggregate is never
// broken. So a claim holds at most one event per aggregate, and a batch can run concurrently.
const claimSQL = `
with due as (
  select e.id from outbox_events e
  where e.delivered_at is null and not e.dead_lettered and e.next_attempt_at <= $1
    and ($4::uuid is null or e.tenant_id = $4)
    and not exists (
      select 1 from outbox_events p
      where p.tenant_id = e.tenant_id and p.aggregate_id = e.aggregate_id
        and p.aggregate_seq < e.aggregate_seq and p.delivered_at is null)
  order by e.occurred_at, e.id
  limit $3
  for update of e skip locked
)
update outbox_events o set attempts = o.attempts + 1, next_attempt_at = $2
from due where o.id = due.id
returning o.id, o.tenant_id, o.type, o.aggregate_id, o.aggregate_seq, o.payload, o.occurred_at, o.attempts`

func (s pgStore) claim(ctx context.Context, now, leaseUntil time.Time, limit int, tenant *uuid.UUID) ([]claimed, error) {
	rows, err := s.pool.Query(ctx, claimSQL, now, leaseUntil, limit, tenant)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (claimed, error) {
		c := claimed{LeaseUntil: leaseUntil}
		err := r.Scan(&c.ID, &c.TenantID, &c.Type, &c.AggregateID, &c.Seq, &c.Payload, &c.OccurredAt, &c.Attempts)
		return c, err
	})
}

func (s pgStore) delivered(ctx context.Context, e claimed, at time.Time) error {
	_, err := s.pool.Exec(ctx, `update outbox_events set delivered_at = $3, last_error = null
		where id = $1 and attempts = $2 and delivered_at is null`, e.ID, e.Attempts, at)
	return err
}

func (s pgStore) failed(ctx context.Context, e claimed, retryAt time.Time, dead bool, msg string) error {
	_, err := s.pool.Exec(ctx, `update outbox_events set next_attempt_at = $3, dead_lettered = $4, last_error = $5
		where id = $1 and attempts = $2 and delivered_at is null`, e.ID, e.Attempts, retryAt, dead, msg)
	return err
}

// release hands an event back without counting the attempt (shutdown, or too little lease left).
func (s pgStore) release(ctx context.Context, e claimed, at time.Time) error {
	_, err := s.pool.Exec(ctx, `update outbox_events set attempts = greatest(attempts - 1, 0), next_attempt_at = $3
		where id = $1 and attempts = $2 and delivered_at is null`, e.ID, e.Attempts, at)
	return err
}

func (s pgStore) lag(ctx context.Context, now time.Time) (lagStats, error) {
	var secs float64
	var l lagStats
	err := s.pool.QueryRow(ctx, `select
		coalesce(extract(epoch from $1::timestamptz - min(occurred_at) filter (where not dead_lettered)), 0)::float8,
		count(*) filter (where not dead_lettered)::int,
		count(*) filter (where dead_lettered)::int
		from outbox_events where delivered_at is null`, now).Scan(&secs, &l.pending, &l.dead)
	l.oldest = time.Duration(max(secs, 0) * float64(time.Second))
	return l, err
}
