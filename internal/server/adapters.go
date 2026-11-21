package server

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/me"
	"unisys/internal/foundation/module"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/tenancy"
)

// Tiny adapters where a consumer's port ≠ the provider's method shape.
// Ports are defined by the consumer; the provider offers plain methods on its Directory
// (read-only, no access checks, called inside the caller's Tx). Adapters go to Directories,
// never to another module's Service or Store; the one exception is staffRoles, the single
// cross-module write. (*student.Directory satisfies fee.StudentDirectory directly, so it needs none.)

// feeHolds adapts hold.Directory → fee.HoldReader.
type feeHolds struct{ s *hold.Directory }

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

// feeCalendar adapts calendar.Directory → fee.CalendarReader.
type feeCalendar struct{ c *calendar.Directory }

func (a feeCalendar) CurrentYear(ctx context.Context) (fee.AcademicYear, error) {
	y, err := a.c.CurrentYear(ctx)
	return fee.AcademicYear{ID: y.ID, Code: y.Code}, err
}
func (a feeCalendar) Today(ctx context.Context) time.Time { return a.c.Today(ctx) }

// studentCalendar adapts calendar.Directory → student.Calendar.
type studentCalendar struct{ c *calendar.Directory }

func (a studentCalendar) CurrentYearID(ctx context.Context) (uuid.UUID, error) {
	y, err := a.c.CurrentYear(ctx)
	return y.ID, err
}

// courseUsage adapts curriculum.Directory → course.UsageChecker: a course is in use once an
// approved curriculum version lists it (BR-FND-013, BR-FND-015).
type courseUsage struct{ a *App }

func (u courseUsage) InUse(ctx context.Context, courseID uuid.UUID) (bool, error) {
	return u.a.curriculaDir.CourseInApproved(ctx, courseID)
}

// curriculumProgrammes adapts programme.Directory → curriculum.Programmes.
type curriculumProgrammes struct{ a *App }

func (c curriculumProgrammes) Programme(ctx context.Context, id uuid.UUID) (curriculum.Programme, error) {
	p, err := c.a.programmeDir.Get(ctx, id)
	if errors.Is(err, programme.ErrNotFound) {
		return curriculum.Programme{}, curriculum.ErrUnknownProgramme
	}
	if err != nil {
		return curriculum.Programme{}, err
	}
	out := curriculum.Programme{ID: p.ID, DepartmentID: p.DepartmentID, Code: p.Code, Status: string(p.Status),
		Levels: p.Levels, TotalCredits: p.TotalCredits, MinSemesterCredits: p.MinSemesterCredits,
		MaxSemesterCredits: p.MaxSemesterCredits}
	for _, o := range p.Options {
		out.Options = append(out.Options, curriculum.Option{Code: o.Code, FromLevel: o.FromLevel})
	}
	return out, nil
}

// curriculumCourses adapts course.Directory → curriculum.Courses.
type curriculumCourses struct{ a *App }

func (c curriculumCourses) Courses(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]curriculum.Course, error) {
	cs, err := c.a.courseDir.ByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]curriculum.Course, len(cs))
	for _, x := range cs {
		out[x.ID] = curriculum.Course{ID: x.ID, Code: x.Code, Credits: x.Credits, Active: x.Status == course.StatusActive}
	}
	return out, nil
}

// curriculumCalendar adapts calendar.Directory → curriculum.Calendar: the intake year is the
// start year of the academic year covering today, or this calendar year when none does.
type curriculumCalendar struct{ a *App }

func (c curriculumCalendar) IntakeYear(ctx context.Context) (int, error) {
	y, err := c.a.calendarDir.CurrentYear(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return c.a.calendarDir.Today(ctx).Year(), nil
	}
	if err != nil {
		return 0, err
	}
	return y.StartsOn.Year(), nil
}

// courseDepartments adapts orgunit.Directory → course.Departments.
type courseDepartments struct{ a *App }

