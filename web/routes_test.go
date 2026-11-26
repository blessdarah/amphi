package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// testArea has one page whose content is a plain paragraph.
func testArea(mux *http.ServeMux) {
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
		v := NewView(r, "web.not_found.title")
		Render(w, r, http.StatusOK, v, templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
			_, err := io.WriteString(w, "<p>hello</p>")
			return err
		}))
	})
}

func get(t *testing.T, path, locale string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	ctx := tenancy.With(req.Context(), tenancy.Tenant{Slug: "uba", Locale: "en"})
	ctx = i18n.WithLocale(ctx, locale)
	rec := httptest.NewRecorder()
	Routes(Deps{Version: "test"}, testArea).ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func TestFullPage(t *testing.T) {
	rec := get(t, "/hello", "fr", nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.HasPrefix(body, "<!doctype html>") || !strings.Contains(body, `<html lang="fr">`) || !strings.Contains(body, `data-select-search="Rechercher"`) ||
		!strings.Contains(body, "Page introuvable · UBA") || !strings.Contains(body, `/static/htmx.min.js?v=`+assetVersion) || !strings.Contains(body, `/static/select.js?v=`+assetVersion) ||
		!strings.Contains(body, "<p>hello</p>") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
}

func TestHtmxGetsOnlyTheContent(t *testing.T) {
	rec := get(t, "/hello", "en", map[string]string{"HX-Request": "true"})
	if body := rec.Body.String(); rec.Code != 200 || body != "<p>hello</p>" || rec.Header().Get("Vary") != "HX-Request" {
		t.Fatalf("fragment: %q %v", body, rec.Header())
	}
	// A boosted link swaps the whole body, so it gets the full page.
	if body := get(t, "/hello", "en", map[string]string{"HX-Request": "true", "HX-Boosted": "true"}).Body.String(); !strings.Contains(body, "<html") {
		t.Fatalf("boosted: %s", body)
	}
}

func TestNotFound(t *testing.T) {
	rec := get(t, "/nowhere", "en", nil)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "Page not found") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestStaticAssets(t *testing.T) {
	rec := get(t, "/static/app.css?v=test", "en", nil)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/css") ||
		rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	for _, f := range []string{"tokens.css", "htmx.min.js"} {
		if rec := get(t, "/static/"+f, "en", nil); rec.Code != 200 {
			t.Fatalf("%s: %d", f, rec.Code)
		}
	}
	if rec := get(t, "/static/nope.css", "en", nil); rec.Code != 404 {
		t.Fatalf("missing asset: %d", rec.Code)
	}
}
