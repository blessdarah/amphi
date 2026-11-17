package server

import (
	"net/http"

	"unisys/internal/platform/httpx"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// Request-scoped middleware that needs app wiring (rate limits, locale).
// Authentication lives in internal/identity.
// Generic middleware (Recover, RequestID, RealIP, SecurityHeaders) lives in platform/httpx.

// RateLimit: per tenant + per IP + per user, in-memory token bucket (Redis only if ADR-009 needs it).
// TODO: implement; currently a pass-through.
func RateLimit() httpx.Middleware {
	return func(next http.Handler) http.Handler { return next }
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
