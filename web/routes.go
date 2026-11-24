// Package web is the server-rendered web app (ADR-003 §9): pages rendered by the api binary
// with templ, made interactive with htmx, on the same application services as /v1, so no
// business rule lives here. Each school's app is on its own host, like its API.
//
// This package is the base every area shares: the page shell, rendering, the 404 page and the
// static assets. Each area (web/student, …) adds its own pages through an Area.
package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"

	"unisys/internal/platform/telemetry"
)

//go:embed static
var staticFiles embed.FS

// Deps are what the base needs.
type Deps struct {
	Version string // build version
}

// assetVersion is a hash of every embedded static file, so an asset URL (?v=…) changes exactly
// when some asset does: they can be cached for a year, and a new build is never served stale.
var assetVersion = func() string {
	h := sha256.New()
	_ = fs.WalkDir(staticFiles, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := staticFiles.ReadFile(path)
		h.Write([]byte(path))
		h.Write(b)
		return err
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
}()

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
	mux.HandleFunc("GET /auth/problem", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		switch code {
		case "no_account", "disabled", "expired", "unavailable":
		default:
			code = "expired"
		}
		v := NewView(r, "web.auth.problem."+code+".title")
		Render(w, r, http.StatusOK, v, signInProblem(v, code))
	})
	for _, add := range areas {
		add(mux)
	}
	mux.HandleFunc("/", NotFound)
	routed := telemetry.Routed(mux) // the copy below hides the matched route from the outer metrics
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routed.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), versionKey{}, assetVersion)))
	})
}
