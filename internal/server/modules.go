package server

import (
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/course"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// buildModules constructs each feature service, passing ports. Order matters:
// a provider is built before any consumer that depends on it.
func buildModules(a *App, inf *infra) {
	a.calendar = calendar.NewService(calendar.NewStore(), inf.clock)
	a.course = course.NewService(course.Deps{
		Tx: inf.db, Store: course.NewStore(), Usage: courseUsage{}, Access: inf.access, Clock: inf.clock,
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
