// Package student is the student area of the web app: its pages, on the shared base in
// package web (shell, rendering, static assets).
package student

import (
	"net/http"

	"unisys/internal/comms/notification"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/files"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/programme"
	m07 "unisys/internal/lifecycle/registration"
	records "unisys/internal/lifecycle/student"
	"unisys/internal/operations/helpdesk"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the application services the student pages call.
type Deps struct {
	Me            *me.Service
	Fees          *fee.Service
	Calendar      *calendar.Service
	Programmes    *programme.Service
	Payments      *payment.Service
	Registration  *m07.Service          // course registration and add/drop (M07, S-10, S-11)
	Students      *records.Service      // S-01 to S-05: the record, documents, corrections, status requests
	Files         *files.Service        // upload slots for documents and proof
	Notifications *notification.Service // S-26: the inbox
	Uploads       *http.Client          // PUTs slip photos and documents to their presigned URL; nil: http.DefaultClient
	Clock         clock.Clock
	Holds         *hold.Service     // the student's holds (M17): banners on Home and Fees, /holds
	Helpdesk      *helpdesk.Service // requests to an office (M27, S-25): /help
}

type handlers struct{ d Deps }

// Pages adds the student pages to the web app. "/" is everyone's way in: a student gets their
// Home (S02), staff go on to theirs (/home, P6-22).
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /{$}", web.RequireUser(h.home))
		mux.HandleFunc("POST /me/language", web.RequireUser(h.language))
		// S-06 to S-09: fees and holds, paying, bank slips, receipts
		mux.HandleFunc("GET /fees", web.RequireUser(h.fees))
		mux.HandleFunc("GET /fees/pay", web.RequireUser(h.payForm))
		mux.HandleFunc("POST /fees/pay", web.RequireUser(h.pay))
		mux.HandleFunc("GET /fees/payments", web.RequireUser(h.history))
		mux.HandleFunc("GET /fees/payments/{id}", web.RequireUser(h.payment))
		mux.HandleFunc("GET /fees/payments/{id}/status", web.RequireUser(h.paymentStatus))
		mux.HandleFunc("GET /fees/receipts/{id}", web.RequireUser(h.receipt))
		mux.HandleFunc("GET /fees/receipts/{id}/pdf", web.RequireUser(h.receiptPDF))
		mux.HandleFunc("GET /fees/slips", web.RequireUser(h.slips))
		mux.HandleFunc("GET /fees/slips/new", web.RequireUser(h.newSlip))
		mux.HandleFunc("POST /fees/slips", web.RequireUser(h.submitSlip))
		mux.HandleFunc("GET /fees/slips/{id}", web.RequireUser(h.editSlip))
		mux.HandleFunc("POST /fees/slips/{id}", web.RequireUser(h.submitSlip))
		// M17: the student's holds, what each blocks and what lifts it
		mux.HandleFunc("GET /holds", web.RequireUser(h.holds))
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

		// S-01 to S-05: the Requests tab, the record and the student's requests
		mux.HandleFunc("GET /requests", web.RequireUser(h.requestsHub))
		mux.HandleFunc("GET /help", web.RequireUser(h.helpList))
		mux.HandleFunc("GET /help/new", web.RequireUser(h.helpForm))
		mux.HandleFunc("POST /help/new", web.RequireUser(h.raiseHelp))
		mux.HandleFunc("GET /help/{id}", web.RequireUser(h.helpRequest))
		mux.HandleFunc("POST /help/{id}/reply", web.RequireUser(h.helpStep("reply")))
		mux.HandleFunc("POST /help/{id}/reopen", web.RequireUser(h.helpStep("reopen")))
		mux.HandleFunc("POST /help/{id}/confirm", web.RequireUser(h.helpStep("confirm")))
		mux.HandleFunc("POST /help/{id}/withdraw", web.RequireUser(h.helpStep("withdraw")))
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
