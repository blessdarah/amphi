package student

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
	"unisys/web"
)

func get(t *testing.T, path, locale string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	ctx := tenancy.With(req.Context(), tenancy.Tenant{Slug: "uba", Locale: "en"})
	ctx = i18n.WithLocale(ctx, locale)
	rec := httptest.NewRecorder()
	web.Routes(web.Deps{Version: "test"}, Pages(Deps{})).ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func TestHome(t *testing.T) {
	rec := get(t, "/", "en", nil)
	if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, "<html") || !strings.Contains(body, "Student portal · UBA") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	if body := get(t, "/", "fr", nil).Body.String(); !strings.Contains(body, `lang="fr"`) || !strings.Contains(body, "Portail étudiant") {
		t.Fatal(body)
	}
	if body := get(t, "/", "en", map[string]string{"HX-Request": "true"}).Body.String(); strings.Contains(body, "<html") ||
		!strings.Contains(body, "Student portal") {
		t.Fatalf("fragment: %s", body)
	}
}
