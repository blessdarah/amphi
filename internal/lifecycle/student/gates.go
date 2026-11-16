package student

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/platform/apperr"
)

// StatusGate provides status.* gates (ADR-008).
type StatusGate struct {
	code    gate.Code
	allowed []Status
	dir     *Directory
}

func NewStatusGate(code gate.Code, dir *Directory, allowed ...Status) StatusGate {
	return StatusGate{code: code, allowed: allowed, dir: dir}
}

func (g StatusGate) Code() gate.Code { return g.code }

func (g StatusGate) Check(ctx context.Context, studentID uuid.UUID, _ gate.StudentAction) (*apperr.Gate, error) {
	s, err := g.dir.Basic(ctx, studentID)
	if err != nil {
		return nil, err
	}
	for _, ok := range g.allowed {
		if s.Status == ok {
			return nil, nil
		}
	}
	return &apperr.Gate{Code: string(g.code), Reason: "gate." + string(g.code)}, nil
}
