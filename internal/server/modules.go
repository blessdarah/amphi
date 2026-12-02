package server

import (
	"context"
	"time"

	"unisys/internal/assessment/marks"
	"unisys/internal/assessment/results"
	"unisys/internal/assessment/transcript"
	"unisys/internal/comms/notification"
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/auditlog"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/files"
	"unisys/internal/foundation/inbox"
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
	"unisys/internal/platform/objectstore"
	"unisys/internal/server/adapter"
	"unisys/internal/tenancy"
	"unisys/web/admin"
)

// buildModules constructs each feature service, passing ports. Directories come first: every
// adapter (internal/server/adapter) reads one, and they depend only on their own store. Then
// the services, a provider before any consumer of its Service (only staff → roles).
func buildModules(a *App, inf *infra) {
	// Directories first: other modules read through them, and they need nothing but a store.
	a.calendarDir = calendar.NewDirectory(calendar.NewStore(), inf.clock)
	a.orgunitDir = orgunit.NewDirectory(orgunit.NewStore())
	a.courseDir = course.NewDirectory(course.NewStore())
	a.programmeDir = programme.NewDirectory(programme.NewStore())
	a.curriculaDir = curriculum.NewDirectory(curriculum.NewStore())
	a.rulesDir = rules.NewDirectory(rules.NewStore())
	a.rolesDir = roles.NewDirectory(roles.NewStore(), inf.clock)
	a.staffDir = staff.NewDirectory(staff.NewStore())
	a.holdDir = hold.NewDirectory(hold.NewStore())
	studentStore := student.NewStore()
	studentCal := adapter.StudentCalendar(a.calendarDir)
	a.studentDir = student.NewDirectory(studentStore, studentCal)
	a.campusDir = campus.NewDirectory(campus.NewStore())

	a.calendar = calendar.NewService(calendar.Deps{
		Tx: inf.db, Store: calendar.NewStore(), Faculties: adapter.CalendarFaculties(a.orgunitDir), Access: inf.access, Read: a.calendarDir,
	})
	a.orgunit = orgunit.NewService(orgunit.Deps{
		Tx: inf.db, Store: orgunit.NewStore(), Courses: adapter.OrgunitCourses(a.courseDir), Programmes: adapter.OrgunitProgrammes(a.programmeDir),
		Students: a.studentDir, Heads: adapter.OrgunitHeads(a.rolesDir), Access: inf.access, Clock: inf.clock,
	})
	a.roles = roles.NewService(roles.Deps{
		Tx: inf.db, Store: roles.NewStore(), Units: adapter.RolesUnits(a.orgunitDir), Access: inf.access, Clock: inf.clock,
	})
	a.campus = campus.NewService(campus.Deps{
		Tx: inf.db, Store: campus.NewStore(), Units: adapter.CampusUnits(a.orgunitDir), Access: inf.access, Clock: inf.clock,
	})
	a.modules = module.NewService(module.Deps{
		Tx: inf.db, Store: module.NewStore(), Access: inf.access, Cache: adapter.TenantCache(inf.tenants),
	})
	a.me = me.NewService(me.Deps{
		Tx: inf.db, Accounts: me.NewStore(), Roles: adapter.MeRoles(a.rolesDir), Units: adapter.MeUnits(a.orgunitDir), Staff: adapter.MeStaff(a.staffDir),
		Students: adapter.MeStudents(a.studentDir), Modules: adapter.MeModules(), Clock: inf.clock,
	})
	a.staff = newStaff(a, inf)
	a.auditlog = auditlog.NewService(auditlog.Deps{Tx: inf.db, Access: inf.access, Clock: inf.clock})
	a.programme = programme.NewService(programme.Deps{
		Tx: inf.db, Store: programme.NewStore(), Departments: a.orgunitDir, Students: a.studentDir,
		Access: inf.access, Clock: inf.clock,
	})
	a.course = course.NewService(course.Deps{
		Tx: inf.db, Store: course.NewStore(), Usage: adapter.CourseUsage(a.curriculaDir), Departments: a.orgunitDir,
		Access: inf.access, Clock: inf.clock,
	})
	a.curriculum = curriculum.NewService(curriculum.Deps{
		Tx: inf.db, Store: curriculum.NewStore(), Programmes: adapter.CurriculumProgrammes(a.programmeDir), Courses: adapter.CurriculumCourses(a.courseDir),
		Calendar: adapter.CurriculumCalendar(a.calendarDir), Access: inf.access, Clock: inf.clock,
	})

	a.rules = rules.NewService(rules.Deps{
		Tx: inf.db, Store: rules.NewStore(), Faculties: adapter.RulesFaculties(a.orgunitDir), Calendar: adapter.RulesCalendar(a.calendarDir),
		Access: inf.access, Clock: inf.clock,
	})

	a.setup = setup.NewService(setup.Deps{Tx: inf.db, Store: setup.NewStore(), Access: inf.access, Clock: inf.clock})
	a.institution = institution.NewService(institution.Deps{
		Tx: inf.db, Store: institution.NewStore(), Structure: adapter.InstitutionStructure(a.calendarDir, a.orgunitDir, a.rulesDir),
		Students: a.studentDir, Cache: adapter.TenantCache(inf.tenants), Access: inf.access, Clock: inf.clock,
	})

	objects := objectstore.New(objectstore.Config{Endpoint: a.cfg.Storage.Endpoint, Region: a.cfg.Storage.Region, Bucket: a.cfg.Storage.Bucket,
		AccessKey: a.cfg.Storage.AccessKey, SecretKey: a.cfg.Storage.SecretKey})
	// The audit log's storage jobs (00038): partitions ahead, daily digests, old months to the bucket.
	var archive auditlog.Archive
	if a.cfg.Storage.Endpoint != "" {
		archive = objects
	}
	a.auditJobs = auditlog.NewJobs(auditlog.JobDeps{Tx: inf.db, Partitions: auditlog.PoolPartitions{Pool: inf.db.Pool()},
		Schools: moduleTenants{db: inf.db, tenants: inf.tenants}, Archive: archive, Clock: inf.clock,
		HotMonths: a.cfg.Storage.AuditHotMonths})
	filesStore := files.NewStore()
	// No virus scanner yet: uploads count as clean only on local and test environments, so a
	// staging or production school can't rely on a file nobody scanned.
	a.files = files.NewService(files.Deps{Tx: inf.db, Store: filesStore, Objects: objects, Clock: inf.clock,
		TrustUploads: a.cfg.Env == "local" || a.cfg.Env == "test"})
	a.filesDir = files.NewDirectory(filesStore, a.files)
	a.student = newStudent(a, inf)
	a.admission = newAdmission(a, inf)

	// finance/hold (M17 second slice)
	a.hold = hold.NewService(hold.Deps{
		Tx: inf.db, Store: hold.NewStore(), Students: adapter.HoldStudents(a.studentDir), Staff: adapter.HoldStaff(a.staffDir),
		Calendar: adapter.HoldCalendar(a.calendarDir), Roles: adapter.HoldRoles(), Overdue: adapter.HoldOverdue(func() *fee.Directory { return a.feeDir }),
		Tenants: moduleTenants{db: inf.db, tenants: inf.tenants}, Access: inf.access, Clock: inf.clock,
	})

	feeStore := fee.NewStore()
	a.fee = fee.NewService(fee.Deps{
		Tx: inf.db, Invoices: feeStore, Structures: feeStore, Credits: feeStore, Gaps: feeStore, Waivers: feeStore,
		Schemes: feeStore, Awards: feeStore, Programmes: adapter.FeeProgrammes(a.programmeDir),
		Students: adapter.FeeStudents(a.studentDir), Holds: adapter.FeeHolds(a.holdDir), Calendar: adapter.FeeCalendar(a.calendarDir),
		Roles: adapter.FeeRoles(), Tenants: moduleTenants{db: inf.db, tenants: inf.tenants}, Access: inf.access, Clock: inf.clock,
	})

	a.feeDir = fee.NewDirectory(fee.NewStore(), adapter.FeeCalendar(a.calendarDir))
	a.payment = newPayment(a, inf, payment.NewAggregator(payment.AggregatorConfig{BaseURL: a.cfg.Payment.AggregatorURL,
		Secret: a.cfg.Payment.CallbackSecret, CallbackURL: a.cfg.Payment.CallbackURL}), objectstore.New(objectstore.Config{
		Endpoint: a.cfg.Storage.Endpoint, Region: a.cfg.Storage.Region, Bucket: a.cfg.Storage.Bucket,
		AccessKey: a.cfg.Storage.AccessKey, SecretKey: a.cfg.Storage.SecretKey}))

	a.notification = notification.NewService(notification.Deps{
		Tx: inf.db, Store: notification.NewStore(), Access: inf.access, Clock: inf.clock,
		Students: adapter.NotificationStudents(a.studentDir, a.programmeDir, a.orgunitDir),
		Units:    adapter.NotificationUnits(a.orgunitDir, a.programmeDir), People: adapter.NotificationPeople(a.staffDir),
	})

	a.registration = registration.NewService(registration.Deps{
		Tx: inf.db, Store: registration.NewStore(), Eligibility: a.gates, Access: inf.access, Clock: inf.clock,
		Students: adapter.RegistrationStudents(a.studentDir), Calendar: adapter.RegistrationCalendar(a.calendarDir),
		Curricula: adapter.RegistrationCurricula(a.curriculaDir), Programmes: adapter.RegistrationProgrammes(a.programmeDir, a.orgunitDir),
		Courses: adapter.RegistrationCourses(a.courseDir), Staff: adapter.RegistrationStaff(a.staffDir),
	})
	a.regDir = registration.NewDirectory(registration.NewStore(), adapter.RegistrationStudents(a.studentDir))

	a.marks = marks.NewService(marks.Deps{
		Tx: inf.db, Store: marks.NewStore(), Offerings: adapter.MarksOfferings(a.regDir), Courses: adapter.MarksCourses(a.courseDir),
		Units: adapter.MarksUnits(a.orgunitDir), Heads: adapter.MarksHeads(a.rolesDir), Grading: adapter.MarksGrading(a.rulesDir, a.calendarDir),
		Access: inf.access, Clock: inf.clock,
	})
	a.results = results.NewService(results.Deps{
		Tx: inf.db, Store: results.NewStore(), Registrations: adapter.ResultsRegistrations(a.regDir),
		Marks: adapter.ResultsMarks(marks.NewDirectory(marks.NewStore())), Students: adapter.ResultsStudents(a.studentDir),
		Grading: adapter.ResultsGrading(a.rulesDir, a.calendarDir), Programmes: adapter.ResultsProgrammes(a.programmeDir),
		Staff: adapter.ResultsStaff(a.staffDir, a.rolesDir), Access: inf.access, Clock: inf.clock,
	})
	a.transcript = transcript.NewService(transcript.Deps{
		Tx: inf.db, Store: transcript.NewStore(), Students: adapter.TranscriptStudents(a.studentDir),
		Results: adapter.TranscriptResults(results.NewDirectory(results.NewStore())), Holds: adapter.TranscriptHolds(a.holdDir),
		Calendar: adapter.TranscriptCalendar(a.calendarDir), Catalogue: adapter.TranscriptCatalogue(a.programmeDir, a.regDir),
		Rules: adapter.TranscriptRules(a.rulesDir, a.calendarDir), Access: inf.access, Clock: inf.clock,
	})

	// operations: facilities and venues (M26), requests and helpdesk (M27)
	a.facility = facility.NewService(facility.Deps{
		Tx: inf.db, Store: facility.NewStore(), Campuses: adapter.FacilityCampuses(a.campusDir), Units: adapter.FacilityUnits(a.orgunitDir),
		People: a.rolesDir, Access: inf.access, Clock: inf.clock,
	})
	a.helpdesk = helpdesk.NewService(helpdesk.Deps{
		Tx: inf.db, Store: helpdesk.NewStore(), Students: adapter.HelpdeskStudents(a.studentDir, a.programmeDir),
		Staff: adapter.HelpdeskStaff(a.rolesDir), Roles: adapter.HelpdeskRoles(), Access: inf.access, Clock: inf.clock,
	})
}

