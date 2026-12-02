// Package admin is the staff area of the web app: the set-up wizard (A-01, Paper P0-01) and
// Setup → People & access (A-02, Paper P0-02), through the same services as /v1.
//
// routes.go is only the route table. Each flow has its handlers in a file of its own, next to
// its templates: setup.go and institution.go (wizard.templ, page state in wizard.go), access.go
// (access.templ). helpers.go is what more than one flow uses.
package admin

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/auditlog"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/rules"
	"unisys/internal/foundation/setup"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/admission"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/operations/facility"
	"unisys/internal/operations/helpdesk"
	"unisys/internal/platform/clock"
	"unisys/web"
)

// Deps are the services the admin pages call.
type Deps struct {
	Inbox       Inbox       // the staff Inbox (A-22): what waits on the caller
	Marks       Marks       // Academics → Results: marks sheets and their review (M13, A-19)
	Results     Results     // Academics → Results → Juries: deliberations and publication (M15, A-20)
	Resits      Resits      // Academics → Results → Resits: the resit list (M15, A-21)
	Transcripts Transcripts // Academics → Results → Transcripts: requests, issue, reissue (M16, A-21)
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

	// Students, Academics → offerings, the registration window, Communications (A-13 to A-17, M28)
	Students      *student.Service
	Registration  *registration.Service
	Notifications *notification.Service
	Programmes    *programme.Service
	Courses       *course.Service
	Rules         *rules.Service      // Academics → Academic rules (A-08)
	Curricula     *curriculum.Service // Academics → Programmes: curriculum versions and their approval (A-07)
	Admissions    *admission.Service  // Students → Admissions (M05)

	// Students → Records → Holds (M17, P3-14): the holds list, the drawers, the record's panel
	Holds      *hold.Service
	HoldCounts HoldCounter // the All students list's Holds column

	// Setup → Staff accounts and Audit log (A-04, A-24, Paper P0-04, P6-24)
	Staff    *staff.Service
	AuditLog *auditlog.Service

	// Facilities (M26, A-37) and Requests (M27, A-36)
	Facilities *facility.Service
	Helpdesk   *helpdesk.Service
}

// HoldCounter is how many holds in force each student has (hold.Directory.ActiveCounts, in a
// read transaction of its own).
type HoldCounter interface {
	ActiveCounts(ctx context.Context, students []uuid.UUID) (map[uuid.UUID]int, error)
}

type handlers struct{ d Deps }

