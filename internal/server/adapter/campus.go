package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/orgunit"
)

// CampusUnits adapts orgunit.Directory → campus.Units.
func CampusUnits(d *orgunit.Directory) campus.Units { return campusUnits{d} }

type campusUnits struct{ d *orgunit.Directory }

func (u campusUnits) IsActiveUnit(ctx context.Context, id uuid.UUID) (bool, error) {
	_, ok, err := u.d.UnitKind(ctx, id)
	return ok, err
}
