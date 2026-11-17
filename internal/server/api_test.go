package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
)

// The committed contract must match the code. Fix with `make gen-api`.
func TestOpenAPISpecIsCurrent(t *testing.T) {
	want, err := OpenAPISpec()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("api/openapi.yaml is out of date: run `make gen-api` and commit the result")
	}
}

// serveAPI calls the huma operations directly, without the tenant and auth chain.
func serveAPI(t *testing.T, target string) (*httptest.ResponseRecorder, httpx.Problem) {
	t.Helper()
	mux := http.NewServeMux()
	newAPI(mux, &App{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	var p httpx.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return rec, p
}

func TestValidationErrorIsProblem(t *testing.T) {
	rec, p := serveAPI(t, "/v1/me/eligibility?action=fly")
	if rec.Code != http.StatusUnprocessableEntity || p.Status != rec.Code || p.Code != apperr.CodeBadRequest {
		t.Fatalf("status %d problem %+v", rec.Code, p)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type %q", ct)
	}
	if len(p.Errors) != 1 || p.Errors[0].Location != "query.action" {
		t.Fatalf("field errors %+v", p.Errors)
	}
}

func TestServiceErrorKeepsItsCode(t *testing.T) {
	rec, p := serveAPI(t, "/v1/me/eligibility?action=registration.submit")
	if rec.Code != http.StatusNotImplemented || p.Code != apperr.CodeNotImplemented || p.Type != httpx.ErrorTypeBase+"not_implemented" {
		t.Fatalf("status %d problem %+v", rec.Code, p)
	}
}
