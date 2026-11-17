// Package web is the server-rendered web app (ADR-003 §9): pages rendered by the api binary
// with templ, made interactive with htmx, on the same application services as /v1, so no
// business rule lives here. Each school's app is on its own host, like its API.
//
// This package is the base every area shares: the page shell, rendering, the 404 page and the
// static assets. Each area (web/student, …) adds its own pages through an Area.
package web

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFiles embed.FS

// Deps are what the base needs.
type Deps struct {
	Version string // build version, for cache-busting asset URLs
}

// An Area adds its pages to the app's mux, e.g. student.Pages.
type Area func(mux *http.ServeMux)

// Routes is the web app: static assets, the areas' pages, and a 404 for anything else. The api
// router mounts it behind tenancy and the language middleware; sign-in (OIDC code flow with a
// session cookie) comes with the first private page.
func Routes(d Deps, areas ...Area) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(staticFiles, "static")
	files := http.StripPrefix("/static/", http.FileServerFS(sub))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Asset URLs carry ?v=<build>, so they can be cached for a long time.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	}))
	for _, add := range areas {
		add(mux)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		v := NewView(r, "web.not_found.title")
		Render(w, r, http.StatusNotFound, v, notFound(v))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), versionKey{}, d.Version)))
	})
}
