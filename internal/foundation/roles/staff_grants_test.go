package roles_test

import (
	"slices"
	"testing"

	"unisys/internal/access"
	"unisys/internal/foundation/roles"
)

// Any appointed member of staff books a venue, reports a problem and may work a helpdesk queue:
// the grant must name every role in the catalogue, at the scope it is appointed at.
func TestStaffGrantsCoverCatalogue(t *testing.T) {
	for _, act := range []access.Action{access.FacilityBook, access.FacilityReport, access.HelpdeskHandle} {
		for _, r := range roles.Catalogue {
			g := access.Grant{Role: access.Role(r.Key), Scope: access.ScopeType(r.Scope)}
			if !slices.Contains(access.Policy[act], g) {
				t.Errorf("%s: role %s at %s scope is missing", act, r.Key, r.Scope)
			}
		}
	}
}
