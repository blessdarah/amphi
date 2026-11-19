package server

import (
	"unisys/internal/finance/hold"
	"unisys/internal/gate"
	"unisys/internal/lifecycle/student"
)

// registerGates: providers + the Wave 1 action → gate list map (ADR-008).
func registerGates(g *gate.Registry, a *App) {
	g.Provide(student.NotEnrolledGate(a.studentDir))
	g.Provide(student.NotEnrolledOrAdmittedGate(a.studentDir))
	g.Provide(student.NotActiveGate(a.studentDir))
	g.Provide(hold.NewRegistrationGate(a.holdDir))
	// TODO(M01): calendar provides window.closed; it goes first in the registration lists.

	g.Map(gate.RegistrationSubmit, gate.StatusNotEnrolled, gate.HoldRegistration)
	g.Map(gate.AddDropChange, gate.StatusNotEnrolled, gate.HoldRegistration)
	g.Map(gate.PaymentInitiate, gate.StatusNotEnrolledOrAdmitted)
	g.Map(gate.DocumentUpload, gate.StatusNotActive)
}
