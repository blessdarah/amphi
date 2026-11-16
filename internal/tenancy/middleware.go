package tenancy

import (
	"errors"
	"net/http"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
)

// Middleware resolves Host → tenant.
//
//	unknown or offboarded → 404 (don't reveal which institutions exist)
//	suspended             → 503
func Middleware(r Resolver) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			t, err := r.ByHost(req.Context(), req.Host)
			switch {
			case errors.Is(err, ErrUnknownTenant):
				httpx.WriteError(w, req, apperr.NotFound(apperr.CodeNotFound))
				return
			case err != nil:
				httpx.WriteError(w, req, apperr.Internal(err))
				return
			}
			switch t.Status {
			case StatusOffboarded:
				httpx.WriteError(w, req, apperr.NotFound(apperr.CodeNotFound))
				return
			case StatusSuspended:
				httpx.WriteError(w, req, &apperr.Error{Code: apperr.CodeTenantUnavailable, Status: http.StatusServiceUnavailable})
				return
			}
			next.ServeHTTP(w, req.WithContext(With(req.Context(), t)))
		})
	}
}
