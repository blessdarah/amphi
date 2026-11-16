// Package telemetry sets up slog (JSON) and, later, OpenTelemetry traces and metrics.
package telemetry

import (
	"context"
	"io"
	"log/slog"

	"unisys/internal/platform/actor"
	"unisys/internal/platform/config"
	"unisys/internal/platform/httpx"
	"unisys/internal/tenancy"
)

type Telemetry struct {
	Logger *slog.Logger
}

// Init installs the default JSON logger. Every line carries service, version and
// (when present in ctx) tenant_id, request_id and actor_id.
//
// TODO: OTLP traces/metrics when OTEL_EXPORTER_OTLP_ENDPOINT is set (ADR-003 §8).
func Init(_ context.Context, cfg config.Config, service string, out io.Writer) (*Telemetry, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(cfg.Telemetry.LogLevel)); err != nil {
		return nil, err
	}
	h := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: lvl})
	l := slog.New(contextHandler{h}).With("service", service, "version", cfg.Version, "env", cfg.Env)
	slog.SetDefault(l)
	return &Telemetry{Logger: l}, nil
}

func (t *Telemetry) Shutdown(context.Context) error { return nil }

// contextHandler adds request-scoped attributes taken from ctx.
type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if t, ok := tenancy.From(ctx); ok {
		r.AddAttrs(slog.String("tenant_id", t.ID.String()))
	}
	if id := httpx.RequestIDFrom(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	if a, ok := actor.From(ctx); ok && a.Kind == actor.KindUser {
		r.AddAttrs(slog.String("actor_id", a.UserID.String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(as)}
}
func (h contextHandler) WithGroup(n string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(n)}
}
