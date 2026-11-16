package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, c *Checker, path string) (int, Report, string) {
	t.Helper()
	mux := http.NewServeMux()
	c.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	body := rec.Body.String()
	var rep Report
	_ = json.Unmarshal([]byte(body), &rep)
	return rec.Code, rep, body
}

func TestLiveNeverRunsChecks(t *testing.T) {
	c := New("api", "v1", time.Second)
	c.Add("db", func(context.Context) error { t.Fatal("liveness ran a check"); return nil })
	if code, rep, _ := get(t, c, "/healthz"); code != 200 || rep.Status != StatusOK || rep.Version != "v1" {
		t.Fatalf("code %d rep %+v", code, rep)
	}
}

func TestReadyIs503UntilSetReady(t *testing.T) {
	c := New("api", "v1", time.Second)
	if code, rep, _ := get(t, c, "/readyz"); code != 503 || rep.Status != StatusDraining {
		t.Fatalf("code %d rep %+v", code, rep)
	}
	c.SetReady(true)
	if code, _, _ := get(t, c, "/readyz"); code != 200 {
		t.Fatalf("code %d", code)
	}
}

func TestReadyReportsEachCheckAndHidesErrors(t *testing.T) {
	c := New("api", "v1", time.Second)
	c.SetReady(true)
	c.Add("database", func(context.Context) error { return nil })
	c.Add("storage", func(context.Context) error { return errors.New("dial tcp 10.0.0.7:9000: secret-host") })
	code, rep, body := get(t, c, "/readyz")
	if code != 503 || rep.Status != StatusNotReady {
		t.Fatalf("code %d rep %+v", code, rep)
	}
	if rep.Checks["database"].Status != StatusOK || rep.Checks["storage"].Status != StatusFail {
		t.Fatalf("checks %+v", rep.Checks)
	}
	if strings.Contains(body, "secret-host") {
		t.Fatal("check error leaked into response")
	}
}

func TestReadyTimesOutSlowChecks(t *testing.T) {
	c := New("api", "v1", 50*time.Millisecond)
	c.SetReady(true)
	c.Add("slow", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	start := time.Now()
	if code, _, _ := get(t, c, "/readyz"); code != 503 {
		t.Fatalf("code %d", code)
	}
	if time.Since(start) > time.Second {
		t.Fatal("readiness did not respect timeout")
	}
}

func TestProbe(t *testing.T) {
	c := New("api", "v1", time.Second)
	mux := http.NewServeMux()
	c.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	if err := Probe(context.Background(), addr, "/healthz"); err != nil {
		t.Fatal(err)
	}
	if err := Probe(context.Background(), addr, "/readyz"); err == nil {
		t.Fatal("want error: not ready")
	}
}
