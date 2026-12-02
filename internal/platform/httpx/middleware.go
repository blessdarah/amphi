package httpx

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/ids"
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain applies mws so that the first one listed is the outermost.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for _, mw := range slices.Backward(mws) {
		h = mw(h)
	}
	return h
}

type requestIDKey struct{}

func RequestIDFrom(ctx context.Context) string { s, _ := ctx.Value(requestIDKey{}).(string); return s }

// Recover turns a panic into a 500 Problem Details and an error log with the stack.
func Recover() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					if v == http.ErrAbortHandler {
						panic(v)
					}
					slog.ErrorContext(r.Context(), "panic", "panic", v, "stack", string(debug.Stack()))
					WriteError(w, r, apperr.Internal(fmt.Errorf("panic: %v", v)))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// RequestID reads or creates X-Request-ID and puts it in the context and response.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-ID")
			if id == "" || len(id) > 128 {
				id = ids.New().String()
			}
			w.Header().Set("X-Request-ID", id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
		})
	}
}

// RealIP sets r.RemoteAddr from X-Forwarded-For, only when the direct peer is a trusted proxy.
func RealIP(trusted []string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer, _, _ := net.SplitHostPort(r.RemoteAddr)
			if slices.Contains(trusted, peer) {
				if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
					first, _, _ := strings.Cut(xff, ",")
					r.RemoteAddr = net.JoinHostPort(strings.TrimSpace(first), "0")
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Client is where a request came from, for the audit log: the client's IP address (after RealIP)
// and its User-Agent, cut to 300 bytes.
type Client struct {
	IP        string // "" when RemoteAddr has no host
	UserAgent string
}

type clientKey struct{}

// ClientFrom is the request's client; zero outside a request (a job, the worker).
func ClientFrom(ctx context.Context) Client { c, _ := ctx.Value(clientKey{}).(Client); return c }

// WithClient puts the client in ctx (tests, and the middleware below).
func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

// ClientInfo records the request's client in its context. It goes after RealIP.
func ClientInfo() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			if net.ParseIP(host) == nil {
				host = ""
			}
			ua := r.UserAgent()
			if len(ua) > 300 {
				ua = strings.ToValidUTF8(ua[:300], "")
			}
			next.ServeHTTP(w, r.WithContext(WithClient(r.Context(), Client{IP: host, UserAgent: ua})))
		})
	}
}

// SecurityHeaders sets HSTS, nosniff, frame and referrer policy, and a strict CSP.
func SecurityHeaders() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'")
			next.ServeHTTP(w, r)
		})
	}
}

// Version adds X-App-Version to every response.
func Version(v string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-App-Version", v)
			next.ServeHTTP(w, r)
		})
	}
}
