// Package student is the student area of the web app: its pages, on the shared base in
// package web (shell, rendering, static assets).
package student

import (
	"net/http"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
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
	Payments   *payment.Service
	Clock      clock.Clock
	Uploads    *http.Client // puts slip photos at the store's presigned URL; nil: http.DefaultClient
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
	}
}
