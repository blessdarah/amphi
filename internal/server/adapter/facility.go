package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/campus"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/operations/facility"
)

// FacilityCampuses adapts campus.Directory → facility.Campuses.
func FacilityCampuses(d *campus.Directory) facility.Campuses { return facilityCampuses{d} }

type facilityCampuses struct{ d *campus.Directory }

func (c facilityCampuses) Active(ctx context.Context) ([]facility.Campus, error) {
	cs, err := c.d.Active(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]facility.Campus, 0, len(cs))
	for _, x := range cs {
		out = append(out, facility.Campus{ID: x.ID, Code: x.Code, NameEN: x.NameEN, NameFR: x.NameFR})
	}
	return out, nil
}

// FacilityUnits adapts orgunit.Directory → facility.Units.
func FacilityUnits(d *orgunit.Directory) facility.Units { return facilityUnits{d} }

type facilityUnits struct{ d *orgunit.Directory }

func toFacilityUnit(u orgunit.Unit) facility.Unit {
	return facility.Unit{ID: u.ID, Code: u.Code, NameEN: u.NameEN, NameFR: u.NameFR, ParentID: u.ParentID}
}

func (u facilityUnits) Units(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]facility.Unit, error) {
	us, err := u.d.Units(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]facility.Unit, len(us))
	for id, x := range us {
		out[id] = toFacilityUnit(x)
	}
	return out, nil
}

func (u facilityUnits) Active(ctx context.Context) ([]facility.Unit, error) {
	us, err := u.d.ActiveUnits(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]facility.Unit, 0, len(us))
	for _, x := range us {
		out = append(out, toFacilityUnit(x))
	}
	return out, nil
}
