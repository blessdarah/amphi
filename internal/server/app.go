// Package server is the composition root: it builds every service in dependency
// order and wires HTTP, gates and subscribers (LLD Application Bootstrap §4).
// Manual DI only: plain constructors, one straight line, no cycles.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/comms/notification"
	"unisys/internal/database"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/auditlog"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/files"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/rules"
	"unisys/internal/foundation/setup"
	"unisys/internal/foundation/staff"
	"unisys/internal/gate"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/operations/facility"
	"unisys/internal/operations/helpdesk"
	"unisys/internal/outbox"
	"unisys/internal/platform/config"
	"unisys/internal/platform/health"
	"unisys/internal/platform/httpx"
	"unisys/internal/platform/telemetry"
)

type App struct {
	cfg      config.Config
	db       *database.DB
	inf      *infra
	handler  http.Handler
	registry *outbox.Registry
	gates    *gate.Registry
	health   *health.Checker
	closers  []func() error

	metrics     *prometheus.Registry // served on an internal listener only (ADR-003 §8)
	httpMetrics httpx.Middleware

	// Directories: what each module offers other modules (read-only, in the caller's Tx).
	// Built first: they depend only on their own store.
	orgunitDir   *orgunit.Directory
	courseDir    *course.Directory
	programmeDir *programme.Directory
	curriculaDir *curriculum.Directory
	regDir       *registration.Directory
	rulesDir     *rules.Directory
	feeDir       *fee.Directory
	rolesDir     *roles.Directory
	staffDir     *staff.Directory
	holdDir      *hold.Directory
	calendarDir  *calendar.Directory
	studentDir   *student.Directory
	campusDir    *campus.Directory

	// services, for HTTP and worker wiring
	calendar     *calendar.Service
	campus       *campus.Service
	modules      *module.Service
	me           *me.Service
	course       *course.Service
	orgunit      *orgunit.Service
	programme    *programme.Service
	curriculum   *curriculum.Service
	rules        *rules.Service
	roles        *roles.Service
	staff        *staff.Service
	auditlog     *auditlog.Service // Setup → Audit log (A-24)
	auditJobs    *auditlog.Jobs    // the log's partitions, digests and archive (00038)
	institution  *institution.Service
	setup        *setup.Service
	student      *student.Service
	files        *files.Service
	filesDir     *files.Directory
	fee          *fee.Service
	hold         *hold.Service
	payment      *payment.Service
	notification *notification.Service
	registration *registration.Service
	marks        *marks.Service
	results      *results.Service
	transcript   *transcript.Service
	admission    *admission.Service
	facility     *facility.Service // operations (M26)
	helpdesk     *helpdesk.Service // operations (M27)
}

func (a *App) onClose(f func() error) { a.closers = append(a.closers, f) }

// Close releases resources in reverse order of creation.
func (a *App) Close() error {
	var errs []error
	for _, f := range slices.Backward(a.closers) {
		errs = append(errs, f())
	}
	return errors.Join(errs...)
}

// Health exposes the checker (tests).
func (a *App) Health() *health.Checker { return a.health }

// Handler exposes the router (tests).
func (a *App) Handler() http.Handler { return a.handler }

// ServeHTTP blocks until ctx is cancelled, then drains in-flight requests.
func (a *App) ServeHTTP(ctx context.Context) error {
	h := a.cfg.HTTP
	srv := &http.Server{
		Addr: h.Addr, Handler: a.handler,
		ReadHeaderTimeout: h.ReadHeaderTimeout, ReadTimeout: h.ReadTimeout,
		WriteTimeout: h.WriteTimeout, IdleTimeout: h.IdleTimeout,
		BaseContext: func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	errc := make(chan error, 2)
	go func() { errc <- srv.ListenAndServe() }()
	if addr := a.cfg.Telemetry.MetricsAddr; addr != "" {
		ms := telemetry.MetricsServer(addr, a.metrics)
		defer func() { _ = ms.Close() }() // last, so a scrape can still see the drain
		go func() {
			if err := ms.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
		slog.Info("metrics listening", "addr", addr)
	}
	a.health.SetReady(true)
	slog.Info("http listening", "addr", h.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		a.health.SetReady(false) // /readyz → 503 so the load balancer stops sending traffic
		slog.Info("shutting down", "drain", h.DrainDelay, "grace", h.ShutdownGrace)
		time.Sleep(h.DrainDelay)
		sctx, cancel := context.WithTimeout(context.Background(), h.ShutdownGrace)
		defer cancel()
		return srv.Shutdown(sctx)
	}
}
