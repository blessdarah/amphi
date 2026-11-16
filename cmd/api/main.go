// Command api serves the HTTP API (/v1), provider callbacks and the student web portal.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"unisys/internal/platform/config"
	"unisys/internal/platform/telemetry"
	"unisys/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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

	app, err := server.Build(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = app.Close() }()

	if err := app.StartupChecks(ctx); err != nil {
		return err
	}
	return app.ServeHTTP(ctx) // blocks until ctx is cancelled, then drains
}
