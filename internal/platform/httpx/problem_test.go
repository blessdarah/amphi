package httpx

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"unisys/internal/platform/apperr"
)

func TestWriteErrorProblemDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, httptest.NewRequest("GET", "/", nil), apperr.Blocked([]apperr.Gate{{Code: "hold.registration", Reason: "gate.hold.registration"}}))
	if rec.Code != 409 || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("status %d, ct %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var p Problem
	_ = json.NewDecoder(rec.Body).Decode(&p)
	if p.Type != ErrorTypeBase+"gate.blocked" || len(p.Gates) != 1 {
		t.Fatalf("problem: %+v", p)
	}
}

func TestWriteErrorHidesInternalCause(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, httptest.NewRequest("GET", "/", nil), errors.New("pq: password=hunter2"))
	if rec.Code != 500 {
		t.Fatalf("status %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatal("internal cause leaked to client")
	}
}
