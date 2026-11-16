package server

import (
	"context"
	"log/slog"

	"golang.org/x/sync/errgroup"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/outbox"
)

// eventCatalogue is every event type any package publishes.
func eventCatalogue() map[string]bool {
	cat := map[string]bool{}
	for _, list := range [][]string{student.EventTypes, registration.EventTypes, fee.EventTypes, hold.EventTypes, payment.EventTypes} {
		for _, t := range list {
			cat[t] = true
		}
	}
	return cat
}

// registerSubscribers wires consumed events to handlers.
func registerSubscribers(r *outbox.Registry, a *App) {
	// TODO(M18/S-06): r.Subscribe(payment.EventConfirmed, hold.SubscriberLiftOnPayment, a.hold.OnPaymentConfirmed)
	_ = r
	_ = a
}

// RunWorker starts the outbox dispatcher (and, later, River) and stops both on ctx cancel.
//
// Order: 1. River client (queues from WORKER_QUEUES) 2. outbox dispatcher 3. periodic jobs:
// hold.deadline_scan, hold.reconcile, payment.status_check, payment.expire_stale,
// idempotency.expire, files.expire_abandoned, outbox.archive.
// TODO(ADR-003 spike): River for jobs and periodic schedules.
func (a *App) RunWorker(ctx context.Context) error {
	w := a.cfg.Worker
	d := outbox.NewDispatcher(a.db, a.registry, w.OutboxBatch, w.OutboxPoll)
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return d.Run(ctx) })
	slog.Info("worker started", "queues", w.Queues)
	err := g.Wait()
	slog.Info("worker stopped")
	return err
}
