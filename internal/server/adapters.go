package server

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/student"
	"unisys/internal/tenancy"
)

// Tiny adapters where a consumer's port ≠ the provider's method shape.
// Ports are defined by the consumer; the provider just exposes plain methods.
// (*student.Directory satisfies fee.StudentDirectory directly, so it needs none.)

// feeHolds adapts hold.Service → fee.HoldReader.
type feeHolds struct{ s *hold.Service }

func (a feeHolds) ListActive(ctx context.Context, studentID uuid.UUID) ([]fee.ActiveHold, error) {
	hs, err := a.s.ListActive(ctx, studentID)
	if err != nil {
		return nil, err
	}
	out := make([]fee.ActiveHold, 0, len(hs))
	for _, h := range hs {
		out = append(out, fee.ActiveHold{Kind: string(h.Kind), SourceType: h.SourceType, SourceRef: h.SourceRef, Since: h.PlacedAt})
	}
	return out, nil
}

// feeCalendar adapts calendar.Service → fee.CalendarReader.
type feeCalendar struct{ c *calendar.Service }

func (a feeCalendar) CurrentYear(ctx context.Context) (fee.AcademicYear, error) {
	y, err := a.c.CurrentYear(ctx)
	return fee.AcademicYear{ID: y.ID, Code: y.Code}, err
}
func (a feeCalendar) Today(ctx context.Context) time.Time { return a.c.Today(ctx) }

// studentCalendar adapts calendar.Service → student.Calendar.
type studentCalendar struct{ c *calendar.Service }

func (a studentCalendar) CurrentYearID(ctx context.Context) (uuid.UUID, error) {
	y, err := a.c.CurrentYear(ctx)
	return y.ID, err
}

// courseUsage answers course.UsageChecker. Curricula (M02) don't exist yet, so no course
// is in use and every active course can still be deleted or have its credits changed.
// TODO(M02): true when an approved curriculum version references the course.
type courseUsage struct{}

func (courseUsage) InUse(context.Context, uuid.UUID) (bool, error) { return false, nil }

// courseDepartments adapts orgunit.Service → course.Departments.
type courseDepartments struct{ a *App }

func (d courseDepartments) IsActiveDepartment(ctx context.Context, id uuid.UUID) (bool, error) {
	return d.a.orgunit.IsActiveDepartment(ctx, id)
}

func (d courseDepartments) ActiveDepartmentsByCode(ctx context.Context, codes []string) (map[string]uuid.UUID, error) {
	return d.a.orgunit.ActiveDepartmentsByCode(ctx, codes)
}

// institutionStructure answers institution.Structure (the go-live checks) from orgunit's
// store, because orgunit.Service's list methods open their own transaction and these run
// inside the go-live one. TODO: an orgunit.Service method usable inside a Tx (like
// IsActiveDepartment) would let this go through the service instead.
type institutionStructure struct {
	units orgunit.Store
	cal   *calendar.Service
}

func (s institutionStructure) HasPublishedYear(ctx context.Context) (bool, error) {
	return s.cal.HasPublishedYear(ctx)
}

func (s institutionStructure) HasActiveFaculty(ctx context.Context) (bool, error) {
	return s.anyActive(ctx, orgunit.TypeFaculty, orgunit.TypeSchool)
}

func (s institutionStructure) HasActiveDepartment(ctx context.Context) (bool, error) {
	return s.anyActive(ctx, orgunit.TypeDepartment)
}

func (s institutionStructure) anyActive(ctx context.Context, types ...orgunit.Type) (bool, error) {
	active := orgunit.StatusActive
	us, err := s.units.List(ctx, orgunit.Filter{Types: types, Status: &active}, 1)
	return len(us) > 0, err
}

// institutionCache adapts the tenant resolver → institution.TenantCache. Only the Postgres
// resolver caches; any other resolver has nothing to forget.
type institutionCache struct{ r tenancy.Resolver }

func (c institutionCache) Forget(id uuid.UUID) {
	if f, ok := c.r.(interface{ Forget(uuid.UUID) }); ok {
		f.Forget(id)
	}
}

// orgunitCourses adapts course.Service → orgunit.CourseCounter.
type orgunitCourses struct{ a *App }

func (c orgunitCourses) ActiveCourses(ctx context.Context, department uuid.UUID) (int, error) {
	return c.a.course.CountActiveInDepartment(ctx, department)
}

