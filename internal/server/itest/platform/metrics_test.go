//go:build integration

package platform

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"unisys/internal/server/servertest"
)

// Through the real router: requests are labelled with their route pattern, never their URL,
// and /metrics is not served on a school's host.
func TestHTTPMetricsThroughTheRouter(t *testing.T) {
	a := servertest.Start(t)
	registrar := servertest.As(t, a, "uba", "registrar")
	missing := uuid.NewString()
	if st, b := registrar.Do("GET", "/v1/institution", nil); st != 200 {
		t.Fatalf("institution: %d %v", st, b)
	}
	if st, b := registrar.Do("GET", "/v1/courses/"+missing, nil); st != 404 {
		t.Fatalf("missing course: %d %v", st, b)
	}
	web := httptest.NewRequest("GET", "/auth/problem?code=expired", nil)
	web.Host = "uba.localhost"
	a.Handler().ServeHTTP(httptest.NewRecorder(), web)

	public := httptest.NewRequest("GET", "/metrics", nil)
	public.Host = "uba.localhost"
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, public)
	if rec.Code != 404 || strings.Contains(rec.Body.String(), "go_goroutines") {
		t.Fatalf("/metrics on a school's host: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	a.Metrics().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	out := rec.Body.String()
	for _, want := range []string{
		`http_server_request_duration_seconds_count{method="GET",route="/v1/institution",status="200"} 1`,
		`http_server_request_duration_seconds_count{method="GET",route="/v1/courses/{courseId}",status="404"} 1`,
		`http_server_request_duration_seconds_count{method="GET",route="/auth/problem",status="200"} 1`,
		`db_client_connections_max{pool="app"}`,
		`db_client_connections_max{pool="platform"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, missing) {
		t.Error("a record id reached a label")
	}
}
