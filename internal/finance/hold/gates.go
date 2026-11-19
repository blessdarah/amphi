package hold

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/platform/apperr"
)

// RegistrationGate provides hold.registration: any active registration hold blocks.
type RegistrationGate struct{ s *Directory }

func NewRegistrationGate(s *Directory) RegistrationGate { return RegistrationGate{s: s} }

func (RegistrationGate) Code() gate.Code { return gate.HoldRegistration }

func (g RegistrationGate) Check(ctx context.Context, studentID uuid.UUID, _ gate.StudentAction) (*apperr.Gate, error) {
	holds, err := g.s.ListActive(ctx, studentID)
	if err != nil {
		return nil, err
	}
	for _, h := range holds {
		if h.Kind == KindRegistration && h.Active() {
			return &apperr.Gate{Code: string(gate.HoldRegistration), Reason: "gate.hold.registration",
				Clear: &apperr.ClearAction{Type: "pay_instalment"}}, nil
		}
	}
	return nil, nil
}
