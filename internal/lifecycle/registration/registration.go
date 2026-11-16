// Package registration is M07 Course registration (LLD M07 Course Registration).
package registration

import "github.com/google/uuid"

type Status string

const (
	StatusDraft     Status = "draft"
	StatusSubmitted Status = "submitted"
	StatusApproved  Status = "approved"
)

// Registration is the aggregate root. TODO(M07).
type Registration struct {
	ID        uuid.UUID
	StudentID uuid.UUID
	Status    Status
	Version   int
}
