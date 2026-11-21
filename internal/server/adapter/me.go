package adapter

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/student"
	"unisys/internal/tenancy"
)

// GET /v1/me: the signed-in user's own roles, units, records and modules.

// MeRoles adapts roles.Directory → me.Roles. Reading one's own roles needs no permission.
func MeRoles(d *roles.Directory) me.Roles { return meRoles{d} }

type meRoles struct{ d *roles.Directory }

func (m meRoles) ActiveFor(ctx context.Context, userID uuid.UUID, at time.Time) ([]me.Role, error) {
	items, err := m.d.ActiveFor(ctx, userID, at)
	if err != nil {
		return nil, err
	}
	out := make([]me.Role, 0, len(items))
	for _, a := range items {
		r := me.Role{AssignmentID: a.ID, Role: a.Role, Scope: string(a.Scope), ValidFrom: a.ValidFrom, ValidTo: a.ValidTo, Acting: a.Acting}
		if a.ScopeID != nil {
			r.Unit = &me.Unit{ID: *a.ScopeID}
		}
		out = append(out, r)
	}
	return out, nil
}

// MeUnits adapts orgunit.Directory → me.Units.
func MeUnits(d *orgunit.Directory) me.Units { return meUnits{d} }

type meUnits struct{ d *orgunit.Directory }

func (m meUnits) Units(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]me.Unit, error) {
	units, err := m.d.Units(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]me.Unit, len(units))
	for id, u := range units {
		out[id] = me.Unit{ID: u.ID, Type: string(u.Type), Code: u.Code, NameEN: u.NameEN, NameFR: u.NameFR}
	}
	return out, nil
}

// MeStaff adapts staff.Directory → me.StaffRecords.
func MeStaff(d *staff.Directory) me.StaffRecords { return meStaff{d} }

type meStaff struct{ d *staff.Directory }

func (m meStaff) ForUser(ctx context.Context, userID uuid.UUID) (*me.Staff, error) {
	s, err := m.d.ForUser(ctx, userID)
	if s == nil || err != nil {
		return nil, err
	}
	return &me.Staff{StaffNumber: s.StaffNumber, Contract: string(s.Contract), Email: s.Email}, nil
}

// MeStudents adapts student.Directory → me.Students.
func MeStudents(d *student.Directory) me.Students { return meStudents{d} }

type meStudents struct{ d *student.Directory }

func (m meStudents) ForPerson(ctx context.Context, personID uuid.UUID) (*me.Student, error) {
	s, err := m.d.ForPerson(ctx, personID)
	if s == nil || err != nil {
		return nil, err
	}
	return &me.Student{ID: s.ID, Matricule: s.Matricule, Status: string(s.Status), Level: s.Level,
		ProgrammeID: s.ProgrammeID, FacultyID: s.FacultyID}, nil
}

// MeModules: core modules plus those the tenant has switched on (from the resolver).
func MeModules() me.Modules { return meModules{} }

type meModules struct{}

func (meModules) On(ctx context.Context) []string {
	t, _ := tenancy.From(ctx)
	var out []string
	for _, m := range module.Catalogue {
		if m.Core || t.HasModule(m.Code) {
			out = append(out, m.Code)
		}
	}
	return out
}
