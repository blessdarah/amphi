package server

import (
	"context"
	"net/http"
	"unisys/internal/server/assessmenthttp"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/identity"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/config"
	"unisys/internal/platform/httpx"
	"unisys/internal/platform/telemetry"
	"unisys/internal/server/lifecyclehttp"
	"unisys/internal/tenancy"
	"unisys/web"
	"unisys/web/admin"
	"unisys/web/applicant"
	"unisys/web/student"
)

// newRouter builds the route table and middleware chain (outermost first):
// Recover → RequestID → RealIP → Telemetry → SecurityHeaders → Tenant → RateLimit →
// Auth + Actor → Idempotent → handler.
func newRouter(cfg config.Config, inf *infra, a *App) http.Handler {
	mux := http.NewServeMux()

	// platform (no tenant, no auth)
	a.health.Register(mux)

	// API: huma operations from each <context>http package, mounted under /v1 (api.go).
	api := http.NewServeMux()
	spec := newAPI(api, a).OpenAPI()
	api.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, apperr.NotFound(apperr.CodeNotFound))
	})
	mux.Handle("/v1/", httpx.Chain(telemetry.Routed(api),
		tenancy.Middleware(inf.tenants), RateLimit(), Locale(), identity.Middleware(inf.auth, inf.db, identity.Users{}),
		// TODO: httpx.Idempotent(db) on x-idempotent routes
	))

	// M05's sign-up and open intakes: a school's host, no login (the operations are marked public)
	for _, pattern := range lifecyclehttp.PublicAdmissionPaths {
		mux.Handle(pattern, httpx.Chain(telemetry.Routed(api), tenancy.Middleware(inf.tenants), RateLimit(), Locale()))
	}

	// API contract and browsable docs, only outside staging and production.
	if cfg.Env == "local" || cfg.Env == "test" {
		mux.Handle("GET /openapi.yaml", specHandler(spec))
		mux.HandleFunc("GET /docs", docsHandler)
	}

	// provider callbacks: signature-verified, no user auth
	mux.Handle("POST /v1/payment-callbacks/{provider}", httpx.Chain(payment.CallbackHandler(a.payment), RateLimit()))

	// public document verification behind the QR code: transcripts and attestations (BR-LIFE-006)
	mux.Handle("GET /v1/verify/documents/{code}", httpx.Chain(assessmenthttp.VerifyHandler(a.transcript),
		tenancy.Middleware(inf.tenants), RateLimit()))

	// public receipt verification behind the QR code: a school's host, no login (ADR-012)
	mux.Handle("GET /v1/verify/receipts/{code}", httpx.Chain(payment.VerifyHandler(a.payment),
		tenancy.Middleware(inf.tenants), RateLimit()))

	// web app (templ + htmx, ADR-003 §9) on the same services, on each school's host. Signed in
	// through the school's realm (identity.Web), a page runs as the user, like /v1.
	webApp := web.Routes(web.Deps{Version: cfg.Version},
		inf.webAuth.Register, student.Pages(studentDeps(a)), admin.Pages(withInbox(adminDeps(a), a)), applicant.Pages(applicantDeps(a, cfg)))
	mux.Handle("/", httpx.Chain(webApp, tenancy.Middleware(inf.tenants), Locale(), inf.webAuth.Session))

	// M05 applicant portal: signing up is the one web form posted without a session, so it skips
	// the session middleware (which refuses that) and checks its own double-submit token.
	mux.Handle("POST "+applicant.SignUpPath, httpx.Chain(webApp, tenancy.Middleware(inf.tenants), RateLimit(), Locale()))

	return httpx.Chain(mux,
		httpx.Recover(), httpx.RequestID(), httpx.RealIP(cfg.HTTP.TrustedProxies), httpx.ClientInfo(),
		a.httpMetrics, // route, status and duration, scraped from the internal /metrics
		httpx.SecurityHeaders(), httpx.Version(cfg.Version),
	)
}

// specHandler serves the generated OpenAPI document.
func specHandler(spec *huma.OpenAPI) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := spec.YAML()
		if err != nil {
			httpx.WriteError(w, r, apperr.Internal(err))
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(b)
	})
}

// docsHandler renders /openapi.yaml with Scalar, the same pinned build (and SRI hash) huma
// ships. Scalar reads x-tagGroups, so the sidebar shows Module → Resource → operations.
func docsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; connect-src 'self'; "+
		"font-src https://fonts.scalar.com; form-action 'none'; frame-ancestors 'none'; "+
		"script-src https://unpkg.com/@scalar/api-reference@1.76.0/dist/browser/standalone.js; "+
		"style-src 'unsafe-inline'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(docsPage))
}

const docsPage = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="referrer" content="no-referrer">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>UniSys API</title>
  </head>
  <body>
    <script id="api-reference" data-url="/openapi.yaml" data-configuration="{&quot;showDeveloperTools&quot;:&quot;never&quot;,&quot;hideClientButton&quot;:true,&quot;agent&quot;:{&quot;disabled&quot;:true},&quot;mcp&quot;:{&quot;disabled&quot;:true}}"></script>
    <script src="https://unpkg.com/@scalar/api-reference@1.76.0/dist/browser/standalone.js" crossorigin integrity="sha384-oH1C0RwqcwbVXkC+r8A+4qRoyEUQdtxAzOwumkxZtQBBcsy61FOoPt7B50OVJYYQ"></script>
  </body>
</html>`

// studentDeps are the services the student area of the web app calls.
func studentDeps(a *App) student.Deps {
	return student.Deps{Me: a.me, Fees: a.fee, Calendar: a.calendar, Programmes: a.programme, Payments: a.payment,
		Registration: a.registration, Students: a.student, Files: a.files, Notifications: a.notification, Clock: a.inf.clock,
		Holds: a.hold, Helpdesk: a.helpdesk}
}

// adminDeps are the services the admin area of the web app calls.
func adminDeps(a *App) admin.Deps {
	return admin.Deps{Institution: a.institution, Campuses: a.campus, Modules: a.modules, Setup: a.setup,
		Roles: a.roles, Units: a.orgunit, Me: a.me, Calendar: a.calendar, Clock: a.inf.clock,
		Fees: a.fee, Payments: a.payment,
		Students: a.student, Registration: a.registration, Notifications: a.notification, Programmes: a.programme, Courses: a.course,
		Rules: a.rules, Curricula: a.curriculum, Admissions: a.admission,
		Holds: a.hold, HoldCounts: holdCounts{db: a.inf.db, d: a.holdDir},
		Facilities: a.facility, Helpdesk: a.helpdesk,
		Staff: a.staff, AuditLog: a.auditlog}
}

// holdCounts reads hold.Directory.ActiveCounts in a read transaction of its own, for the All
// students list's Holds column (the page shows it only to hold readers).
type holdCounts struct {
	db interface {
		ReadTx(ctx context.Context, fn func(context.Context) error) error
	}
	d *hold.Directory
}

func (c holdCounts) ActiveCounts(ctx context.Context, students []uuid.UUID) (map[uuid.UUID]int, error) {
	var out map[uuid.UUID]int
	err := c.db.ReadTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = c.d.ActiveCounts(ctx, students)
		return err
	})
	return out, err
}

// applicantDeps are the services the applicant portal (M05, /apply) calls.
func applicantDeps(a *App, cfg config.Config) applicant.Deps {
	return applicant.Deps{Admissions: a.admission, Me: a.me, Files: a.files, Notifications: a.notification, Clock: a.inf.clock,
		Secure: cfg.Env == "staging" || cfg.Env == "production"}
}
