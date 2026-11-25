package dash

import (
	"slices"

	"unisys/internal/access"
	"unisys/internal/foundation/me"
)

// OnlyApplicant: every role the user holds today is the applicant's (M05): no staff role and not
// a student yet. Their portal is /apply; the student and staff Homes send them there.
func OnlyApplicant(m me.Me) bool {
	if m.Student != nil || m.Staff != nil || len(m.Roles) == 0 {
		return false
	}
	return !slices.ContainsFunc(m.Roles, func(r me.Role) bool { return r.Role != string(access.RoleApplicant) })
}
