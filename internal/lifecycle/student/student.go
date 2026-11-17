// Package student is M06 Enrolment & records (LLD M06 Student Records).
package student

import (
	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusDeferred  Status = "deferred"
	StatusSuspended Status = "suspended"
	StatusWithdrawn Status = "withdrawn"
	StatusGraduated Status = "graduated"
)

// Student is the aggregate root. TODO(M06): Enrol, UpdateContact, ChangeStatus, matricule format.
type Student struct {
	ID                  uuid.UUID
	TenantID            uuid.UUID
	PersonID            uuid.UUID
	Matricule           string
	ProgrammeID         uuid.UUID
	CurriculumVersionID uuid.UUID
	FacultyID           uuid.UUID
	Level               int
	Category            string
	Status              Status
	Version             int
}

func (s Student) AuditView() any {
	return map[string]any{"id": s.ID, "matricule": s.Matricule, "status": s.Status, "level": s.Level}
}

var ErrNotFound = apperr.NotFound("student.not_found")
