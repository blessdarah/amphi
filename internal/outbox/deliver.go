package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"unisys/internal/database"
	"unisys/internal/platform/actor"
	"unisys/internal/tenancy"
)

// Deliverer hands one event to whoever consumes it. In-process today; relaying to a broker
// later (ADR-004) means another implementation here, with nothing else changing.
type Deliverer interface {
	Deliver(ctx context.Context, e Envelope) error
}

// TenantLoader loads the school an event belongs to.
type TenantLoader interface {
	ByID(ctx context.Context, id uuid.UUID) (tenancy.Tenant, error)
}

// localDeliverer runs the in-process subscribers. Each gets its own transaction in the event's
// tenant, as the system actor, so one failing doesn't undo or block another.
type localDeliverer struct {
	db       *database.DB
	registry *Registry
	tenants  TenantLoader
	timeout  time.Duration
}

// Deliver runs every subscriber that hasn't handled e yet. An event nobody subscribes to is
// done at once. Any failure is returned, and the event is retried for those subscribers only.
func (l localDeliverer) Deliver(ctx context.Context, e Envelope) error {
	subs := l.registry.For(e.Type)
	if len(subs) == 0 {
		return nil
	}
	t, err := l.tenants.ByID(ctx, e.TenantID)
	if err != nil {
		return fmt.Errorf("load tenant: %w", err)
	}
	ctx = actor.With(tenancy.With(ctx, t), actor.System(actor.KindSystem))
	var errs []error
	for _, s := range subs {
		if err := l.handle(ctx, s, e); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
		}
	}
	return errors.Join(errs...)
}

// handle records the event in inbox_handled and runs the handler in one transaction. The row
// makes redelivery harmless: if another worker is on the same event, the insert waits for it,
// then finds the row and skips. If the handler fails, the row rolls back with its writes.
func (l localDeliverer) handle(ctx context.Context, s subscription, e Envelope) error {
	ctx, cancel := context.WithTimeout(ctx, l.timeout)
	defer cancel()
	return l.db.Tx(ctx, func(ctx context.Context) error {
		tag, err := database.Conn(ctx).Exec(ctx, `insert into inbox_handled (tenant_id, event_id, subscriber)
			values ($1, $2, $3) on conflict do nothing`, e.TenantID, e.ID, s.Name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // already handled
		}
		return call(ctx, s.Handler, e)
	})
}

// call turns a handler's panic into an error: it rolls back, and the worker keeps running.
func call(ctx context.Context, h Handler, e Envelope) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("handler panicked: %v", p)
		}
	}()
	return h(ctx, e)
}
