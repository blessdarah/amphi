package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/lifecycle/registration"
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
	newAPI(mux, &App{registration: registration.NewService(registration.Deps{})})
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

// The service refuses a call with no signed-in user before it touches the database.
func TestServiceErrorKeepsItsCode(t *testing.T) {
	rec, p := serveAPI(t, "/v1/me/eligibility?action=registration.submit")
	if rec.Code != http.StatusUnauthorized || p.Code != apperr.CodeUnauthorized || p.Type != httpx.ErrorTypeBase+string(apperr.CodeUnauthorized) {
		t.Fatalf("status %d problem %+v", rec.Code, p)
	}
}

// Wire types reject fields they don't declare, so e.g. a department's code can't be sent in a rename.
func TestUnknownBodyFieldIsRejected(t *testing.T) {
	mux := http.NewServeMux()
	newAPI(mux, &App{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/v1/departments/019a8000-0000-7000-8000-000000000001",
		strings.NewReader(`{"version": 1, "code": "NEW"}`))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	var p httpx.Problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != http.StatusUnprocessableEntity || len(p.Errors) == 0 || p.Errors[0].Location != "body.code" {
		t.Fatalf("status %d problem %+v", rec.Code, p)
	}
}

// Every operation's tag must be a resource listed under a module in x-tagGroups,
// or the docs show it outside the Module → Resource tree. Add new tags to <context>http/tags.go.
func TestEveryOperationIsInATagGroup(t *testing.T) {
	oa := newAPI(http.NewServeMux(), &App{}).OpenAPI()
	grouped := map[string]bool{}
	for _, g := range oa.Extensions["x-tagGroups"].([]map[string]any) {
		for _, name := range g["tags"].([]string) {
			grouped[name] = true
		}
	}
	for path, item := range oa.Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			if len(op.Tags) != 1 || !grouped[op.Tags[0]] {
				t.Errorf("%s %s: tags %v, want one tag listed in x-tagGroups", op.Method, path, op.Tags)
			}
		}
	}
}
