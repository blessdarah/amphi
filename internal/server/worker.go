package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/outbox"
	"unisys/internal/platform/telemetry"
)

// eventCatalogue is every event type any package publishes.
func eventCatalogue() map[string]bool {
	cat := map[string]bool{}
	for _, list := range [][]string{
		campus.EventTypes,
		module.EventTypes,
		calendar.EventTypes,
		staff.EventTypes, roles.EventTypes, programme.EventTypes, curriculum.EventTypes, institution.EventTypes, orgunit.EventTypes, course.EventTypes, student.EventTypes, registration.EventTypes, fee.EventTypes, hold.EventTypes, payment.EventTypes} {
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

// RunWorker starts the outbox dispatcher (and, later, River) plus a small health
// listener on WORKER_HEALTH_ADDR, and stops all of them on ctx cancel.
//
// Order: 1. River client (queues from WORKER_QUEUES) 2. outbox dispatcher 3. periodic jobs:
// hold.deadline_scan, hold.reconcile, payment.status_check, payment.expire_stale,
// idempotency.expire, files.expire_abandoned, outbox.archive.
// TODO(ADR-003 spike): River for jobs and periodic schedules.
func (a *App) RunWorker(ctx context.Context) error {
	w := a.cfg.Worker
	d := outbox.NewDispatcher(a.db, a.registry, a.inf.tenants, outbox.Options{Batch: w.OutboxBatch, Poll: w.OutboxPoll, Metrics: a.metrics})
	a.health.Add("outbox_dispatcher", d.Alive)

	mux := http.NewServeMux()
	a.health.Register(mux)
	mux.Handle("GET /metrics", telemetry.MetricsHandler(a.metrics)) // this port is internal
	srv := &http.Server{Addr: w.HealthAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return d.Run(gctx) })
	g.Go(func() error {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	g.Go(func() error {
		<-gctx.Done()
		a.health.SetReady(false)
		sctx, cancel := context.WithTimeout(context.Background(), w.StopGrace)
		defer cancel()
		return srv.Shutdown(sctx)
	})
	a.health.SetReady(true)
	slog.Info("worker started", "queues", w.Queues, "health_addr", w.HealthAddr)
	err := g.Wait()
	slog.Info("worker stopped")
	return err
}
