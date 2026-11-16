// Package student is M06 Enrolment & records (LLD M06 Student Records).
// This file holds the aggregate, value objects, invariants and domain errors.
package student

import (
	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusAdmitted  Status = "admitted"
	StatusEnrolled  Status = "enrolled"
	StatusSuspended Status = "suspended"
	StatusWithdrawn Status = "withdrawn"
	StatusGraduated Status = "graduated"
)

// Student is the aggregate root.
// TODO(M06): fields, state machine and BR IDs from the LLD.
type Student struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	PersonID  uuid.UUID
	Matricule string
	Status    Status
	Version   int
}

func (s Student) AuditView() any {
	return map[string]any{"id": s.ID, "matricule": s.Matricule, "status": s.Status}
}

var ErrNotFound = apperr.NotFound("student.not_found")
