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
	"sync/atomic"
	"time"

	"unisys/internal/database"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/gate"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/outbox"
	"unisys/internal/platform/config"
	"unisys/internal/platform/httpx"
)

type App struct {
	cfg      config.Config
	db       *database.DB
	handler  http.Handler
	registry *outbox.Registry
	gates    *gate.Registry
	ready    atomic.Bool
	closers  []func() error

	// services, for HTTP and worker wiring
	student      *student.Service
	students     *student.Directory
	fee          *fee.Service
	hold         *hold.Service
	payment      *payment.Service
	registration *registration.Service
}

func (a *App) onClose(f func() error) { a.closers = append(a.closers, f) }

// Close releases resources in reverse order of creation.
func (a *App) Close() error {
	var errs []error
	for i := len(a.closers) - 1; i >= 0; i-- {
		errs = append(errs, a.closers[i]())
	}
	return errors.Join(errs...)
}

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
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	a.ready.Store(true)
	slog.Info("http listening", "addr", h.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		a.ready.Store(false) // /readyz → 503 so the load balancer stops sending traffic
		slog.Info("shutting down", "drain", h.DrainDelay, "grace", h.ShutdownGrace)
		time.Sleep(h.DrainDelay)
		sctx, cancel := context.WithTimeout(context.Background(), h.ShutdownGrace)
		defer cancel()
		return srv.Shutdown(sctx)
	}
}

func (a *App) healthz(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": a.cfg.Version})
}

func (a *App) readyz(w http.ResponseWriter, r *http.Request) {
	if !a.ready.Load() {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "shutting_down"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 200*time.Millisecond)
	defer cancel()
	if err := a.db.Ping(ctx); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db_unavailable"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