// Pages adds the admin pages to the web app.
func Pages(d Deps) web.Area {
	h := &handlers{d: d}
	return func(mux *http.ServeMux) {
		mux.HandleFunc("GET /institution/logo", h.logo)

		// Home (A-22, Paper P6-22): the staff dashboard
		mux.HandleFunc("GET /home", web.RequireUser(h.home))

		// Inbox (A-22, Paper P6-22): every decision waiting on the caller
		mux.HandleFunc("GET /admin/inbox", web.RequireUser(h.inboxPage))

		// Academics → Results (M13, A-19, Paper P5-19): marks sheets and their review
		mux.HandleFunc("GET /admin/marks", web.RequireUser(h.marksBoard))
		mux.HandleFunc("GET /admin/marks/offerings/{id}", web.RequireUser(h.marksOpen))
		mux.HandleFunc("GET /admin/marks/{id}", web.RequireUser(h.marksSheet))
		mux.HandleFunc("POST /admin/marks/{id}/marks", web.RequireUser(h.saveMarks))
		mux.HandleFunc("POST /admin/marks/{id}/items", web.RequireUser(h.saveItems))
		mux.HandleFunc("POST /admin/marks/{id}/submit", web.RequireUser(h.submitMarks))
		mux.HandleFunc("POST /admin/marks/{id}/approve", web.RequireUser(h.approveMarks))
		mux.HandleFunc("POST /admin/marks/{id}/return", web.RequireUser(h.returnMarks))
		// Academics → Results → Juries (M15, A-20, Paper P5-20): deliberations and publication
		mux.HandleFunc("GET /admin/results", web.RequireUser(h.juries))
		mux.HandleFunc("POST /admin/results/convene", web.RequireUser(h.convene))
		mux.HandleFunc("GET /admin/results/{id}", web.RequireUser(h.deliberation))
		mux.HandleFunc("POST /admin/results/{id}/decide", web.RequireUser(h.decideResult))
		mux.HandleFunc("POST /admin/results/{id}/sign", web.RequireUser(h.signDeliberation))
		mux.HandleFunc("POST /admin/results/{id}/publish", web.RequireUser(h.publishResults))
		// Academics → Results → Resits and Transcripts (M15, M16, A-21, Paper P5-21)
		mux.HandleFunc("GET /admin/resits", web.RequireUser(h.resitList))
		mux.HandleFunc("GET /admin/transcripts", web.RequireUser(h.transcriptsQueue))
		mux.HandleFunc("POST /admin/transcripts/new", web.RequireUser(h.newRequest))
		mux.HandleFunc("GET /admin/transcripts/{id}", web.RequireUser(h.documentRequest))
		mux.HandleFunc("POST /admin/transcripts/{id}/issue", web.RequireUser(h.issueRequest))
		mux.HandleFunc("POST /admin/transcripts/{id}/cancel", web.RequireUser(h.cancelRequest))
		mux.HandleFunc("POST /admin/transcripts/{id}/reissue", web.RequireUser(h.reissueRequest))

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

		// Setup → Staff accounts (A-04, Paper P0-04)
		mux.HandleFunc("GET /admin/staff", web.RequireUser(h.staffList))
		mux.HandleFunc("POST /admin/staff/invite", web.RequireUser(h.staffInvite))
		mux.HandleFunc("POST /admin/staff/bulk", web.RequireUser(h.staffBulk))
		mux.HandleFunc("GET /admin/staff/{id}", web.RequireUser(h.staffRecord))
		mux.HandleFunc("POST /admin/staff/{id}", web.RequireUser(h.staffUpdate))
		mux.HandleFunc("POST /admin/staff/{id}/{do}", web.RequireUser(h.staffChange))

		// Setup → Audit log (A-24, Paper P6-24): read-only, exported with a reason
		mux.HandleFunc("GET /admin/audit", web.RequireUser(h.auditList))
		mux.HandleFunc("POST /admin/audit/export", web.RequireUser(h.auditExportPost))
		mux.HandleFunc("POST /admin/scopes/assign", web.RequireUser(h.assign))
		mux.HandleFunc("POST /admin/role-assignments/{id}/revoke", web.RequireUser(h.revoke))
		mux.HandleFunc("POST /admin/roles/{key}/bulk", web.RequireUser(h.bulkRole))
		mux.HandleFunc("POST /admin/roles/history/bulk", web.RequireUser(h.bulkHistory))

		// Academics → Faculties & departments (A-03, Paper P0-03)
		mux.HandleFunc("GET /admin/structure", web.RequireUser(h.structureList))
		mux.HandleFunc("POST /admin/structure/faculties", web.RequireUser(h.createFaculty))
		mux.HandleFunc("POST /admin/structure/bulk", web.RequireUser(h.bulkFaculties))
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
		mux.HandleFunc("POST /admin/structure/{id}/bulk", web.RequireUser(h.bulkDepartments))

		// Academics → Course bank (US-M03, Paper P1-06)
		mux.HandleFunc("GET /admin/courses", web.RequireUser(h.coursesList))
		mux.HandleFunc("POST /admin/courses", web.RequireUser(h.createCourse))
		mux.HandleFunc("GET /admin/courses/{id}", web.RequireUser(h.courseRecord))
		mux.HandleFunc("POST /admin/courses/{id}/edit", web.RequireUser(h.editCourse))
		mux.HandleFunc("POST /admin/courses/{id}/retire", web.RequireUser(h.retireCourse))
		mux.HandleFunc("POST /admin/courses/{id}/delete", web.RequireUser(h.deleteCourse))

		// Academics → Programmes and their curricula (US-M02, A-07, Paper P1-07)
		mux.HandleFunc("GET /admin/programmes", web.RequireUser(h.programmesList))
		mux.HandleFunc("POST /admin/programmes", web.RequireUser(h.createProgramme))
		mux.HandleFunc("GET /admin/programmes/{id}", web.RequireUser(h.programmeRecord))
		mux.HandleFunc("POST /admin/programmes/{id}/edit", web.RequireUser(h.editProgramme))
		mux.HandleFunc("POST /admin/programmes/{id}/curricula", web.RequireUser(h.newVersion))
		mux.HandleFunc("POST /admin/programmes/{id}/{verb}", web.RequireUser(h.programmeVerb))
		mux.HandleFunc("POST /admin/curricula/{id}/add", web.RequireUser(h.addCourses))
		mux.HandleFunc("POST /admin/curricula/{id}/remove", web.RequireUser(h.removeCourse))
		mux.HandleFunc("POST /admin/curricula/{id}/groups", web.RequireUser(h.addGroup))
		mux.HandleFunc("POST /admin/curricula/{id}/groups/remove", web.RequireUser(h.removeGroup))
		mux.HandleFunc("POST /admin/curricula/{id}/details", web.RequireUser(h.versionDetails))
		mux.HandleFunc("POST /admin/curricula/{id}/{verb}", web.RequireUser(h.versionAction))

		// Academics → Academic rules (A-08, Paper P1-08)
		mux.HandleFunc("GET /admin/rules", web.RequireUser(h.rulesOverview))
		mux.HandleFunc("POST /admin/rules", web.RequireUser(h.createRules))
		mux.HandleFunc("GET /admin/rules/history", web.RequireUser(h.rulesHistory))
		mux.HandleFunc("GET /admin/rules/{id}", web.RequireUser(h.rulesVersion))
		mux.HandleFunc("POST /admin/rules/{id}/submit", web.RequireUser(h.submitRules))
		mux.HandleFunc("POST /admin/rules/{id}/withdraw", web.RequireUser(h.withdrawRules))
		mux.HandleFunc("POST /admin/rules/{id}/approve", web.RequireUser(h.approveRules))
		mux.HandleFunc("POST /admin/rules/{id}/reject", web.RequireUser(h.rejectRules))
		mux.HandleFunc("POST /admin/rules/{id}/delete", web.RequireUser(h.deleteRules))
		mux.HandleFunc("GET /admin/rules/{id}/sections/{section}", web.RequireUser(h.rulesSection))
		mux.HandleFunc("POST /admin/rules/{id}/sections/{section}", web.RequireUser(h.saveSection))

		// Money → Fee structures (A-09, Paper P2-09) and Reconciliation (A-10, Paper P2-10)
		mux.HandleFunc("GET /admin/fees/structures", web.RequireUser(h.feesList))
		mux.HandleFunc("POST /admin/fees/structures", web.RequireUser(h.createStructure))
		mux.HandleFunc("POST /admin/fees/structures/copy", web.RequireUser(h.copyStructures))
		mux.HandleFunc("POST /admin/fees/structures/bulk", web.RequireUser(h.bulkStructures))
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
		mux.HandleFunc("POST /admin/reconciliation/bulk", web.RequireUser(h.bulkReconciliation))
		mux.HandleFunc("POST /admin/reconciliation/import", web.RequireUser(h.importStatement))
		mux.HandleFunc("POST /admin/reconciliation/lines/{id}/assign", web.RequireUser(h.assignLine))
		mux.HandleFunc("POST /admin/reconciliation/lines/{id}/close", web.RequireUser(h.closeLine))

		// Money → Scholarships (M17, Paper P2-11). /{id}/{page} and /{id}/{verb} also carry a
		// nomination (/nominations/{id}), so they don't overlap with /{id}/nominate.
		mux.HandleFunc("GET /admin/fees/scholarships", web.RequireUser(h.scholarships))
		mux.HandleFunc("POST /admin/fees/scholarships", web.RequireUser(h.createScheme))
		mux.HandleFunc("GET /admin/fees/scholarships/new", web.RequireUser(h.newScheme))
		mux.HandleFunc("GET /admin/fees/scholarships/nominations", web.RequireUser(h.nominationQueue))
		mux.HandleFunc("GET /admin/fees/scholarships/{id}", web.RequireUser(h.schemeRecordPage))
		mux.HandleFunc("GET /admin/fees/scholarships/{id}/{page}", web.RequireUser(h.schemeGet))
		mux.HandleFunc("POST /admin/fees/scholarships/{id}/{verb}", web.RequireUser(h.schemePost))

		// Money → Invoices, a student's fees, waivers, and a fee structure's penalty and hold
		// settings (M17 second slice, Paper P2-09, P2-11)
		mux.HandleFunc("POST /admin/fees/structures/{id}/rules", web.RequireUser(h.saveStructureRules))
		mux.HandleFunc("GET /admin/fees/invoices", web.RequireUser(h.invoices))
		mux.HandleFunc("GET /admin/fees/invoices/missing", web.RequireUser(h.missingInvoices))
		mux.HandleFunc("POST /admin/fees/invoices/missing/issue", web.RequireUser(h.issueMissing))
		mux.HandleFunc("POST /admin/fees/invoices/missing/issue-all", web.RequireUser(h.issueAllMissing))
		mux.HandleFunc("POST /admin/fees/invoices/missing/bulk", web.RequireUser(h.bulkMissing))
		mux.HandleFunc("GET /admin/fees/students/{id}", web.RequireUser(h.studentFees))
		mux.HandleFunc("POST /admin/fees/students/{id}/waivers", web.RequireUser(h.requestWaiver))
		mux.HandleFunc("POST /admin/fees/students/{id}/issue", web.RequireUser(h.issueStudentInvoice))
		mux.HandleFunc("GET /admin/fees/waivers", web.RequireUser(h.waivers))
		mux.HandleFunc("POST /admin/fees/waivers/bulk", web.RequireUser(h.bulkWaivers))
		mux.HandleFunc("POST /admin/fees/waivers/{id}/approve", web.RequireUser(h.approveWaiver))
		mux.HandleFunc("POST /admin/fees/waivers/{id}/reject", web.RequireUser(h.rejectWaiver))
		h.studentRoutes(mux)
		h.admissionIntakeRoutes(mux)
		h.holdRoutes(mux)
		h.facilityRoutes(mux)
		h.requestRoutes(mux)
	}
}

