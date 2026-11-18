package server

import (
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/setup"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// buildModules constructs each feature service, passing ports. Order matters:
// a provider is built before any consumer that depends on it.
func buildModules(a *App, inf *infra) {
	a.calendar = calendar.NewService(calendar.NewStore(), inf.clock)
	a.calendarAdm = calendar.NewAdmin(calendar.AdminDeps{
		Tx: inf.db, Store: calendar.NewStore(), Faculties: calendarFaculties{a}, Access: inf.access, Read: a.calendar,
	})
	// course and orgunit each ask the other one question, so their adapters read the
	// service from App when called rather than when built.
	a.orgunit = orgunit.NewService(orgunit.Deps{
		Tx: inf.db, Store: orgunit.NewStore(), Courses: orgunitCourses{a}, Programmes: orgunitProgrammes{a}, Access: inf.access, Clock: inf.clock,
	})
	a.roles = roles.NewService(roles.Deps{
		Tx: inf.db, Store: roles.NewStore(), Units: rolesUnits{a}, Access: inf.access, Clock: inf.clock,
	})
	a.campus = campus.NewService(campus.Deps{
		Tx: inf.db, Store: campus.NewStore(), Units: campusUnits{a}, Access: inf.access, Clock: inf.clock,
	})
	a.modules = module.NewService(module.Deps{
		Tx: inf.db, Store: module.NewStore(), Access: inf.access, Cache: institutionCache{inf.tenants},
	})
	a.me = me.NewService(me.Deps{
		Tx: inf.db, Accounts: me.NewStore(), Roles: meRoles{}, Units: meUnits{}, Staff: meStaff{},
		Students: meStudents{}, Modules: meModules{}, Clock: inf.clock,
	})
	a.staff = staff.NewService(staff.Deps{
		Tx: inf.db, Store: staff.NewStore(), Identity: inf.identityProvider, Roles: staffRoles{a},
		Access: inf.access, Clock: inf.clock,
	})
	a.programme = programme.NewService(programme.Deps{
		Tx: inf.db, Store: programme.NewStore(), Departments: courseDepartments{a}, Students: programmeStudents{a},
		Access: inf.access, Clock: inf.clock,
	})
	a.course = course.NewService(course.Deps{
		Tx: inf.db, Store: course.NewStore(), Usage: courseUsage{}, Departments: courseDepartments{a},
		Access: inf.access, Clock: inf.clock,
	})

	a.setup = setup.NewService(setup.Deps{Tx: inf.db, Store: setup.NewStore(), Access: inf.access, Clock: inf.clock})
	a.institution = institution.NewService(institution.Deps{
		Tx: inf.db, Store: institution.NewStore(), Structure: institutionStructure{units: orgunit.NewStore(), cal: a.calendar},
		Students: institutionStudents{a}, Cache: institutionCache{inf.tenants}, Access: inf.access, Clock: inf.clock,
	})

	studentStore := student.NewStore()
	studentCal := studentCalendar{a.calendar}
	a.students = student.NewDirectory(studentStore, studentCal)
	a.student = student.NewService(student.Deps{
		Tx: inf.db, Store: studentStore, Calendar: studentCal, Access: inf.access, Clock: inf.clock,
	})

	a.hold = hold.NewService(hold.Deps{Tx: inf.db, Store: hold.NewStore(), Clock: inf.clock})

	a.fee = fee.NewService(fee.Deps{
		Tx: inf.db, Invoices: fee.NewStore(),
		Students: a.students, Holds: feeHolds{a.hold}, Calendar: feeCalendar{a.calendar},
		Access: inf.access, Clock: inf.clock,
	})

	a.payment = payment.NewService(payment.Deps{
		Tx: inf.db, Store: payment.NewStore(), Gateway: payment.NewAggregator(),
		Access: inf.access, Clock: inf.clock,
	})

	a.registration = registration.NewService(registration.Deps{
		Tx: inf.db, Store: registration.NewStore(), Eligibility: a.gates,
		Access: inf.access, Clock: inf.clock,
	})
}
