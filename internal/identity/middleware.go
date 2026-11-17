package identity

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// Tx is the transaction runner (implemented by *database.DB).
type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// UserLookup finds the tenant's account for a verified subject (implemented by Users).
type UserLookup interface {
	BySubject(ctx context.Context, tenantID uuid.UUID, subject string) (User, error)
	Activate(ctx context.Context, tenantID, userID uuid.UUID) error
}

// Middleware authenticates the bearer token and puts the actor in the context.
// Order (LLD Bootstrap §5): Tenant → RateLimit → Locale → Auth(+Actor) → handler.
//
//	no/invalid token                → 401 auth.unauthenticated
//	token from another tenant       → 403 tenancy.mismatch
//	valid token, no account here    → 403 identity.no_account
func Middleware(v Verifier, tx Tx, users UserLookup) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			t, ok := tenancy.From(ctx)
			if !ok {
				httpx.WriteError(w, r, apperr.Internal(errors.New("identity: auth before tenant middleware")))
				return
			}
			raw, ok := bearer(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", `Bearer`)
				httpx.WriteError(w, r, apperr.Unauthorized())
				return
			}
			claims, err := v.Verify(ctx, t, raw)
			switch {
			case errors.Is(err, ErrTenantMismatch):
				httpx.WriteError(w, r, &apperr.Error{Code: apperr.CodeTenantMismatch, Status: http.StatusForbidden})
				return
			case errors.Is(err, ErrInvalidToken):
				slog.DebugContext(ctx, "token rejected", "err", err)
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				httpx.WriteError(w, r, apperr.Unauthorized())
				return
			case err != nil:
				httpx.WriteError(w, r, apperr.Internal(err))
				return
			}

			var u User
			err = tx.ReadTx(ctx, func(ctx context.Context) error {
				var err error
				u, err = users.BySubject(ctx, t.ID, claims.Subject)
				return err
			})
			if errors.Is(err, ErrNoAccount) {
				httpx.WriteError(w, r, &apperr.Error{Code: apperr.CodeNoAccount, Status: http.StatusForbidden})
				return
			} else if errors.Is(err, ErrAccountDisabled) {
				httpx.WriteError(w, r, &apperr.Error{Code: apperr.CodeAccountDisabled, Status: http.StatusForbidden})
				return
			} else if err != nil {
				httpx.WriteError(w, r, apperr.Internal(err))
				return
			}
			if u.Invited { // first sign-in after accepting the invite (A-04)
				if err := tx.Tx(ctx, func(ctx context.Context) error { return users.Activate(ctx, t.ID, u.ID) }); err != nil {
					httpx.WriteError(w, r, apperr.Internal(err))
					return
				}
			}

			locale := i18n.LocaleFrom(ctx)
			if l := firstSupported(u.Locale, claims.Locale); l != "" {
				locale = l
			}
			ctx = actor.With(ctx, actor.Actor{UserID: u.ID, PersonID: u.PersonID, Kind: actor.KindUser, Locale: locale})
			ctx = i18n.WithLocale(ctx, locale)
			ctx = access.WithCache(ctx) // role assignments are loaded once per request
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(tok) == "" {
		return "", false
	}
	return strings.TrimSpace(tok), true
}

func firstSupported(ls ...string) string {
	for _, l := range ls {
		if m := i18n.Match(l); m != "" {
			return m
		}
	}
	return ""
}
