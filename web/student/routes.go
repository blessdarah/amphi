// Package student is the student area of the web app: its pages, on the shared base in
// package web (shell, rendering, static assets).
package student

import (
	"net/http"

	"unisys/internal/comms/notification"
	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/files"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/programme"
	records "unisys/internal/lifecycle/student"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the application services the student pages call.
type Deps struct {
	Me            *me.Service
	Fees          *fee.Service
	Calendar      *calendar.Service
	Programmes    *programme.Service
	Students      *records.Service      // S-01 to S-05: the record, documents, corrections, status requests
	Files         *files.Service        // upload slots for documents and proof
	Notifications *notification.Service // S-26: the inbox
	Uploads       *http.Client          // PUTs a file to its upload slot; nil: http.DefaultClient
	Clock         clock.Clock
}

type handlers struct{ d Deps }

// Pages adds the student pages to the web app. "/" is everyone's way in: a student gets their
// Home (S02), staff go on to theirs (/home, P6-22).
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /{$}", web.RequireUser(h.home))
		mux.HandleFunc("POST /me/language", web.RequireUser(h.language))

		// S-01 to S-05: the Requests tab, the record and the student's requests
		mux.HandleFunc("GET /requests", web.RequireUser(h.requestsHub))
		mux.HandleFunc("GET /profile", web.RequireUser(h.profile))
		mux.HandleFunc("POST /profile/contact", web.RequireUser(h.saveContact))
		mux.HandleFunc("GET /documents", web.RequireUser(h.documents))
		mux.HandleFunc("POST /documents/{requirement}", web.RequireUser(h.submitDocument))
		mux.HandleFunc("GET /requests/correction", web.RequireUser(h.correctionForm))
		mux.HandleFunc("POST /requests/correction", web.RequireUser(h.requestCorrection))
		mux.HandleFunc("POST /requests/correction/{id}/reply", web.RequireUser(h.replyCorrection))
		mux.HandleFunc("GET /requests/status", web.RequireUser(h.statusForm))
		mux.HandleFunc("POST /requests/status", web.RequireUser(h.requestStatus))
		mux.HandleFunc("POST /requests/status/{id}/cancel", web.RequireUser(h.cancelStatus))

		// S-26: the inbox
		mux.HandleFunc("GET /inbox", web.RequireUser(h.inbox))
		mux.HandleFunc("POST /inbox/read-all", web.RequireUser(h.readAll))
		mux.HandleFunc("POST /inbox/{type}/{id}/open", web.RequireUser(h.openItem))
		mux.HandleFunc("GET /inbox/preferences", web.RequireUser(h.preferences))
		mux.HandleFunc("POST /inbox/preferences", web.RequireUser(h.savePreferences))
		mux.HandleFunc("GET /inbox/announcements/{id}", web.RequireUser(h.announcement))
	}
}
