package access

import (
	"context"
	"slices"

	"unisys/internal/platform/actor"
)

// CallerRoles are the roles the signed-in user holds right now, at any scope, for domain rules
// that name roles on a record (a hold's lift roles, finance/hold). all is true for the system and
// job actors, and for the superadmin where it counts: they stand for every role. Call inside
// database.Tx.
func CallerRoles(ctx context.Context) (roles []string, all bool, err error) {
	act, ok := actor.From(ctx)
	if !ok {
		return nil, false, nil
	}
	if act.Kind == actor.KindSystem || act.Kind == actor.KindJob {
		return nil, true, nil
	}
	as, err := assignments(ctx, act.UserID)
	if err != nil {
		return nil, false, err
	}
	if isSuperAdmin(as) {
		return nil, true, nil
	}
	for _, a := range as {
		if !slices.Contains(roles, string(a.Role)) {
			roles = append(roles, string(a.Role))
		}
	}
	return roles, false, nil
}

// CallerAssignments are the signed-in user's active role assignments with their scope, for
// domain rules that match a role on a record to a unit (a helpdesk category's office, a venue's
// owning unit). all is true for the system and job actors, and for the superadmin where it
// counts: they stand for every role everywhere. Call inside database.Tx.
func CallerAssignments(ctx context.Context) (as []Assignment, all bool, err error) {
	act, ok := actor.From(ctx)
	if !ok {
		return nil, false, nil
	}
	if act.Kind == actor.KindSystem || act.Kind == actor.KindJob {
		return nil, true, nil
	}
	if as, err = assignments(ctx, act.UserID); err != nil {
		return nil, false, err
	}
	if isSuperAdmin(as) {
		return nil, true, nil
	}
	return as, false, nil
}