// orgunitProgrammes adapts programme.Service → orgunit.ProgrammeCounter.
type orgunitProgrammes struct{ a *App }

func (c orgunitProgrammes) OpenProgrammes(ctx context.Context, department uuid.UUID) (int, error) {
	return c.a.programme.CountOpenInDepartment(ctx, department)
}

// institutionStudents adapts student.Directory → institution.Students (the matricule format
// locks once students exist). Lazy: students are built after institution.
type institutionStudents struct{ a *App }

func (s institutionStudents) AnyStudents(ctx context.Context) (bool, error) {
	return s.a.students.AnyStudents(ctx)
}

// programmeStudents adapts student.Directory → programme.Students.
type programmeStudents struct{ a *App }

func (s programmeStudents) CurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error) {
	return s.a.students.CurrentInProgramme(ctx, programmeID)
}

// rolesUnits adapts orgunit.Service → roles.Units: faculties and schools carry faculty
// roles, departments carry department roles.
type rolesUnits struct{ a *App }

func (u rolesUnits) ActiveUnitScope(ctx context.Context, id uuid.UUID) (roles.Scope, bool, error) {
	t, ok, err := u.a.orgunit.UnitKind(ctx, id)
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

// staffRoles adapts roles.Service → staff.Roles.
type staffRoles struct{ a *App }

func (r staffRoles) EndAllFor(ctx context.Context, userID uuid.UUID, reason string) (int, error) {
	return r.a.roles.EndAllFor(ctx, userID, reason)
}

// calendarFaculties adapts orgunit.Service → calendar.Faculties (Dean overrides).
type calendarFaculties struct{ a *App }

func (f calendarFaculties) IsActiveFaculty(ctx context.Context, id uuid.UUID) (bool, error) {
	t, ok, err := f.a.orgunit.UnitKind(ctx, id)
	return ok && (t == orgunit.TypeFaculty || t == orgunit.TypeSchool), err
}

// campusUnits adapts orgunit.Service → campus.Units.
type campusUnits struct{ a *App }

func (u campusUnits) IsActiveUnit(ctx context.Context, id uuid.UUID) (bool, error) {
	_, ok, err := u.a.orgunit.UnitKind(ctx, id)
	return ok, err
}

// ---------- GET /v1/me ----------

// meRoles adapts roles.Store → me.Roles. Reading one's own roles needs no permission, so it
// goes to the store, not the service.
type meRoles struct{}

func (meRoles) ActiveFor(ctx context.Context, userID uuid.UUID, at time.Time) ([]me.Role, error) {
	items, err := roles.NewStore().List(ctx, roles.Filter{UserID: &userID, State: "active"}, at, 200)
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

// meUnits adapts orgunit.Store → me.Units.
type meUnits struct{}

func (meUnits) Units(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]me.Unit, error) {
	out := make(map[uuid.UUID]me.Unit, len(ids))
	st := orgunit.NewStore()
	for _, id := range ids {
		if _, seen := out[id]; seen {
			continue
		}
		u, err := st.Get(ctx, id)
		if errors.Is(err, orgunit.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = me.Unit{ID: u.ID, Type: string(u.Type), Code: u.Code, NameEN: u.NameEN, NameFR: u.NameFR}
	}
	return out, nil
}

// meStaff adapts staff.Store → me.StaffRecords.
type meStaff struct{}

func (meStaff) ForUser(ctx context.Context, userID uuid.UUID) (*me.Staff, error) {
	m, err := staff.NewStore().Get(ctx, userID)
	if errors.Is(err, staff.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &me.Staff{StaffNumber: m.StaffNumber, Contract: string(m.Contract), Email: m.Email}, nil
}

// meStudents adapts student.Store → me.Students.
type meStudents struct{}

func (meStudents) ForPerson(ctx context.Context, personID uuid.UUID) (*me.Student, error) {
	st := student.NewStore()
	id, err := st.IDByPerson(ctx, personID)
	if errors.Is(err, student.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s, err := st.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &me.Student{ID: s.ID, Matricule: s.Matricule, Status: string(s.Status), Level: s.Level,
		ProgrammeID: s.ProgrammeID, FacultyID: s.FacultyID}, nil
}

// meModules: core modules plus those the tenant has switched on (from the resolver).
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
