package server

import (
	"net/http"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/config"
	"unisys/internal/platform/httpx"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// Request-scoped middleware that needs app wiring (OIDC, rate limits).
// Generic middleware (Recover, RequestID, RealIP, SecurityHeaders) lives in platform/httpx.

// RateLimit: per tenant + per IP + per user, in-memory token bucket (Redis only if ADR-009 needs it).
// TODO: implement; currently a pass-through.
func RateLimit() httpx.Middleware {
	return func(next http.Handler) http.Handler { return next }
}

// Auth verifies the bearer token (API) or session cookie (portal) with the tenant's
// OIDC issuer, and enforces token tenant claim == host tenant (403 tenancy.mismatch).
// TODO(ADR-006): OIDC verification. Fails closed (401) until then.
func Auth(_ config.OIDCConfig) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := tenancy.From(r.Context()); !ok {
				httpx.WriteError(w, r, apperr.Internal(nil))
				return
			}
			httpx.WriteError(w, r, apperr.Unauthorized())
		})
	}
}

// Locale: user preference → Accept-Language → tenant default.
func Locale() httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			loc := i18n.Match(r.Header.Get("Accept-Language"))
			if loc == "" {
				if t, ok := tenancy.From(r.Context()); ok {
					loc = t.Locale
				}
			}
			next.ServeHTTP(w, r.WithContext(i18n.WithLocale(r.Context(), loc)))
		})
	}
}
