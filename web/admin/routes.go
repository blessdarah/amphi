// Package admin is the staff area of the web app: the set-up wizard (A-01, Paper P0-01) and
// Setup → People & access (A-02, Paper P0-02), through the same services as /v1.
//
// routes.go is only the route table. Each flow has its handlers in a file of its own, next to
// its templates: setup.go and institution.go (wizard.templ, page state in wizard.go), access.go
// (access.templ). helpers.go is what more than one flow uses.
package admin

import (
	"net/http"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/setup"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the services the admin pages call.
type Deps struct {
	Institution *institution.Service
	Campuses    *campus.Service
	Modules     *module.Service
	Setup       *setup.Service
	Roles       *roles.Service
	Units       *orgunit.Service
	Me          *me.Service
	Calendar    *calendar.Service
	Clock       clock.Clock
	Fees        *fee.Service     // Money → Fee structures (A-09)
	Payments    *payment.Service // Money → Reconciliation (A-10)
}

type handlers struct{ d Deps }

// Pages adds the admin pages to the web app.
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /institution/logo", h.logo)

		// Home (A-22, Paper P6-22): the staff dashboard
		mux.HandleFunc("GET /home", web.RequireUser(h.home))

		mux.HandleFunc("GET /setup", web.RequireUser(h.start))
		mux.HandleFunc("GET /setup/resume", web.RequireUser(h.resume))
		mux.HandleFunc("GET /setup/done", web.RequireUser(h.done))
		mux.HandleFunc("POST /setup/exit", web.RequireUser(h.exit))
		for _, s := range stepList {
			mux.HandleFunc("GET /setup/"+s.slug, web.RequireUser(h.step(s.n)))
			mux.HandleFunc("POST /setup/"+s.slug, web.RequireUser(h.save(s.n)))
		}
		mux.HandleFunc("POST /setup/identity/logo", web.RequireUser(h.uploadLogo))
		mux.HandleFunc("POST /setup/campuses/add", web.RequireUser(h.addCampus))
		mux.HandleFunc("POST /setup/campuses/{id}/edit", web.RequireUser(h.editCampus))
		mux.HandleFunc("POST /setup/campuses/{id}/main", web.RequireUser(h.mainCampus))
		mux.HandleFunc("GET /setup/ids/preview", web.RequireUser(h.previewMatricule))

		// Setup → People & access (A-02, Paper P0-02)
		mux.HandleFunc("GET /admin/roles", web.RequireUser(h.rolesList))
		mux.HandleFunc("GET /admin/roles/duties", web.RequireUser(h.duties))
		mux.HandleFunc("GET /admin/roles/history", web.RequireUser(h.roleHistory))
		mux.HandleFunc("GET /admin/roles/preview", web.RequireUser(h.preview))
		mux.HandleFunc("GET /admin/roles/{key}", web.RequireUser(h.roleDetail))
		mux.HandleFunc("GET /admin/scopes", web.RequireUser(h.scopes))
		mux.HandleFunc("POST /admin/scopes/assign", web.RequireUser(h.assign))
		mux.HandleFunc("POST /admin/role-assignments/{id}/revoke", web.RequireUser(h.revoke))

		// Academics → Faculties & departments (A-03, Paper P0-03)
		mux.HandleFunc("GET /admin/structure", web.RequireUser(h.structureList))
		mux.HandleFunc("POST /admin/structure/faculties", web.RequireUser(h.createFaculty))
		mux.HandleFunc("GET /admin/structure/import", web.RequireUser(h.importPage))
		mux.HandleFunc("POST /admin/structure/import", web.RequireUser(h.importUpload))
		mux.HandleFunc("GET /admin/structure/import/template", web.RequireUser(h.importTemplate))
		mux.HandleFunc("POST /admin/structure/heads", web.RequireUser(h.appoint))
		mux.HandleFunc("POST /admin/structure/appointments/{id}/{verb}", web.RequireUser(h.decideAppointment))
		mux.HandleFunc("POST /admin/structure/departments/{id}/edit", web.RequireUser(h.editDepartment))
		mux.HandleFunc("POST /admin/structure/departments/{id}/archive", web.RequireUser(h.archiveDepartment))
		mux.HandleFunc("POST /admin/structure/departments/{id}/move", web.RequireUser(h.moveDepartment))
		mux.HandleFunc("GET /admin/structure/{id}", web.RequireUser(h.facultyView))
		mux.HandleFunc("POST /admin/structure/{id}/edit", web.RequireUser(h.editFaculty))
		mux.HandleFunc("POST /admin/structure/{id}/approve", web.RequireUser(h.approveFaculty))
		mux.HandleFunc("POST /admin/structure/{id}/refuse", web.RequireUser(h.refuseFaculty))
		mux.HandleFunc("POST /admin/structure/{id}/archive", web.RequireUser(h.archiveFaculty))
		mux.HandleFunc("POST /admin/structure/{id}/departments", web.RequireUser(h.addDepartment))

		// Money → Fee structures (A-09, Paper P2-09) and Reconciliation (A-10, Paper P2-10)
		mux.HandleFunc("GET /admin/fees/structures", web.RequireUser(h.feesList))
		mux.HandleFunc("POST /admin/fees/structures", web.RequireUser(h.createStructure))
		mux.HandleFunc("POST /admin/fees/structures/copy", web.RequireUser(h.copyStructures))
		mux.HandleFunc("GET /admin/fees/structures/{id}", web.RequireUser(h.feeStructure))
		mux.HandleFunc("POST /admin/fees/structures/{id}", web.RequireUser(h.saveStructure))
		mux.HandleFunc("POST /admin/fees/structures/{id}/publish", web.RequireUser(h.publishStructure))
		mux.HandleFunc("POST /admin/fees/structures/{id}/new-version", web.RequireUser(h.newStructureVersion))
		mux.HandleFunc("POST /admin/fees/structures/{id}/delete", web.RequireUser(h.deleteStructure))
		mux.HandleFunc("GET /admin/reconciliation", web.RequireUser(h.reconciliation))
		mux.HandleFunc("GET /admin/reconciliation/slips/{id}/file", web.RequireUser(h.slipFile))
		mux.HandleFunc("POST /admin/reconciliation/slips/{id}/confirm", web.RequireUser(h.confirmSlip))
		mux.HandleFunc("POST /admin/reconciliation/slips/{id}/reject", web.RequireUser(h.rejectSlip))
		mux.HandleFunc("POST /admin/reconciliation/approve", web.RequireUser(h.approveSlips))
		mux.HandleFunc("POST /admin/reconciliation/import", web.RequireUser(h.importStatement))
		mux.HandleFunc("POST /admin/reconciliation/lines/{id}/assign", web.RequireUser(h.assignLine))
		mux.HandleFunc("POST /admin/reconciliation/lines/{id}/close", web.RequireUser(h.closeLine))
	}
}
