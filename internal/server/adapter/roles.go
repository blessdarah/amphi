package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
)

// RolesUnits adapts orgunit.Directory → roles.Units: faculties and schools carry faculty roles,
// departments carry department roles.
func RolesUnits(d *orgunit.Directory) roles.Units { return rolesUnits{d} }

type rolesUnits struct{ d *orgunit.Directory }

func (u rolesUnits) ActiveUnitScope(ctx context.Context, id uuid.UUID) (roles.Scope, bool, error) {
	t, ok, err := u.d.UnitKind(ctx, id)
	if err != nil || !ok {
		return "", false, err
	}
	switch t {
	case orgunit.TypeFaculty, orgunit.TypeSchool:
		return roles.ScopeFaculty, true, nil
	case orgunit.TypeDepartment:
		return roles.ScopeDepartment, true, nil
	}
	return "", false, nil
}