// newPayment builds the payment service around a gateway and file store (integration tests
// swap in fakes, testkit.go).
func newPayment(a *App, inf *infra, g payment.Gateway, f payment.Files) *payment.Service {
	return payment.NewService(payment.Deps{
		Tx: inf.db, Store: payment.NewStore(), Routes: payment.NewRoutes(inf.db.Platform()), Tenants: inf.tenants, Gateway: g,
		Invoices: adapter.PaymentInvoices(a.feeDir), Students: adapter.PaymentStudents(a.studentDir), Files: f,
		Calendar: adapter.PaymentCalendar(a.calendarDir), Schools: adapter.PaymentSchools(institution.NewStore()),
		Access: inf.access, Clock: inf.clock,
	})
}

// newStudent builds the student service around the identity provider in inf (integration tests
// swap in a fake one, testkit.go).
func newStudent(a *App, inf *infra) *student.Service {
	return student.NewService(student.Deps{
		Tx: inf.db, Store: student.NewStore(), Calendar: adapter.StudentCalendar(a.calendarDir),
		Programmes: adapter.StudentProgrammes(a.programmeDir, a.orgunitDir), Curricula: adapter.StudentCurricula(a.curriculaDir),
		Institution: adapter.StudentInstitution(institution.NewStore()), Identity: adapter.StudentIdentity(inf.identityProvider),
		Files: a.filesDir, Access: inf.access, Clock: inf.clock,
	})
}

