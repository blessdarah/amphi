package server

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/lifecycle/student"
)

// Tiny adapters where a consumer's port ≠ the provider's method shape.
// Ports are defined by the consumer; the provider just exposes plain methods.

// feeStudents adapts student.Directory → fee.StudentDirectory.
type feeStudents struct{ d *student.Directory }

func (a feeStudents) CurrentFor(ctx context.Context, personID uuid.UUID) (fee.Student, error) {
	s, err := a.d.CurrentFor(ctx, personID)
	if err != nil {
		return fee.Student{}, err
	}
	return fee.Student{ID: s.ID, PersonID: s.PersonID}, nil
}

// feeHolds adapts hold.Service → fee.Holds.
type feeHolds struct{ s *hold.Service }

func (a feeHolds) ActiveCount(ctx context.Context, studentID uuid.UUID) (int, error) {
	hs, err := a.s.ActiveFor(ctx, studentID)
	return len(hs), err
}
