package telemetry

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"unisys/internal/platform/httpx"
)

// HTTP records each request's duration and status by route, and the requests in flight.
// Call it once per registry.
func HTTP(reg prometheus.Registerer) httpx.Middleware {
	f := promauto.With(reg)
	duration := f.NewHistogramVec(prometheus.HistogramOpts{Name: "http_server_request_duration_seconds",
		Help:    "Duration of HTTP requests.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10}}, []string{"method", "route", "status"})
	active := f.NewGaugeVec(prometheus.GaugeOpts{Name: "http_server_active_requests",
		Help: "HTTP requests in flight."}, []string{"method"})
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			method := knownMethod(r.Method)
			inFlight := active.WithLabelValues(method)
			inFlight.Inc()
			start := time.Now()
			route := &matchedRoute{}
			r = r.WithContext(context.WithValue(r.Context(), routeKey{}, route))
			rec := &statusWriter{ResponseWriter: w}
			finished := false
			defer func() {
				inFlight.Dec()
				status := rec.code()
				if !finished { // a panic: httpx.Recover, further out, answers 500
					status = http.StatusInternalServerError
				}
				pattern := route.pattern
				if pattern == "" {
					pattern = r.Pattern
				}
				duration.WithLabelValues(method, routeLabel(pattern), strconv.Itoa(status)).Observe(time.Since(start).Seconds())
			}()
			next.ServeHTTP(rec, r)
			finished = true
		})
	}
}

type routeKey struct{}

type matchedRoute struct{ pattern string }

// Routed notes which pattern h, a ServeMux, matched. The outer mux only knows the mount
// ("/v1/"), and a request copied on the way in hides the inner one, so wrap each inner mux.
func Routed(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if m, ok := r.Context().Value(routeKey{}).(*matchedRoute); ok && r.Pattern != "" {
				m.pattern = r.Pattern
			}
		}()
		h.ServeHTTP(w, r)
	})
}

// routeLabel is the pattern without its method: "GET /v1/courses/{courseId}" → the path part.
// A pattern is a fixed string from the code, so the label set stays small and holds no ids.
func routeLabel(pattern string) string {
	if pattern == "" {
		return "unmatched"
	}
	if i := strings.IndexByte(pattern, ' '); i >= 0 {
		pattern = strings.TrimSpace(pattern[i+1:])
	}
	return pattern
}

// knownMethod keeps a client from inventing label values.
func knownMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return m
	}
	return "_OTHER"
}

// statusWriter remembers the response status.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 && code >= 200 { // 1xx are informational, the final status is still to come
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) code() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

// Unwrap lets http.ResponseController reach the real writer (deadlines, hijack).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush keeps streaming working for code that asserts http.Flusher.
func (w *statusWriter) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
