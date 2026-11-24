package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

type copiedKey struct{}

func scrape(t *testing.T, reg *prometheus.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	MetricsHandler(reg).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape: %d %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func TestRegistryHasBuildAndRuntime(t *testing.T) {
	out := scrape(t, NewRegistry("worker", "1.2.3", "test"))
	for _, want := range []string{`unisys_build_info{env="test",service="worker",version="1.2.3"} 1`, "go_goroutines ", "process_"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestHTTPMetricsUseRoutePatterns(t *testing.T) {
	reg := prometheus.NewRegistry()
	inner := http.NewServeMux()
	inner.HandleFunc("GET /v1/students/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	inner.HandleFunc("GET /v1/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	outer := http.NewServeMux()
	// A copied request on the way in, as web.Routes does: Routed still sees the inner pattern.
	routed := Routed(inner)
	outer.Handle("/v1/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routed.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), copiedKey{}, 1)))
	}))
	outer.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	h := HTTP(reg)(outer)
	do := func(method, path string) {
		defer func() { _ = recover() }() // httpx.Recover is further out in the real chain
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
	}
	do("GET", "/v1/students/11111111-aaaa")
	do("GET", "/v1/students/22222222-bbbb")
	do("GET", "/healthz")
	do("GET", "/v1/boom")
	do("GET", "/nothing/here/secret-token")
	do("BREW", "/healthz")

	out := scrape(t, reg)
	for _, want := range []string{
		`http_server_request_duration_seconds_count{method="GET",route="/v1/students/{id}",status="418"} 2`,
		`http_server_request_duration_seconds_count{method="GET",route="/healthz",status="200"} 1`,
		`http_server_request_duration_seconds_count{method="GET",route="/v1/boom",status="500"} 1`,
		`http_server_request_duration_seconds_count{method="GET",route="unmatched",status="404"} 1`,
		`http_server_request_duration_seconds_count{method="_OTHER",route="unmatched",status="405"} 1`,
		`http_server_active_requests{method="GET"} 0`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s\n%s", want, out)
		}
	}
	for _, leak := range []string{"11111111", "22222222", "secret-token", "BREW"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q reached a label", leak)
		}
	}
}

func TestMetricsServerServesOnlyMetrics(t *testing.T) {
	h := MetricsServer("127.0.0.1:0", NewRegistry("api", "dev", "test")).Handler
	for path, want := range map[string]int{"/metrics": 200, "/": 404, "/v1/me": 404, "/healthz": 404} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
}

func TestStatusWriter(t *testing.T) {
	w := &statusWriter{ResponseWriter: httptest.NewRecorder()}
	if w.code() != 200 {
		t.Fatal("no write is a 200")
	}
	w.WriteHeader(http.StatusEarlyHints) // informational: not the final status
	w.WriteHeader(http.StatusCreated)
	w.WriteHeader(http.StatusBadRequest) // too late
	if w.code() != 201 {
		t.Fatalf("status %d", w.code())
	}
	w.Flush() // through the wrapper, without panicking
}
