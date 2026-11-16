// Command worker runs the outbox dispatcher, background jobs and periodic schedules.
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
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "worker: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string, out io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	tel, err := telemetry.Init(ctx, cfg, "worker", out)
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
	return app.RunWorker(ctx)
}
