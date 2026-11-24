// Package applicant is the applicant portal of the web app (M05, Paper "Applicant P0–P3"): the
// public pages where people find an open intake and sign up, then, signed in, the application
// form, its status, the decision letter and the answer to an offer. Mounted under /apply.
package applicant

import (
	"net/http"

	"unisys/internal/comms/notification"
	"unisys/internal/foundation/files"
	"unisys/internal/foundation/me"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the application services the applicant pages call.
type Deps struct {
	Admissions    *admission.Service
	Me            *me.Service
	Files         *files.Service        // upload slots for the application's documents
	Notifications *notification.Service // the applicant's notices
	Uploads       *http.Client          // PUTs documents to their presigned URL; nil: http.DefaultClient
	Clock         clock.Clock
	Secure        bool // https: the sign-up's CSRF cookie gets the __Host- prefix and Secure
}

type handlers struct{ d Deps }

// SignUpPath is the one form posted without a session. The server mounts it outside the web
// session middleware (which refuses unsafe requests without a session); the handler checks its
// own double-submit token (signup.go).
const SignUpPath = "/apply/signup"

// Pages adds the applicant portal to the web app.
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		// P0 · public: the open intakes, signing up, the language
		mux.HandleFunc("GET /apply", h.public(h.landing))
		mux.HandleFunc("GET /apply/{$}", h.public(h.landing))
		mux.HandleFunc("GET /apply/signup", h.public(h.signUpForm))
		mux.HandleFunc("POST /apply/signup", h.public(h.signUp))
		mux.HandleFunc("GET /apply/signup/sent", h.public(h.signUpSent))
		mux.HandleFunc("GET /apply/language", h.public(h.languageLink))
		mux.HandleFunc("POST /apply/language", h.public(web.RequireUser(h.language)))

		// P1 · signed in: start, the form's five steps, submit
		mux.HandleFunc("POST /apply/intakes/{intake}/start", h.signedIn(h.start))
		mux.HandleFunc("GET /apply/applications/{id}", h.signedIn(h.application))
		mux.HandleFunc("GET /apply/applications/{id}/personal", h.signedIn(h.personalForm))
		mux.HandleFunc("POST /apply/applications/{id}/personal", h.signedIn(h.savePersonal))
		mux.HandleFunc("GET /apply/applications/{id}/choices", h.signedIn(h.choicesForm))
		mux.HandleFunc("POST /apply/applications/{id}/choices", h.signedIn(h.saveChoices))
		mux.HandleFunc("GET /apply/applications/{id}/exam", h.signedIn(h.examForm))
		mux.HandleFunc("POST /apply/applications/{id}/exam", h.signedIn(h.saveExam))
		mux.HandleFunc("GET /apply/applications/{id}/documents", h.signedIn(h.documentsForm))
		mux.HandleFunc("POST /apply/applications/{id}/documents/{key}", h.signedIn(h.uploadDocument))
		mux.HandleFunc("POST /apply/applications/{id}/documents/{key}/remove", h.signedIn(h.removeDocument))
		mux.HandleFunc("GET /apply/applications/{id}/documents/{key}/file", h.signedIn(h.documentFile))
		mux.HandleFunc("GET /apply/applications/{id}/review", h.signedIn(h.review))
		mux.HandleFunc("POST /apply/applications/{id}/submit", h.signedIn(h.submit))

		// P1 · AP-05 track: my answers, contact, withdraw
		mux.HandleFunc("GET /apply/applications/{id}/answers", h.signedIn(h.answers))
		mux.HandleFunc("POST /apply/applications/{id}/withdraw", h.signedIn(h.withdraw))
		mux.HandleFunc("GET /apply/contact", h.signedIn(h.contactForm))
		mux.HandleFunc("POST /apply/contact", h.signedIn(h.saveContact))

		// P2 · the decision and the offer; P3 · what comes after
		mux.HandleFunc("GET /apply/applications/{id}/decision", h.signedIn(h.decision))
		mux.HandleFunc("POST /apply/offers/{offer}/accept", h.signedIn(h.accept))
		mux.HandleFunc("POST /apply/offers/{offer}/decline", h.signedIn(h.decline))

		// notices (M28: screens application and admission_list)
		mux.HandleFunc("GET /apply/notices", h.signedIn(h.notices))
		mux.HandleFunc("POST /apply/notices/{id}/open", h.signedIn(h.openNotice))
	}
}
