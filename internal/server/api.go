package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"unisys/internal/foundation/module"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/httpx"
	"unisys/internal/server/assessmenthttp"
	"unisys/internal/server/commshttp"
	"unisys/internal/server/financehttp"
	"unisys/internal/server/foundationhttp"
	"unisys/internal/server/lifecyclehttp"
	"unisys/internal/server/operationshttp"
	"unisys/internal/tenancy"
)

// The API is code-first: each <context>http package declares its operations and wire
// types with huma, and the OpenAPI document is generated from them (api/openapi.yaml,
// written by `make gen-api` and checked by TestOpenAPISpecIsCurrent).

// specVersion is the contract version in the OpenAPI document. It is not the build
// version, so the committed spec only changes when the API does.
const specVersion = "1.0.0"

// newAPI registers every operation on mux. Paths are absolute (/v1/...).
func newAPI(mux *http.ServeMux, a *App) huma.API {
	api := humago.New(mux, apiConfig())
	api.UseMiddleware(moduleGate(api)) // before any Register: huma applies middleware at registration
	foundationhttp.RegisterFaculties(api, a.orgunit)
	foundationhttp.RegisterDepartments(api, a.orgunit)
	foundationhttp.RegisterStructure(api, a.orgunit, a.roles)
	foundationhttp.RegisterInstitution(api, a.institution)
	foundationhttp.RegisterRoles(api, a.roles)
	foundationhttp.RegisterStaff(api, a.staff)
	foundationhttp.RegisterCalendar(api, a.calendar, a.calendarDir)
	foundationhttp.RegisterCampuses(api, a.campus)
	foundationhttp.RegisterModules(api, a.modules)
	foundationhttp.RegisterMe(api, a.me)
	foundationhttp.RegisterProgrammes(api, a.programme)
	foundationhttp.RegisterCurricula(api, a.curriculum)
	foundationhttp.RegisterAcademicRules(api, a.rules)
	foundationhttp.RegisterInbox(api, a.newInbox(), schoolZone)
	assessmenthttp.RegisterMarks(api, a.marks)
	assessmenthttp.RegisterResults(api, a.results)
	assessmenthttp.RegisterTranscripts(api, a.transcript, a.results)
	assessmenthttp.RegisterAppeals(api, a.results)
	assessmenthttp.RegisterResitSheets(api, a.results)
	foundationhttp.Register(api, a.course)
	foundationhttp.RegisterImports(api, a.orgunit, a.course, a.programme)
	financehttp.Register(api, a.fee)
	financehttp.RegisterFeeStructures(api, a.fee)
	financehttp.RegisterInvoices(api, a.fee)
	financehttp.RegisterRelief(api, a.fee)
	financehttp.RegisterPayments(api, a.payment)
	financehttp.RegisterHolds(api, a.hold)
	lifecyclehttp.Register(api, a.registration)
	lifecyclehttp.RegisterStudents(api, a.student)
	lifecyclehttp.RegisterAdmissions(api, a.admission)
	foundationhttp.RegisterFiles(api, a.files)
	commshttp.Register(api, a.notification)
	operationshttp.RegisterFacilities(api, a.facility)
	operationshttp.RegisterHelpdesk(api, a.helpdesk)
	groupTags(api.OpenAPI(), []tagGroup{
		{"Foundation", foundationhttp.Tags()},
		{"Finance", financehttp.Tags()},
		{"Lifecycle", lifecyclehttp.Tags()},
		{"Assessment", assessmenthttp.Tags()},
		{"Communications", commshttp.Tags()},
		{"Operations", operationshttp.Tags()},
	})
	extensibleEnums(api.OpenAPI(), map[string][]string{"InboxItem": {"kind"}, "GradeChangeRow": {"kind"}})
	return api
}

// moduleGate refuses an operation of a switched-off module (A-01 step 4): one whose Metadata
// names a module the tenant hasn't enabled answers 403 module.disabled. Operations without a
// module belong to the core and always run. The tenant's modules come with it from the resolver.
func moduleGate(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(hc huma.Context, next func(huma.Context)) {
		if code, _ := hc.Operation().Metadata["module"].(string); code != "" {
			if t, ok := tenancy.From(hc.Context()); !ok || !t.HasModule(code) {
				_ = huma.WriteErr(api, hc, http.StatusForbidden, "", module.Disabled(code))
				return
			}
		}
		next(hc)
	}
}

// tagGroup is one module (bounded context) and its resources.
type tagGroup struct {
	name string
	tags []*huma.Tag
}