func (d courseDepartments) IsActiveDepartment(ctx context.Context, id uuid.UUID) (bool, error) {
	return d.a.orgunitDir.IsActiveDepartment(ctx, id)
}

func (d courseDepartments) ActiveDepartmentsByCode(ctx context.Context, codes []string) (map[string]uuid.UUID, error) {
	return d.a.orgunitDir.ActiveDepartmentsByCode(ctx, codes)
}

// institutionStructure answers institution.Structure (the go-live checks) from orgunit's
// store, because orgunit.Service's list methods open their own transaction and these run
// inside the go-live one. TODO: an orgunit.Service method usable inside a Tx (like
// IsActiveDepartment) would let this go through the service instead.
type institutionStructure struct{ a *App }

func (s institutionStructure) HasPublishedYear(ctx context.Context) (bool, error) {
	return s.a.calendarDir.HasPublishedYear(ctx)
}

func (s institutionStructure) HasActiveFaculty(ctx context.Context) (bool, error) {
	return s.a.orgunitDir.AnyActive(ctx, orgunit.TypeFaculty, orgunit.TypeSchool)
}

func (s institutionStructure) HasActiveDepartment(ctx context.Context) (bool, error) {
	return s.a.orgunitDir.AnyActive(ctx, orgunit.TypeDepartment)
}

// institutionCache adapts the tenant resolver → institution.TenantCache. Only the Postgres
// resolver caches; any other resolver has nothing to forget.
type institutionCache struct{ r tenancy.Resolver }

func (c institutionCache) Forget(id uuid.UUID) {
	if f, ok := c.r.(interface{ Forget(uuid.UUID) }); ok {
		f.Forget(id)
	}
}

// orgunitCourses adapts course.Directory → orgunit.CourseCounter.
type orgunitCourses struct{ a *App }

func (c orgunitCourses) ActiveCourses(ctx context.Context, department uuid.UUID) (int, error) {
	return c.a.courseDir.CountActiveInDepartment(ctx, department)
}

func (c orgunitCourses) ActiveByDepartment(ctx context.Context) (map[uuid.UUID]int, error) {
	return c.a.courseDir.CountActiveByDepartment(ctx)
}

// orgunitProgrammes adapts programme.Directory → orgunit.ProgrammeCounter.
type orgunitProgrammes struct{ a *App }

func (c orgunitProgrammes) OpenProgrammes(ctx context.Context, department uuid.UUID) (int, error) {
	return c.a.programmeDir.CountOpenInDepartment(ctx, department)
}

func (c orgunitProgrammes) OpenByDepartment(ctx context.Context) (map[uuid.UUID]int, error) {
	return c.a.programmeDir.CountOpenByDepartment(ctx)
}

func (c orgunitProgrammes) IDsInDepartment(ctx context.Context, department uuid.UUID) ([]uuid.UUID, error) {
	return c.a.programmeDir.IDsInDepartment(ctx, department)
}

// orgunitStudents adapts student.Directory → orgunit.StudentCounter. Lazy: students are built after orgunit.
type orgunitStudents struct{ a *App }

func (s orgunitStudents) CurrentByFaculty(ctx context.Context) (map[uuid.UUID]int, error) {
	return s.a.studentDir.CurrentByFaculty(ctx)
}

func (s orgunitStudents) InProgrammes(ctx context.Context, programmes []uuid.UUID) (int, error) {
	return s.a.studentDir.InProgrammes(ctx, programmes)
}

// orgunitHeads adapts roles.Directory → orgunit.Heads: who is Dean or head of each unit.
type orgunitHeads struct{ a *App }

func (h orgunitHeads) Current(ctx context.Context) (map[uuid.UUID]orgunit.Head, error) {
	return headsOf(h.a.rolesDir.CurrentHeads(ctx))
}

func (h orgunitHeads) Pending(ctx context.Context) (map[uuid.UUID]orgunit.Head, error) {
	return headsOf(h.a.rolesDir.PendingHeads(ctx))
}

