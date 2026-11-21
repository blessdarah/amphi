package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/tenancy"
)

// InstitutionStructure adapts calendar.Directory and orgunit.Directory → institution.Structure
// (the go-live checks, which run inside the go-live transaction).
func InstitutionStructure(cal *calendar.Directory, units *orgunit.Directory) institution.Structure {
	return institutionStructure{cal, units}
}

type institutionStructure struct {
	cal   *calendar.Directory
	units *orgunit.Directory
}

func (s institutionStructure) HasPublishedYear(ctx context.Context) (bool, error) {
	return s.cal.HasPublishedYear(ctx)
}

func (s institutionStructure) HasActiveFaculty(ctx context.Context) (bool, error) {
	return s.units.AnyActive(ctx, orgunit.TypeFaculty, orgunit.TypeSchool)
}

func (s institutionStructure) HasActiveDepartment(ctx context.Context) (bool, error) {
	return s.units.AnyActive(ctx, orgunit.TypeDepartment)
}

// TenantCache adapts the tenant resolver → institution.TenantCache (also module.Cache). Only the
// Postgres resolver caches; any other resolver has nothing to forget.
func TenantCache(r tenancy.Resolver) institution.TenantCache { return tenantCache{r} }

type tenantCache struct{ r tenancy.Resolver }

func (c tenantCache) Forget(id uuid.UUID) {
	if f, ok := c.r.(interface{ Forget(uuid.UUID) }); ok {
		f.Forget(id)
	}
}
