// Package admin is the staff area of the web app: the set-up wizard (A-01, Paper P0-01) and
// Setup → People & access (A-02, Paper P0-02), through the same services as /v1.
//
// routes.go is only the route table. Each flow has its handlers in a file of its own, next to
// its templates: setup.go and institution.go (wizard.templ, page state in wizard.go), access.go
// (access.templ). helpers.go is what more than one flow uses.
package admin

import (
	"net/http"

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
	}
}
