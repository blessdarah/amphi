package web

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"unisys/internal/identity"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
)

// View is what every page and fragment can read: the request's language and school.
type View struct {
	Title    string
	Locale   string
	School   string
	SignedIn bool
	CSRF     string // the session's token: forms post it as _csrf, htmx sends it as X-CSRF-Token
	Path     string // the request path, e.g. to come back to after signing in
	version  string // assetVersion, added to asset URLs
}

// T is the catalogue text for key in the page's language.
func (v View) T(key string) string { return i18n.T(v.Locale, key) }

func (v View) asset(name string) string { return "/static/" + name + "?v=" + v.version }

type versionKey struct{}

// NewView is the view for a request, its title from the catalogue key titleKey.
func NewView(r *http.Request, titleKey string) View {
	v := newView(r.Context(), titleKey)
	v.Path = r.URL.RequestURI()
	return v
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
	_, v.SignedIn = actor.From(ctx)
	v.CSRF = identity.CSRF(ctx)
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

// SignInHref signs in and comes back to this page.
func (v View) SignInHref() string { return "/auth/login?next=" + url.QueryEscape(v.Path) }

// csrfHeaders is the hx-headers value that makes every htmx request carry the CSRF token.
func (v View) csrfHeaders() string {
	b, _ := json.Marshal(map[string]string{identity.CSRFHeader: v.CSRF})
	return string(b)
}

// RequireUser sends anyone not signed in to sign-in, then back to this page.
func RequireUser(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := actor.From(r.Context()); ok {
			h(w, r)
			return
		}
		to := "/auth/login?next=" + url.QueryEscape(r.URL.RequestURI())
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Redirect", to)
			return
		}
		http.Redirect(w, r, to, http.StatusFound)
	}
}

// SafePath is p when it is a path on this site, else fallback: "/admin/roles" yes, "//x" no.
func SafePath(p, fallback string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") {
		return fallback
	}
	return p
}

// NotFound renders the 404 page: an unknown address, or a record that doesn't exist.
func NotFound(w http.ResponseWriter, r *http.Request) {
	v := NewView(r, "web.not_found.title")
	Render(w, r, http.StatusNotFound, v, notFound(v))
}
