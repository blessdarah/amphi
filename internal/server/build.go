package server

import (
	"context"
	"time"

	"unisys/internal/gate"
	"unisys/internal/outbox"
	"unisys/internal/platform/config"
	"unisys/internal/platform/health"
)

// readinessTimeout is the LLD budget for /readyz (DB ping < 200 ms).
const readinessTimeout = 200 * time.Millisecond

// Build opens pools and builds every service, in dependency order.
func Build(ctx context.Context, cfg config.Config, service string) (*App, error) {
	a := &App{cfg: cfg, health: health.New(service, cfg.Version, readinessTimeout)}

	// 1. infrastructure
	inf, err := buildInfra(ctx, cfg, a)
	if err != nil {
		_ = a.Close()
		return nil, err
	}
	a.db = inf.db
	a.inf = inf
	a.health.Add("database", a.db.Ping)

	// 2. plumbing
	a.gates = gate.NewRegistry()
	a.registry = outbox.NewRegistry()

	// 3. feature services (providers before consumers)
	buildModules(a, inf)

	// 4. gates, subscribers, HTTP
	registerGates(a.gates, a)
	registerSubscribers(a.registry, a)
	a.handler = newRouter(cfg, inf, a)
	return a, nil
}
