package tenancy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

type fakeResolver map[string]Tenant

func (f fakeResolver) ByHost(_ context.Context, host string) (Tenant, error) {
	if t, ok := f[normaliseHost(host)]; ok {
		return t, nil
	}
	return Tenant{}, ErrUnknownTenant
}

func TestMiddleware(t *testing.T) {
	uba := Tenant{ID: uuid.New(), Slug: "uba", Status: StatusActive}
	res := fakeResolver{
		"uba.localhost": uba,
		"old.localhost": {Status: StatusOffboarded},
		"off.localhost": {Status: StatusSuspended},
	}
	h := Middleware(res)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, _ := From(r.Context()); got.ID != uba.ID {
			t.Errorf("tenant not in context")
		}
	}))
	for host, want := range map[string]int{"uba.localhost:8080": 200, "nope.localhost": 404, "old.localhost": 404, "off.localhost": 503} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/me", nil)
		req.Host = host
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: got %d want %d", host, rec.Code, want)
		}
	}
}