// studentRoutes are Students (A-13, A-14), Academics → Course offerings (A-15), the registration
// window (A-17) and Communications → Announcements (M28).
func (h *handlers) studentRoutes(mux *http.ServeMux) {
	// Academics → Teaching → Course offerings (A-15, Paper P4-15)
	mux.HandleFunc("GET /admin/offerings", web.RequireUser(h.offerings))
	mux.HandleFunc("POST /admin/offerings/start", web.RequireUser(h.startOfferings))
	mux.HandleFunc("POST /admin/offerings/submit", web.RequireUser(h.submitOfferings))
	mux.HandleFunc("POST /admin/offerings/decision", web.RequireUser(h.decideOfferings))
	mux.HandleFunc("POST /admin/offerings/save", web.RequireUser(h.saveOffering))
	mux.HandleFunc("POST /admin/offerings/{id}/withdraw", web.RequireUser(h.withdrawOffering))
	mux.HandleFunc("POST /admin/offerings/{id}/delete", web.RequireUser(h.deleteOffering))
	mux.HandleFunc("POST /admin/offerings/bulk", web.RequireUser(h.bulkOfferings))
	mux.HandleFunc("GET /admin/offerings/{id}/class-list", web.RequireUser(h.classList))

	// Students → Semester → Registration (A-17, Paper P4-17)
	mux.HandleFunc("GET /admin/registration", web.RequireUser(h.windowBoard))
	mux.HandleFunc("GET /admin/registration/not-registered", web.RequireUser(h.notRegistered))
	mux.HandleFunc("GET /admin/registration/exceptions", web.RequireUser(h.exceptions))
	mux.HandleFunc("POST /admin/registration/exceptions/{id}/decide", web.RequireUser(h.decideExceptionPost))
	mux.HandleFunc("POST /admin/registration/exceptions/bulk", web.RequireUser(h.bulkExceptions))

	// Communications → Announcements (US-M28-06, 08)
	mux.HandleFunc("GET /admin/announcements", web.RequireUser(h.announcements))
	mux.HandleFunc("POST /admin/announcements", web.RequireUser(h.sendAnnouncement))
	mux.HandleFunc("GET /admin/announcements/new", web.RequireUser(h.composeAnnouncement))
	mux.HandleFunc("POST /admin/announcements/{id}/retract", web.RequireUser(h.retractAnnouncement))
	mux.HandleFunc("POST /admin/announcements/bulk", web.RequireUser(h.bulkAnnouncements))

	// Students → Intake → Matriculation (A-13, Paper P3-13)
	mux.HandleFunc("GET /admin/matriculation", web.RequireUser(h.matriculation))
	mux.HandleFunc("POST /admin/matriculation/preview", web.RequireUser(h.previewMatricules))
	mux.HandleFunc("POST /admin/matriculation/batch", web.RequireUser(h.matriculateBatch))
	mux.HandleFunc("GET /admin/matriculation/import", web.RequireUser(h.studentImportPage))
	mux.HandleFunc("POST /admin/matriculation/import", web.RequireUser(h.studentImportUpload))
	mux.HandleFunc("GET /admin/matriculation/import/template", web.RequireUser(h.studentImportTemplate))
	mux.HandleFunc("GET /admin/matriculation/migrate", web.RequireUser(h.studentImportPage))
	mux.HandleFunc("POST /admin/matriculation/migrate", web.RequireUser(h.studentImportUpload))

	// Students → Records (A-14, Paper P3-14)
	mux.HandleFunc("GET /admin/students", web.RequireUser(h.studentsList))
	mux.HandleFunc("GET /admin/students/documents", web.RequireUser(h.documentQueue))
	mux.HandleFunc("POST /admin/students/documents/{id}/review", web.RequireUser(h.reviewDocument))
	mux.HandleFunc("POST /admin/students/documents/bulk", web.RequireUser(h.bulkDocuments))
	mux.HandleFunc("GET /admin/students/corrections", web.RequireUser(h.corrections))
	mux.HandleFunc("POST /admin/students/corrections/{id}/decide", web.RequireUser(h.decideCorrection))
	mux.HandleFunc("POST /admin/students/corrections/bulk", web.RequireUser(h.bulkCorrections))
	mux.HandleFunc("GET /admin/students/status-requests", web.RequireUser(h.statusRequests))
	mux.HandleFunc("POST /admin/students/status-requests/{id}/decide", web.RequireUser(h.decideStatusRequest))
	mux.HandleFunc("POST /admin/students/status-requests/{id}/record", web.RequireUser(h.recordStatusRequest))
	mux.HandleFunc("POST /admin/students/status-requests/bulk", web.RequireUser(h.bulkRequests))
	mux.HandleFunc("GET /admin/students/{id}", web.RequireUser(h.studentRecord))
	mux.HandleFunc("POST /admin/students/{id}/status-requests", web.RequireUser(h.requestStatusChange))
	mux.HandleFunc("GET /admin/students/{id}/files/{file}", web.RequireUser(h.studentFile))

	// Students → Admissions, part 2 (M05, Paper P3-12, P3b-27): admission lists and the Dean's
	// approval (lists, lists/{faculty}), decision letters (letters), the offers board (offers) and
	// the waitlist (waitlist). The page is a path value (admissionsPage) so that these routes
	// stay less specific than /admin/admissions/applications/{id} and never clash with it.
	mux.HandleFunc("GET /admin/admissions/{intake}/{page}", web.RequireUser(h.admissionsPage))
	mux.HandleFunc("POST /admin/admissions/{intake}/{page}", web.RequireUser(h.admissionsPost))
	mux.HandleFunc("GET /admin/admissions/{intake}/{page}/{item}", web.RequireUser(h.admissionsItem))
	mux.HandleFunc("POST /admin/admissions/{intake}/{page}/{item}/{verb}", web.RequireUser(h.admissionsItemPost))
}

