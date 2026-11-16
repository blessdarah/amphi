package server

import (
	"context"

	"unisys/internal/gate"
	"unisys/internal/outbox"
	"unisys/internal/platform/config"
)

// Build opens pools and builds every service, in dependency order.
func Build(ctx context.Context, cfg config.Config) (*App, error) {
	a := &App{cfg: cfg}

	// 1. infrastructure
	inf, err := buildInfra(ctx, cfg, a)
	if err != nil {
		_ = a.Close()
		return nil, err
	}
	a.db = inf.db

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
