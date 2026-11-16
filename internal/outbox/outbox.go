// Package outbox: events that always get delivered (ADR-004, LLD Access §2).
// Publish writes inside the use case's transaction; the worker's Dispatcher delivers.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/platform/ids"
	"unisys/internal/tenancy"
)

type Event interface {
	EventType() string // "finance.PaymentConfirmed.v1"
	AggregateID() uuid.UUID
}

type Envelope struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Type        string
	AggregateID uuid.UUID
	Seq         int64
	Payload     json.RawMessage
	OccurredAt  time.Time
}

type Handler func(ctx context.Context, e Envelope) error

// Publish writes e in the current transaction. Must be called inside database.Tx.
func Publish(ctx context.Context, e Event, seq int64) error {
	t, ok := tenancy.From(ctx)
	if !ok {
		return database.ErrNoTenant
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("outbox: marshal %s: %w", e.EventType(), err)
	}
	_, err = database.Conn(ctx).Exec(ctx,
		`insert into outbox_events (id, tenant_id, type, aggregate_id, aggregate_seq, payload, occurred_at)
		 values ($1, $2, $3, $4, $5, $6, now())`,
		ids.New(), t.ID, e.EventType(), e.AggregateID(), seq, payload)
	return err
}
