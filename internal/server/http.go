package server

import (
	"net/http"

	"unisys/internal/finance/payment"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/config"
	"unisys/internal/platform/httpx"
	"unisys/internal/tenancy"
)

// newRouter builds the route table and middleware chain (outermost first):
// Recover → RequestID → RealIP → Telemetry → SecurityHeaders → Tenant → RateLimit →
// Auth → Actor + Locale → Idempotent → handler.
func newRouter(cfg config.Config, inf *infra, a *App) http.Handler {
	mux := http.NewServeMux()

	// platform (no tenant, no auth)
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /readyz", a.readyz)

	// API: one generated StrictServerInterface per context, mounted under /v1 (api.go).
	api := http.NewServeMux()
	mountAPI(api, a)
	api.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, apperr.NotFound(apperr.CodeNotFound))
	})
	mux.Handle("/v1/", httpx.Chain(api,
		tenancy.Middleware(inf.tenants), RateLimit(), Locale(), Auth(cfg.OIDC),
		// TODO: Actor(), httpx.Idempotent(db) on x-idempotent routes
	))

	// provider callbacks: signature-verified, no user auth
	mux.Handle("POST /v1/payment-callbacks/{provider}", httpx.Chain(payment.CallbackHandler(a.payment),
		tenancy.Middleware(inf.tenants), RateLimit()))

	// student web portal (templ + htmx) on the same services.
	// TODO(ADR-003 §9): portal.Routes(a.fee, a.registration, a.student) behind Tenant → Auth → Actor → Locale.

	return httpx.Chain(mux,
		httpx.Recover(), httpx.RequestID(), httpx.RealIP(cfg.HTTP.TrustedProxies),
		// TODO: telemetry.HTTP() — OTel span + route/status/duration metrics
		httpx.SecurityHeaders(), httpx.Version(cfg.Version),
	)
}
