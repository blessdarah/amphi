package web

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// View is what every page and fragment can read: the request's language and school.
type View struct {
	Title   string
	Locale  string
	School  string
	version string // added to asset URLs so a new build is never served from a stale cache
}

// T is the catalogue text for key in the page's language.
func (v View) T(key string) string { return i18n.T(v.Locale, key) }

func (v View) asset(name string) string { return "/static/" + name + "?v=" + v.version }

type versionKey struct{}

// NewView is the view for a request, its title from the catalogue key titleKey.
func NewView(r *http.Request, titleKey string) View {
	return newView(r.Context(), titleKey)
}

func newView(ctx context.Context, titleKey string) View {
	v := View{Locale: i18n.LocaleFrom(ctx)}
	v.version, _ = ctx.Value(versionKey{}).(string)
	if v.Locale == "" {
		v.Locale = "en"
	}
	if t, ok := tenancy.From(ctx); ok {
		v.School = strings.ToUpper(t.Slug)
	}
	v.Title = v.T(titleKey)
	return v
}

// Render writes a full page, or only its content for an htmx request that swaps part of a
// page. Boosted links and forms (hx-boost) swap the whole body, so they get the full page.
func Render(w http.ResponseWriter, r *http.Request, status int, v View, content templ.Component) {
	c := content
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		w.Header().Set("Vary", "HX-Request")
	} else {
		c = page(v, content)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		slog.ErrorContext(r.Context(), "render page", "err", err, "path", r.URL.Path)
	}
}