// groupTags lists every resource tag with its description, and groups them by module
// under x-tagGroups, so docs viewers show Module → Resource → operations.
func groupTags(oa *huma.OpenAPI, groups []tagGroup) {
	var list []map[string]any
	for _, g := range groups {
		names := make([]string, 0, len(g.tags))
		for _, t := range g.tags {
			oa.Tags = append(oa.Tags, t)
			names = append(names, t.Name)
		}
		list = append(list, map[string]any{"name": g.name, "tags": names})
	}
	if oa.Extensions == nil {
		oa.Extensions = map[string]any{}
	}
	oa.Extensions["x-tagGroups"] = list
}

func apiConfig() huma.Config {
	cfg := huma.DefaultConfig("UniSys API", specVersion)
	// No $schema field or Link header in responses: clients get exactly the documented shape.
	cfg.CreateHooks = nil
	// The spec and docs are served by http.go outside the tenant and auth chain.
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "", "", ""
	cfg.Info.Description = "Code-first: generated from internal/server/*http. Every error is RFC 9457 Problem Details."
	cfg.Servers = []*huma.Server{{
		URL:       "https://{tenant}.unisys.cm",
		Variables: map[string]*huma.ServerVariable{"tenant": {Default: "uba"}},
	}}
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearer": {Type: "http", Scheme: "bearer", BearerFormat: "JWT"},
	}
	cfg.Security = []map[string][]string{{"bearer": {}}}
	return cfg
}

// OpenAPISpec returns the generated OpenAPI 3.1 document as YAML. It needs no
// services or database: registering operations only reads their types.
func OpenAPISpec() ([]byte, error) {
	return newAPI(http.NewServeMux(), &App{}).OpenAPI().YAML()
}

// ---------- errors ----------

// Problem is the body of every API error: httpx.Problem, made usable by huma.
type Problem httpx.Problem

func (p *Problem) Error() string             { return string(p.Code) }
func (p *Problem) GetStatus() int            { return p.Status }
func (p *Problem) ContentType(string) string { return "application/problem+json" }

func init() {
	// Handlers always send arrays (never null), so document them that way.
	huma.DefaultArrayNullable = false

	// huma calls these for its own errors (validation, unknown content type) and for
	// any error a handler returns. Both become our Problem in the caller's locale.
	huma.NewErrorWithContext = func(hc huma.Context, status int, msg string, errs ...error) huma.StatusError {
		ctx := context.Background()
		if hc != nil {
			ctx = hc.Context()
		}
		return problemFor(ctx, status, errs)
	}
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		return problemFor(context.Background(), status, errs)
	}
}

func problemFor(ctx context.Context, status int, errs []error) *Problem {
	// A service error carries its own code and status.
	for _, err := range errs {
		var e *apperr.Error
		if errors.As(err, &e) {
			p := Problem(httpx.NewProblem(ctx, e))
			return &p
		}
	}
	var e *apperr.Error
	switch {
	case status >= 500:
		e = apperr.Internal(errors.Join(errs...))
	case status == http.StatusUnauthorized:
		e = apperr.Unauthorized()
	case status == http.StatusNotFound:
		e = apperr.NotFound(apperr.CodeNotFound)
	default: // 400, 406, 413, 415, 422: the request itself is wrong
		e = &apperr.Error{Code: apperr.CodeBadRequest, Status: status}
	}
	p := Problem(httpx.NewProblem(ctx, e))
	for _, err := range errs {
		var d huma.ErrorDetailer
		if errors.As(err, &d) {
			det := d.ErrorDetail()
			p.Errors = append(p.Errors, httpx.FieldError{Location: det.Location, Message: det.Message})
		}
	}
	return &p
}

// extensibleEnums publishes response properties whose values grow as modules are added (an Inbox
// item's kind, a grade change's kind) as x-extensible-enum instead of enum: clients must accept a
// value they don't know yet, so adding one isn't a breaking change (oasdiff in CI).
func extensibleEnums(oa *huma.OpenAPI, props map[string][]string) {
	for name, fields := range props {
		s, ok := oa.Components.Schemas.Map()[name]
		if !ok {
			continue
		}
		for _, f := range fields {
			p, ok := s.Properties[f]
			if !ok || len(p.Enum) == 0 {
				continue
			}
			if p.Extensions == nil {
				p.Extensions = map[string]any{}
			}
			p.Extensions["x-extensible-enum"] = p.Enum
			p.Enum = nil
		}
	}
}
