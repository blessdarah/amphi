// Command api serves the HTTP API (/v1), provider callbacks and the student web portal.
// `api healthcheck` probes a running instance; `api openapi` prints the API contract.
package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"unisys/internal/platform/config"
	"unisys/internal/platform/health"
	"unisys/internal/platform/telemetry"
	"unisys/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// `api healthcheck` probes this process's own /healthz; used by container
	// health checks because the distroless image has no curl.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		addr := cmp.Or(os.Getenv("HTTP_ADDR"), ":8080")
		if err := health.Probe(ctx, addr, "/healthz"); err != nil {
			fmt.Fprintf(os.Stderr, "api: healthcheck: %v\n", err)
			os.Exit(1)
		}
		return
	}
	// `api openapi` prints the generated OpenAPI document (make gen-api writes it to api/openapi.yaml).
	if len(os.Args) > 1 && os.Args[1] == "openapi" {
		b, err := server.OpenAPISpec()
		if err != nil {
			fmt.Fprintf(os.Stderr, "api: openapi: %v\n", err)
			os.Exit(1)
		}
		_, _ = os.Stdout.Write(b)
		return
	}
	for _, v := range config.UnknownAppVars(os.Environ()) {
		fmt.Fprintf(os.Stderr, "api: warning: unknown variable %s\n", v)
	}
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "api: %v\n", err)
		os.Exit(1)
	}
}

// run takes getenv and out so the whole binary can be started in tests with a fake environment.
func run(ctx context.Context, getenv func(string) string, out io.Writer) error {
	cfg, err := config.Load(getenv) // fails fast on missing/invalid config
	if err != nil {
		return err
	}
	tel, err := telemetry.Init(ctx, cfg, "api", out)
	if err != nil {
		return err
	}
	defer func() { _ = tel.Shutdown(context.Background()) }()
	slog.Info("starting", "config", cfg.Redacted())

	app, err := server.Build(ctx, cfg, "api")
	if err != nil {
		return err
	}
	defer func() { _ = app.Close() }()

	if err := app.StartupChecks(ctx); err != nil {
		return err
	}
	return app.ServeHTTP(ctx) // blocks until ctx is cancelled, then drains
}
