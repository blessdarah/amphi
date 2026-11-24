package server

import (
	"unisys/internal/finance/hold"
	"unisys/internal/gate"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
	"unisys/internal/server/adapter"
)

// registerGates: providers + the Wave 1 action → gate list map (ADR-008).
func registerGates(g *gate.Registry, a *App) {
	g.Provide(student.NotEnrolledGate(a.studentDir))
	g.Provide(student.NotEnrolledOrAdmittedGate(a.studentDir))
	g.Provide(student.NotActiveGate(a.studentDir))
	g.Provide(hold.NewRegistrationGate(a.holdDir))
	// window.closed: the faculty's registration or add/drop window, or an approved late registration (A-17)
	g.Provide(registration.NewWindowGate(adapter.RegistrationCalendar(a.calendarDir), adapter.RegistrationStudents(a.studentDir),
		registration.NewStore()))

	g.Map(gate.RegistrationSubmit, gate.WindowClosed, gate.StatusNotEnrolled, gate.HoldRegistration)
	g.Map(gate.AddDropChange, gate.WindowClosed, gate.StatusNotEnrolled, gate.HoldRegistration)
	g.Map(gate.PaymentInitiate, gate.StatusNotEnrolledOrAdmitted)
	g.Map(gate.DocumentUpload, gate.StatusNotActive)
}