// newAdmission builds the admissions service around the identity provider in inf (integration
// tests swap in a fake one, testkit.go).
func newAdmission(a *App, inf *infra) *admission.Service {
	return admission.NewService(admission.Deps{
		Tx: inf.db, Store: admission.NewStore(), Programmes: adapter.AdmissionProgrammes(a.programmeDir, a.orgunitDir),
		Calendar: adapter.AdmissionCalendar(a.calendarDir), Identity: adapter.AdmissionIdentity(inf.identityProvider), Files: a.filesDir,
		Deans: adapter.AdmissionDeans(a.rolesDir), Tenants: moduleTenants{db: inf.db, tenants: inf.tenants}, Access: inf.access, Clock: inf.clock,
	})
}

// newStaff builds the staff service around the identity provider in inf (integration tests
// swap in a fake one, testkit.go).
func newStaff(a *App, inf *infra) *staff.Service {
	return staff.NewService(staff.Deps{
		Tx: inf.db, Store: staff.NewStore(), Identity: inf.identityProvider, Roles: adapter.StaffRoles(a.roles),
		Access: inf.access, Clock: inf.clock,
	})
}

// newInbox gathers every decision step's source (A-22). Built with the router, so services a
// test swaps (payments, students) are the ones it asks.
func (a *App) newInbox() *inbox.Service {
	if a.inf == nil { // the OpenAPI document registers operations without services
		return inbox.NewService(inbox.Deps{})
	}
	return inbox.NewService(inbox.Deps{
		Sources: adapter.InboxSources(adapter.InboxModules{
			Tx: a.inf.db, Units: a.orgunit, UnitDir: a.orgunitDir, Roles: a.roles, Curricula: a.curriculum, ProgrammeDir: a.programmeDir,
			Rules: a.rules, Students: a.student, StudentDir: a.studentDir, Registration: a.registration, CalendarDir: a.calendarDir,
			Payments: a.payment, Marks: a.marks, Results: a.results, Transcripts: a.transcript,
		}),
		People: adapter.InboxPeople(a.inf.db, a.rolesDir),
		Clock:  a.inf.clock,
	})
}

// schoolZone is the school's time zone (UTC when it has none).
func schoolZone(ctx context.Context) *time.Location {
	if t, ok := tenancy.From(ctx); ok && t.TimeZone != nil {
		return t.TimeZone
	}
	return time.UTC
}

// withInbox gives the admin pages the staff Inbox (A-22).
func withInbox(d admin.Deps, a *App) admin.Deps {
	d.Inbox = a.newInbox()
	if a.marks != nil {
		d.Marks = a.marks
	}
	if a.results != nil {
		d.Results = a.results
		d.Resits = a.results
	}
	if a.transcript != nil {
		d.Transcripts = a.transcript
	}
	return d
}
