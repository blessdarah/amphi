// Package student is the student area of the web app: its pages, on the shared base in
// package web (shell, rendering, static assets).
package student

import (
	"net/http"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/programme"
	m07 "unisys/internal/lifecycle/registration"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the application services the student pages call.
type Deps struct {
	Me           *me.Service
	Fees         *fee.Service
	Calendar     *calendar.Service
	Programmes   *programme.Service
	Registration *m07.Service // course registration and add/drop (M07, S-10, S-11)
	Clock        clock.Clock
}

type handlers struct{ d Deps }

// Pages adds the student pages to the web app. "/" is everyone's way in: a student gets their
// Home (S02), staff go on to theirs (/home, P6-22).
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /{$}", web.RequireUser(h.home))
		mux.HandleFunc("POST /me/language", web.RequireUser(h.language))
		// Courses → Registration (S-10, S-11): registration.go
		mux.HandleFunc("GET /courses/registration", web.RequireUser(h.registration))
		mux.HandleFunc("POST /courses/registration/lines", web.RequireUser(h.addLine))
		mux.HandleFunc("POST /courses/registration/lines/remove", web.RequireUser(h.removeLine))
		mux.HandleFunc("GET /courses/registration/review", web.RequireUser(h.review))
		mux.HandleFunc("POST /courses/registration/submit", web.RequireUser(h.submit))
		mux.HandleFunc("GET /courses/registration/done", web.RequireUser(h.done))
		mux.HandleFunc("GET /courses/registration/change", web.RequireUser(h.change))
		mux.HandleFunc("GET /courses/registration/change/review", web.RequireUser(h.changeReview))
		mux.HandleFunc("POST /courses/registration/change", web.RequireUser(h.confirmChange))
		mux.HandleFunc("GET /courses/registration/requests", web.RequireUser(h.requests))
		mux.HandleFunc("POST /courses/registration/requests", web.RequireUser(h.ask))
	}
}
