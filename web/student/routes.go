// Package student is the student area of the web app: its pages, on the shared base in
// package web (shell, rendering, static assets).
package student

import (
	"net/http"

	"unisys/web"
)

// Deps are the application services the student pages call. Empty until the first page
// that shows data (S-06 fees, then registration).
type Deps struct{}

// Pages adds the student pages to the web app.
func Pages(_ Deps) web.Area {
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			v := web.NewView(r, "web.student.home.title")
			web.Render(w, r, http.StatusOK, v, home(v))
		})
	}
}