// holdRoutes are Students → Records → Holds (M17, Paper P3-14 · Place hold drawer): the list with
// its tabs, filters and bulk lift, the place and lift drawers' posts (from the list or a record).
func (h *handlers) holdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/students/holds", web.RequireUser(h.holdsList))
	mux.HandleFunc("POST /admin/students/holds/place", web.RequireUser(h.placeHold))
	mux.HandleFunc("POST /admin/students/holds/bulk", web.RequireUser(h.bulkHolds))
	mux.HandleFunc("POST /admin/students/holds/{id}/lift", web.RequireUser(h.liftHold))
}

// facilityRoutes are Facilities (M26, A-37, Paper "University System · Admin" Phase 7).
func (h *handlers) facilityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/facilities", web.RequireUser(h.venues))
	mux.HandleFunc("POST /admin/facilities/venues", web.RequireUser(h.addVenue))
	mux.HandleFunc("GET /admin/facilities/venues/{id}", web.RequireUser(h.venue))
	mux.HandleFunc("POST /admin/facilities/venues/{id}", web.RequireUser(h.editVenue))
	mux.HandleFunc("POST /admin/facilities/venues/{id}/out", web.RequireUser(h.venueStep("out")))
	mux.HandleFunc("POST /admin/facilities/venues/{id}/back", web.RequireUser(h.venueStep("back")))
	mux.HandleFunc("POST /admin/facilities/venues/{id}/archive", web.RequireUser(h.venueStep("archive")))
	mux.HandleFunc("GET /admin/facilities/bookings", web.RequireUser(h.bookings))
	mux.HandleFunc("GET /admin/facilities/bookings/new", web.RequireUser(h.newBooking))
	mux.HandleFunc("POST /admin/facilities/bookings/new", web.RequireUser(h.postBooking))
	mux.HandleFunc("GET /admin/facilities/bookings/{id}", web.RequireUser(h.booking))
	mux.HandleFunc("POST /admin/facilities/bookings/{id}/approve", web.RequireUser(h.bookingStep("approve")))
	mux.HandleFunc("POST /admin/facilities/bookings/{id}/refuse", web.RequireUser(h.bookingStep("refuse")))
	mux.HandleFunc("POST /admin/facilities/bookings/{id}/cancel", web.RequireUser(h.bookingStep("cancel")))
	mux.HandleFunc("GET /admin/facilities/tickets", web.RequireUser(h.tickets))
	mux.HandleFunc("POST /admin/facilities/tickets", web.RequireUser(h.reportProblem))
	mux.HandleFunc("GET /admin/facilities/tickets/{id}", web.RequireUser(h.ticket))
	mux.HandleFunc("POST /admin/facilities/tickets/{id}/assign", web.RequireUser(h.assignTicket))
	mux.HandleFunc("POST /admin/facilities/tickets/{id}/start", web.RequireUser(h.ticketStep("start")))
	mux.HandleFunc("POST /admin/facilities/tickets/{id}/done", web.RequireUser(h.ticketStep("done")))
	mux.HandleFunc("POST /admin/facilities/tickets/{id}/reopen", web.RequireUser(h.ticketStep("reopen")))
	mux.HandleFunc("POST /admin/facilities/tickets/{id}/close", web.RequireUser(h.ticketStep("close")))
	mux.HandleFunc("GET /admin/facilities/technicians", web.RequireUser(h.technicians))
	mux.HandleFunc("POST /admin/facilities/technicians", web.RequireUser(h.addTechnician))
	mux.HandleFunc("POST /admin/facilities/technicians/{id}/deactivate", web.RequireUser(h.deactivateTechnician))
}

