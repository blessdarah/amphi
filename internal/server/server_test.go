package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"unisys/internal/platform/config"
)

func testApp(t *testing.T) *App {
	t.Helper()
	cfg, err := config.Load(func(k string) string {
		return map[string]string{"DATABASE_URL": "postgres://unisys_app@127.0.0.1:1/unisys", "APP_VERSION": "test", "OIDC_ISSUER_TEMPLATE": "http://127.0.0.1:1/realms/{tenant}"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := Build(context.Background(), cfg, "api")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func TestHealthzNeedsNoDependencies(t *testing.T) {
	a := testApp(t)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-App-Version") != "test" || rec.Header().Get("X-Request-ID") == "" {
		t.Fatalf("status %d headers %v", rec.Code, rec.Header())
	}
}

func TestReadyzIs503BeforeServing(t *testing.T) {
	a := testApp(t)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestGateMapHasProviders(t *testing.T) {
	if err := testApp(t).gates.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribersMatchCatalogue(t *testing.T) {
	if err := testApp(t).registry.Validate(eventCatalogue()); err != nil {
		t.Fatal(err)
	}
}
