package server

import (
	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/finance/payment"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// buildModules constructs each feature service, passing ports. Order matters:
// a provider is built before any consumer that depends on it.
func buildModules(a *App, inf *infra) {
	studentStore := student.NewStore()
	a.students = student.NewDirectory(studentStore)
	a.student = student.NewService(student.Deps{
		Tx: inf.db, Store: studentStore, Access: inf.access, Clock: inf.clock,
	})

	a.hold = hold.NewService(hold.Deps{Tx: inf.db, Store: hold.NewStore(), Clock: inf.clock})

	a.fee = fee.NewService(fee.Deps{
		Tx: inf.db, Store: fee.NewStore(),
		Students: feeStudents{a.students}, Holds: feeHolds{a.hold},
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