// requestRoutes are Requests (M27, A-36, Paper "University System · Admin" Phase 8).
func (h *handlers) requestRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/requests", web.RequireUser(h.helpQueue))
	mux.HandleFunc("GET /admin/requests/categories", web.RequireUser(h.categories))
	mux.HandleFunc("POST /admin/requests/categories", web.RequireUser(h.saveCategory))
	mux.HandleFunc("POST /admin/requests/categories/{id}/archive", web.RequireUser(h.categoryStep("archive")))
	mux.HandleFunc("POST /admin/requests/categories/{id}/restore", web.RequireUser(h.categoryStep("restore")))
	mux.HandleFunc("GET /admin/requests/{id}", web.RequireUser(h.helpRequest))
	mux.HandleFunc("POST /admin/requests/{id}/pick-up", web.RequireUser(h.requestStep("pick-up")))
	mux.HandleFunc("POST /admin/requests/{id}/answer", web.RequireUser(h.answerRequest))
	mux.HandleFunc("POST /admin/requests/{id}/note", web.RequireUser(h.noteRequest))
	mux.HandleFunc("POST /admin/requests/{id}/resolve", web.RequireUser(h.requestStep("resolve")))
	mux.HandleFunc("POST /admin/requests/{id}/reassign", web.RequireUser(h.requestStep("reassign")))
	mux.HandleFunc("POST /admin/requests/{id}/reroute", web.RequireUser(h.requestStep("reroute")))
}
