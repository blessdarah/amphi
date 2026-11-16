package server

import (
	"unisys/internal/finance/hold"
	"unisys/internal/gate"
	"unisys/internal/lifecycle/student"
)

// registerGates: providers + the Wave 1 action → gate list map (ADR-008).
func registerGates(g *gate.Registry, a *App) {
	g.Provide(student.NewStatusGate(gate.StatusNotEnrolled, a.students, student.StatusEnrolled))
	g.Provide(student.NewStatusGate(gate.StatusNotEnrolledOrAdmitted, a.students, student.StatusEnrolled, student.StatusAdmitted))
	g.Provide(student.NewStatusGate(gate.StatusNotActive, a.students, student.StatusEnrolled, student.StatusAdmitted))
	g.Provide(hold.NewRegistrationGate(a.hold))
	// TODO(M01): calendar provides window.closed; add it to the registration actions then.

	g.Map(gate.RegistrationSubmit, gate.StatusNotEnrolled, gate.HoldRegistration)
	g.Map(gate.AddDropChange, gate.StatusNotEnrolled, gate.HoldRegistration)
	g.Map(gate.PaymentInitiate, gate.StatusNotEnrolledOrAdmitted)
	g.Map(gate.DocumentUpload, gate.StatusNotActive)
}
