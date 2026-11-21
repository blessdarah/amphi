// Package student is the student area of the web app: its pages, on the shared base in
// package web (shell, rendering, static assets).
package student

import (
	"net/http"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/programme"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the application services the student pages call.
type Deps struct {
	Me         *me.Service
	Fees       *fee.Service
	Calendar   *calendar.Service
	Programmes *programme.Service
	Clock      clock.Clock
}

type handlers struct{ d Deps }

// Pages adds the student pages to the web app. "/" is everyone's way in: a student gets their
// Home (S02), staff go on to theirs (/home, P6-22).
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /{$}", web.RequireUser(h.home))
		mux.HandleFunc("POST /me/language", web.RequireUser(h.language))
	}
}
