// Package health serves liveness and readiness endpoints for every binary
// (LLD Application Bootstrap §6).
//
//	GET /healthz  liveness: the process is up. Never touches dependencies.
//	GET /readyz   readiness: every registered check passes within the timeout,
//	              and the process is not shutting down. Used by the load balancer.
//
// Check errors are logged, never returned to the caller: the endpoints are
// unauthenticated and the errors can name hosts, roles or SQL.
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Check returns nil when the dependency is healthy. It must respect ctx.
type Check func(ctx context.Context) error

type Status string

const (
	StatusOK       Status = "ok"
	StatusReady    Status = "ready"
	StatusNotReady Status = "not_ready"
	StatusFail     Status = "fail"
	StatusDraining Status = "shutting_down"
)

type CheckResult struct {
	Status     Status `json:"status"`
	DurationMs int64  `json:"durationMs"`
}

type Report struct {
	Status  Status                 `json:"status"`
	Service string                 `json:"service"`
	Version string                 `json:"version"`
	Uptime  string                 `json:"uptime,omitempty"`
	Checks  map[string]CheckResult `json:"checks,omitempty"`
}

type named struct {
	name string
	fn   Check
}

// Checker holds the readiness checks and the ready flag for one process.
type Checker struct {
	service string
	version string
	timeout time.Duration
	started time.Time
	ready   atomic.Bool
	mu      sync.RWMutex
	checks  []named
}

// New returns a Checker that is not ready until SetReady(true).
// timeout bounds the whole readiness run (the LLD budget is 200 ms).
func New(service, version string, timeout time.Duration) *Checker {
	return &Checker{service: service, version: version, timeout: timeout, started: time.Now()}
}

// Add registers a readiness check. Liveness never runs checks.
func (c *Checker) Add(name string, fn Check) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.checks = append(c.checks, named{name, fn})
}

// SetReady flips readiness. Set true once serving; false when shutdown starts.
func (c *Checker) SetReady(v bool) { c.ready.Store(v) }

func (c *Checker) IsReady() bool { return c.ready.Load() }

// Register mounts GET /healthz and GET /readyz on mux.
func (c *Checker) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", c.Live)
	mux.HandleFunc("GET /readyz", c.Ready)
}

// Live always answers 200 while the process can serve HTTP.
func (c *Checker) Live(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, Report{
		Status: StatusOK, Service: c.service, Version: c.version,
		Uptime: time.Since(c.started).Round(time.Second).String(),
	})
}

// Ready runs every check concurrently and answers 200 only if all pass.
func (c *Checker) Ready(w http.ResponseWriter, r *http.Request) {
	rep := Report{Service: c.service, Version: c.version}
	if !c.ready.Load() {
		rep.Status = StatusDraining
		write(w, http.StatusServiceUnavailable, rep)
		return
	}
	rep.Checks = c.Run(r.Context())
	rep.Status = StatusReady
	code := http.StatusOK
	for _, res := range rep.Checks {
		if res.Status != StatusOK {
			rep.Status, code = StatusNotReady, http.StatusServiceUnavailable
		}
	}
	write(w, code, rep)
}

// Run executes the checks concurrently within the timeout.
func (c *Checker) Run(ctx context.Context) map[string]CheckResult {
	c.mu.RLock()
	checks := append([]named(nil), c.checks...)
	c.mu.RUnlock()

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	out := make(map[string]CheckResult, len(checks))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, ch := range checks {
		wg.Go(func() {
			start := time.Now()
			err := ch.fn(ctx)
			res := CheckResult{Status: StatusOK, DurationMs: time.Since(start).Milliseconds()}
			if err != nil {
				res.Status = StatusFail
				slog.WarnContext(ctx, "readiness check failed", "check", ch.name, "err", err)
			}
			mu.Lock()
			out[ch.name] = res
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func write(w http.ResponseWriter, code int, rep Report) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(rep)
}