func headsOf(in map[uuid.UUID]roles.Head, err error) (map[uuid.UUID]orgunit.Head, error) {
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]orgunit.Head, len(in))
	for unit, h := range in {
		out[unit] = orgunit.Head{UserID: h.UserID, Name: h.Name, From: h.From, To: h.To, AppointmentID: h.AppointmentID}
	}
	return out, nil
}

// institutionStudents adapts student.Directory → institution.Students (the matricule format
// locks once students exist). Lazy: students are built after institution.
type institutionStudents struct{ a *App }

func (s institutionStudents) AnyStudents(ctx context.Context) (bool, error) {
	return s.a.studentDir.AnyStudents(ctx)
}

// programmeStudents adapts student.Directory → programme.Students.
type programmeStudents struct{ a *App }

func (s programmeStudents) CurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error) {
	return s.a.studentDir.CurrentInProgramme(ctx, programmeID)
}

// rolesUnits adapts orgunit.Directory → roles.Units: faculties and schools carry faculty
// roles, departments carry department roles.
type rolesUnits struct{ a *App }

func (u rolesUnits) ActiveUnitScope(ctx context.Context, id uuid.UUID) (roles.Scope, bool, error) {
	t, ok, err := u.a.orgunitDir.UnitKind(ctx, id)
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

// staffRoles adapts roles.Service → staff.Roles. The one cross-module write: deactivating a
// staff account ends their roles in the same transaction, after staff checked staff.manage.
type staffRoles struct{ a *App }

func (r staffRoles) EndAllFor(ctx context.Context, userID uuid.UUID, reason string) (int, error) {
	return r.a.roles.EndAllFor(ctx, userID, reason)
}

// calendarFaculties adapts orgunit.Directory → calendar.Faculties (Dean overrides).
type calendarFaculties struct{ a *App }

func (f calendarFaculties) IsActiveFaculty(ctx context.Context, id uuid.UUID) (bool, error) {
	t, ok, err := f.a.orgunitDir.UnitKind(ctx, id)
	return ok && (t == orgunit.TypeFaculty || t == orgunit.TypeSchool), err
}

// campusUnits adapts orgunit.Directory → campus.Units.
type campusUnits struct{ a *App }

func (u campusUnits) IsActiveUnit(ctx context.Context, id uuid.UUID) (bool, error) {
	_, ok, err := u.a.orgunitDir.UnitKind(ctx, id)
	return ok, err
}

// ---------- GET /v1/me ----------

// meRoles adapts roles.Directory → me.Roles. Reading one's own roles needs no permission.
type meRoles struct{ a *App }

func (m meRoles) ActiveFor(ctx context.Context, userID uuid.UUID, at time.Time) ([]me.Role, error) {
	items, err := m.a.rolesDir.ActiveFor(ctx, userID, at)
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

// meUnits adapts orgunit.Directory → me.Units.
type meUnits struct{ a *App }

func (m meUnits) Units(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]me.Unit, error) {
	units, err := m.a.orgunitDir.Units(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]me.Unit, len(units))
	for id, u := range units {
		out[id] = me.Unit{ID: u.ID, Type: string(u.Type), Code: u.Code, NameEN: u.NameEN, NameFR: u.NameFR}
	}
	return out, nil
}

// meStaff adapts staff.Directory → me.StaffRecords.
type meStaff struct{ a *App }

func (m meStaff) ForUser(ctx context.Context, userID uuid.UUID) (*me.Staff, error) {
	s, err := m.a.staffDir.ForUser(ctx, userID)
	if s == nil || err != nil {
		return nil, err
	}
	return &me.Staff{StaffNumber: s.StaffNumber, Contract: string(s.Contract), Email: s.Email}, nil
}

// meStudents adapts student.Directory → me.Students.
type meStudents struct{ a *App }

func (m meStudents) ForPerson(ctx context.Context, personID uuid.UUID) (*me.Student, error) {
	s, err := m.a.studentDir.ForPerson(ctx, personID)
	if s == nil || err != nil {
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
