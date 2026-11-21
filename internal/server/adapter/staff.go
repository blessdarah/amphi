package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/staff"
)

// StaffRoles adapts roles.Service → staff.Roles. The one cross-module write: deactivating a
// staff account ends their roles in the same transaction, after staff checked staff.manage.
func StaffRoles(s *roles.Service) staff.Roles { return staffRoles{s} }

type staffRoles struct{ s *roles.Service }

func (r staffRoles) EndAllFor(ctx context.Context, userID uuid.UUID, reason string) (int, error) {
	return r.s.EndAllFor(ctx, userID, reason)
}
