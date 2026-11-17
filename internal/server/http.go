package server

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/finance/payment"
	"unisys/internal/identity"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/config"
	"unisys/internal/platform/httpx"
	"unisys/internal/tenancy"
)

// newRouter builds the route table and middleware chain (outermost first):
// Recover → RequestID → RealIP → Telemetry → SecurityHeaders → Tenant → RateLimit →
// Auth + Actor → Idempotent → handler.
func newRouter(cfg config.Config, inf *infra, a *App) http.Handler {
	mux := http.NewServeMux()

	// platform (no tenant, no auth)
	a.health.Register(mux)

	// API: huma operations from each <context>http package, mounted under /v1 (api.go).
	api := http.NewServeMux()
	spec := newAPI(api, a).OpenAPI()
	api.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, apperr.NotFound(apperr.CodeNotFound))
	})
	mux.Handle("/v1/", httpx.Chain(api,
		tenancy.Middleware(inf.tenants), RateLimit(), Locale(), identity.Middleware(inf.auth, inf.db, identity.Users{}),
		// TODO: httpx.Idempotent(db) on x-idempotent routes
	))

	// API contract and browsable docs, only outside staging and production.
	if cfg.Env == "local" || cfg.Env == "test" {
		mux.Handle("GET /openapi.yaml", specHandler(spec))
		mux.HandleFunc("GET /docs", docsHandler)
	}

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

// specHandler serves the generated OpenAPI document.
func specHandler(spec *huma.OpenAPI) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := spec.YAML()
		if err != nil {
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(b)
	})
}

// docsHandler renders /openapi.yaml with Stoplight Elements (the same pinned build huma uses).
func docsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; "+
		"script-src https://unpkg.com/@stoplight/elements@9.0.29/web-components.min.js; "+
		"style-src 'unsafe-inline' https://unpkg.com/@stoplight/elements@9.0.29/styles.min.css")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(docsPage))
}

const docsPage = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="referrer" content="no-referrer">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>UniSys API</title>
    <link rel="stylesheet" href="https://unpkg.com/@stoplight/elements@9.0.29/styles.min.css" crossorigin integrity="sha384-iVQBHadsD+eV0M5+ubRCEVXrXEBj+BqcuwjUwPoVJc0Pb1fmrhYSAhL+BFProHdV">
    <script src="https://unpkg.com/@stoplight/elements@9.0.29/web-components.min.js" crossorigin integrity="sha384-enyjBaVmV00WFIo0D7AIVgtZ/4x0idVNWHotG8WUpvQo9HXgMSGAAW2YEOpiJTpP"></script>
  </head>
  <body style="height: 100vh;">
    <elements-api apiDescriptionUrl="/openapi.yaml" router="hash" layout="sidebar" tryItCredentialsPolicy="same-origin"></elements-api>
  </body>
</html>`
