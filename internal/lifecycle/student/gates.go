package student

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/platform/apperr"
)

// Gate providers (LLD M06 §8):
//
//	status.not_enrolled  passes when status is active AND enrolled for the current year (BR-LIFE-002)
//	status.not_active    passes when status is active
type statusGate struct {
	code         gate.Code
	dir          *Directory
	needEnrolled bool
}

func NotEnrolledGate(dir *Directory) gate.Provider {
	return statusGate{gate.StatusNotEnrolled, dir, true}
}
func NotActiveGate(dir *Directory) gate.Provider { return statusGate{gate.StatusNotActive, dir, false} }

// NotEnrolledOrAdmittedGate guards payment.initiate. Applicants pay through admissions (M05),
// which doesn't exist yet, so today only active students pass.
func NotEnrolledOrAdmittedGate(dir *Directory) gate.Provider {
	return statusGate{gate.StatusNotEnrolledOrAdmitted, dir, false}
}

func (g statusGate) Code() gate.Code { return g.code }

func (g statusGate) Check(ctx context.Context, studentID uuid.UUID, _ gate.StudentAction) (*apperr.Gate, error) {
	s, err := g.dir.Basic(ctx, studentID)
	if err != nil {
		return nil, err
	}
	ok := s.Status == StatusActive
	if ok && g.needEnrolled {
		if ok, err = g.dir.IsEnrolledForCurrentYear(ctx, studentID); err != nil {
			return nil, err
		}
	}
	if ok {
		return nil, nil
	}
	return &apperr.Gate{Code: string(g.code), Reason: "gate." + string(g.code),
		Clear: &apperr.ClearAction{Type: "open_request"}}, nil
}
