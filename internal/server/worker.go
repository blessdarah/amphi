package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/comms/notification"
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
	"unisys/internal/foundation/rules"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/admission"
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
		staff.EventTypes, roles.EventTypes, programme.EventTypes, curriculum.EventTypes, rules.EventTypes, marks.EventTypes, results.EventTypes, transcript.EventTypes, institution.EventTypes, orgunit.EventTypes, course.EventTypes, student.EventTypes, admission.EventTypes, registration.EventTypes, notification.EventTypes, fee.EventTypes, hold.EventTypes, payment.EventTypes} {
		for _, t := range list {
			cat[t] = true
		}
	}
	return cat
}

// registerSubscribers wires consumed events to handlers.
func registerSubscribers(r *outbox.Registry, a *App) {
	// A confirmed payment updates the invoice; the new balance lifts holds and issues the receipt.
	r.Subscribe(payment.EventConfirmed, fee.SubscriberAllocatePayment, a.fee.OnPaymentConfirmed)
	r.Subscribe(fee.EventInvoiceBalanceChanged, hold.SubscriberLiftOnPayment, a.hold.OnBalanceChanged)
	// An overdue instalment places a fee hold (M17 second slice, LLD § 10.3).
	r.Subscribe(fee.EventInstalmentOverdue, hold.SubscriberPlaceOnOverdue, a.hold.OnInstalmentOverdue)
	r.Subscribe(fee.EventInvoiceBalanceChanged, payment.SubscriberIssueReceipt, a.payment.OnBalanceChanged)
	// finance/fee: a student enrolled for a year gets their invoice from the published structure (LLD M17 §10.1).
	r.Subscribe(student.EventEnrolled, fee.SubscriberIssueOnEnrolment, a.fee.OnStudentEnrolled)
	// An acceptance fee recorded puts the person on M06's ready list (LLD M05 §4).
	r.Subscribe(admission.EventAdmissionFeeConfirmed, student.SubscriberEnrolFromAdmission, a.student.OnAdmissionFeeConfirmed)
	// A published grade changed (an appeal or a resit, A-21): transcripts that show it are superseded.
	r.Subscribe(results.EventGradeChanged, transcript.SubscriberSupersedeOnGradeChange, a.transcript.OnGradeChanged)
	// Events that affect a student become notifications in their inbox (S-26, ADR-013).
	for _, rule := range notification.Rules {
		r.Subscribe(rule.Event, rule.Subscriber, a.notification.Handle(rule))
	}
}

// RunWorker starts the outbox dispatcher (and, later, River) plus a small health
// listener on WORKER_HEALTH_ADDR, and stops all of them on ctx cancel.
//
// Order: 1. River client (queues from WORKER_QUEUES) 2. outbox dispatcher 3. periodic jobs:
// hold.deadline_scan, hold.reconcile, payment.status_check, payment.expire_stale,
// idempotency.expire, files.expire_abandoned, outbox.archive, audit (partitions, digests, archive).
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
	g.Go(func() error { return a.runPaymentChecks(gctx) })
	g.Go(func() error { return a.runAdmissionJobs(gctx) })
	g.Go(func() error { return a.runFeeJobs(gctx) })
	g.Go(func() error { return a.runHoldJobs(gctx) })
	g.Go(func() error { return a.runAuditJobs(gctx) })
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

// runPaymentChecks asks the provider about payments whose callback hasn't come (ADR-007).
// TODO(ADR-003 spike): a River periodic job.
func (a *App) runPaymentChecks(ctx context.Context) error {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if _, err := a.payment.CheckDue(ctx, 100); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "payment status checks failed", "err", err)
			}
		}
	}
}

// runAdmissionJobs closes intakes, lapses offers and ends needs-info past their deadlines (M05).
// TODO(ADR-003 spike): a River periodic job.
func (a *App) runAdmissionJobs(ctx context.Context) error {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if _, err := a.admission.RunJobs(ctx); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "admission jobs failed", "err", err)
			}
		}
	}
}

// runFeeJobs adds late penalties and announces overdue instalments, once a day in each school
// with Fees & billing on (LLD M17 §10.1). It runs at start-up and then every few hours: each run
// changes only what is due, so running more often than daily is harmless.
// TODO(ADR-003 spike): a River periodic job at 00:05 Douala.
func (a *App) runFeeJobs(ctx context.Context) error {
	run := func() {
		if _, err := a.fee.RunDaily(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "fee daily job failed", "err", err)
		}
	}
	run()
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			run()
		}
	}
}

// runHoldJobs lifts holds whose end date passed (every 15 minutes) and reconciles fee holds with
// fee's overdue instalments (at start-up, then once a night after 00:30 in the worker's time zone;
// LLD M17 § 5). TODO(ADR-003 spike): River periodic jobs.
func (a *App) runHoldJobs(ctx context.Context) error {
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	lastReconcile := time.Time{}
	for {
		now := time.Now()
		night := now.Hour() == 0 && now.Minute() >= 30 || now.Hour() >= 1 && now.Hour() < 4
		reconcile := lastReconcile.IsZero() || night && now.Sub(lastReconcile) > 12*time.Hour
		if _, err := a.hold.RunJobs(ctx, reconcile); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "hold jobs failed", "err", err)
		} else if reconcile {
			lastReconcile = now
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// runAuditJobs keeps the audit log's storage (00038): partitions for the coming months, each
// school's daily digests, and months past the hot window copied to the bucket. It runs at
// start-up and then every six hours; each run does only what is due.
func (a *App) runAuditJobs(ctx context.Context) error {
	run := func() {
		r, err := a.auditJobs.Run(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "audit storage jobs failed", "err", err)
			return
		}
		if r.Partitions+r.Digests+r.Archived+r.Failed > 0 {
			slog.InfoContext(ctx, "audit storage jobs", "partitions", r.Partitions, "digests", r.Digests,
				"archived", r.Archived, "failed", r.Failed)
		}
	}
	run()
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			run()
		}
	}
}
