package access

import (
	"context"

	"unisys/internal/database"
)

// PGAuthorizer loads the actor's active role assignments (cached per request) and
// checks Policy + scope: self, institution, org-unit ancestry via org_closure,
// relationships, offerings.
type PGAuthorizer struct{ db *database.DB }

func New(db *database.DB) *PGAuthorizer { return &PGAuthorizer{db: db} }

// Can fails closed until the role-assignment store lands with the S-06 slice.
// TODO(S-06): load role_assignments via database.Conn(ctx) and evaluate Policy.
func (a *PGAuthorizer) Can(ctx context.Context, action Action, r Resource) (Decision, error) {
	if _, ok := Policy[action]; !ok {
		return Decision{Reason: "unknown_action"}, nil
	}
	return Decision{Reason: "not_implemented"}, nil
}
