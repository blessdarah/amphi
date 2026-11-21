package server

import (
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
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
	"unisys/internal/foundation/setup"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// buildModules constructs each feature service, passing ports. Order matters:
// a provider is built before any consumer that depends on it.
func buildModules(a *App, inf *infra) {
	// Directories first: other modules read through them, and they need nothing but a store.
	a.calendarDir = calendar.NewDirectory(calendar.NewStore(), inf.clock)
	a.orgunitDir = orgunit.NewDirectory(orgunit.NewStore())
	a.courseDir = course.NewDirectory(course.NewStore())
	a.programmeDir = programme.NewDirectory(programme.NewStore())
	a.curriculaDir = curriculum.NewDirectory(curriculum.NewStore())
	a.rolesDir = roles.NewDirectory(roles.NewStore(), inf.clock)
	a.staffDir = staff.NewDirectory(staff.NewStore())
	a.holdDir = hold.NewDirectory(hold.NewStore())
	studentStore := student.NewStore()
	studentCal := studentCalendar{a.calendarDir}
	a.studentDir = student.NewDirectory(studentStore, studentCal)

	a.calendar = calendar.NewService(calendar.Deps{
		Tx: inf.db, Store: calendar.NewStore(), Faculties: calendarFaculties{a}, Access: inf.access, Read: a.calendarDir,
	})
	a.orgunit = orgunit.NewService(orgunit.Deps{
		Tx: inf.db, Store: orgunit.NewStore(), Courses: orgunitCourses{a}, Programmes: orgunitProgrammes{a},
		Students: orgunitStudents{a}, Heads: orgunitHeads{a}, Access: inf.access, Clock: inf.clock,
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
		Tx: inf.db, Accounts: me.NewStore(), Roles: meRoles{a}, Units: meUnits{a}, Staff: meStaff{a},
		Students: meStudents{a}, Modules: meModules{}, Clock: inf.clock,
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
		Tx: inf.db, Store: course.NewStore(), Usage: courseUsage{a}, Departments: courseDepartments{a},
		Access: inf.access, Clock: inf.clock,
	})
	a.curriculum = curriculum.NewService(curriculum.Deps{
		Tx: inf.db, Store: curriculum.NewStore(), Programmes: curriculumProgrammes{a}, Courses: curriculumCourses{a},
		Calendar: curriculumCalendar{a}, Access: inf.access, Clock: inf.clock,
	})

	a.setup = setup.NewService(setup.Deps{Tx: inf.db, Store: setup.NewStore(), Access: inf.access, Clock: inf.clock})
	a.institution = institution.NewService(institution.Deps{
		Tx: inf.db, Store: institution.NewStore(), Structure: institutionStructure{a},
		Students: institutionStudents{a}, Cache: institutionCache{inf.tenants}, Access: inf.access, Clock: inf.clock,
	})

	a.student = student.NewService(student.Deps{
		Tx: inf.db, Store: studentStore, Calendar: studentCal, Access: inf.access, Clock: inf.clock,
	})

	a.hold = hold.NewService(hold.Deps{Tx: inf.db, Store: hold.NewStore(), Clock: inf.clock})

	a.fee = fee.NewService(fee.Deps{
		Tx: inf.db, Invoices: fee.NewStore(),
		Students: a.studentDir, Holds: feeHolds{a.holdDir}, Calendar: feeCalendar{a.calendarDir},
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
