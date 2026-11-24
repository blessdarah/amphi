package adapter

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/registration"
	"unisys/internal/lifecycle/student"
)

// RegistrationStudents adapts student.Directory → registration.Students.
func RegistrationStudents(d *student.Directory) registration.Students { return registrationStudents{d} }

type registrationStudents struct{ d *student.Directory }

func (a registrationStudents) ForPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	id, err := a.d.CurrentFor(ctx, personID)
	if errors.Is(err, student.ErrNotFound) {
		return uuid.Nil, registration.ErrNotStudent
	}
	return id, err
}

func (a registrationStudents) Basic(ctx context.Context, id uuid.UUID) (registration.Student, error) {
	s, err := a.d.Basic(ctx, id)
	if err != nil {
		return registration.Student{}, err
	}
	return registration.Student{ID: s.ID, PersonID: s.PersonID, ProgrammeID: s.ProgrammeID, CurriculumVersionID: s.CurriculumVersionID,
		FacultyID: s.FacultyID, Level: s.Level, Active: s.Status == student.StatusActive}, nil
}

func (a registrationStudents) EnrolledCounts(ctx context.Context) (map[registration.ProgrammeLevel]int, error) {
	m, err := a.d.EnrolledCounts(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return map[registration.ProgrammeLevel]int{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[registration.ProgrammeLevel]int, len(m))
	for k, n := range m {
		out[registration.ProgrammeLevel{ProgrammeID: k.ProgrammeID, Level: k.Level}] = n
	}
	return out, nil
}

func (a registrationStudents) Enrolled(ctx context.Context, programme uuid.UUID, level *int) ([]registration.StudentRow, error) {
	rows, err := a.d.EnrolledIn(ctx, programme, level)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return []registration.StudentRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]registration.StudentRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, studentRow(r))
	}
	return out, nil
}

func (a registrationStudents) EnrolledPage(ctx context.Context, q registration.EnrolledQuery) ([]registration.StudentRow, error) {
	rows, err := a.d.EnrolledPage(ctx, student.EnrolledQuery(q))
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return []registration.StudentRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]registration.StudentRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, studentRow(r))
	}
	return out, nil
}

func (a registrationStudents) EnrolledTally(ctx context.Context, q registration.EnrolledQuery, started []uuid.UUID) ([]registration.EnrolledCount, error) {
	rows, err := a.d.EnrolledTally(ctx, student.EnrolledQuery(q), started)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]registration.EnrolledCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, registration.EnrolledCount(r))
	}
	return out, nil
}

func (a registrationStudents) Rows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]registration.StudentRow, error) {
	rows, err := a.d.Rows(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]registration.StudentRow, len(rows))
	for _, r := range rows {
		out[r.ID] = studentRow(r)
	}
	return out, nil
}

func studentRow(r student.Row) registration.StudentRow {
	return registration.StudentRow{ID: r.ID, Matricule: r.Matricule, Name: r.Name, ProgrammeID: r.ProgrammeID, Level: r.Level}
}

// RegistrationCalendar adapts calendar.Directory → registration.Calendar: the current year's
// semesters with their registration and add/drop windows as a faculty sees them.
func RegistrationCalendar(d *calendar.Directory) registration.Calendar {
	return registrationCalendar{d}
}

type registrationCalendar struct{ d *calendar.Directory }

func (a registrationCalendar) Today(ctx context.Context) time.Time { return a.d.Today(ctx) }

func (a registrationCalendar) Semesters(ctx context.Context, faculty uuid.UUID) ([]registration.Semester, error) {
	y, err := a.d.CurrentCalendar(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return semestersOf(y, &faculty), nil
}

func (a registrationCalendar) Semester(ctx context.Context, id uuid.UUID) (registration.Semester, error) {
	y, err := a.d.CurrentCalendar(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return registration.Semester{}, registration.ErrSemesterNotFound
	}
	if err != nil {
		return registration.Semester{}, err
	}
	for _, s := range semestersOf(y, nil) {
		if s.ID == id {
			return s, nil
		}
	}
	return registration.Semester{}, registration.ErrSemesterNotFound
}

// semestersOf: a faculty's own window replaces the institution's of the same type (BR-FND-005).
func semestersOf(y calendar.Year, faculty *uuid.UUID) []registration.Semester {
	out := make([]registration.Semester, 0, len(y.Semesters))
	for _, s := range y.Semesters {
		sem := registration.Semester{ID: s.ID, YearID: y.ID, YearCode: y.Code, Number: s.Number, NameEN: s.NameEN, NameFR: s.NameFR,
			StartsOn: s.StartsOn, EndsOn: s.EndsOn}
		sem.Registration = windowOf(y, s.ID, calendar.WindowCourseRegistration, faculty)
		sem.AddDrop = windowOf(y, s.ID, calendar.WindowAddDrop, faculty)
		out = append(out, sem)
	}
	return out
}

func windowOf(y calendar.Year, semester uuid.UUID, t calendar.WindowType, faculty *uuid.UUID) *registration.Period {
	var own, inst *registration.Period
	for _, w := range y.Windows {
		if w.SemesterID != semester || w.Type != t {
			continue
		}
		p := &registration.Period{StartsOn: w.StartsOn, EndsOn: w.EndsOn}
		switch {
		case w.FacultyID == nil:
			inst = p
		case faculty != nil && *w.FacultyID == *faculty:
			own = p
		}
	}
	if own != nil {
		return own
	}
	return inst
}

// RegistrationCurricula adapts curriculum.Directory → registration.Curricula.
func RegistrationCurricula(d *curriculum.Directory) registration.Curricula {
	return registrationCurricula{d}
}

type registrationCurricula struct{ d *curriculum.Directory }

func (a registrationCurricula) Entries(ctx context.Context, version uuid.UUID, level, semester int) ([]registration.CurriculumEntry, error) {
	es, err := a.d.Entries(ctx, version, level, semester)
	if errors.Is(err, curriculum.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]registration.CurriculumEntry, 0, len(es))
	for _, e := range es {
		out = append(out, registration.CurriculumEntry{CourseID: e.CourseID, Core: e.Kind == curriculum.KindCore})
	}
	return out, nil
}

func (a registrationCurricula) CoursesInSemester(ctx context.Context, semester int) ([]uuid.UUID, error) {
	return a.d.CoursesInSemester(ctx, semester)
}

// RegistrationProgrammes adapts programme.Directory and orgunit.Directory → registration.Programmes.
func RegistrationProgrammes(p *programme.Directory, o *orgunit.Directory) registration.Programmes {
	return registrationProgrammes{p, o}
}

type registrationProgrammes struct {
	p *programme.Directory
	o *orgunit.Directory
}

func (a registrationProgrammes) Get(ctx context.Context, id uuid.UUID) (registration.Programme, error) {
	p, err := a.p.Get(ctx, id)
	if err != nil {
		return registration.Programme{}, err
	}
	out, err := a.withFaculties(ctx, []programme.Programme{p})
	if err != nil {
		return registration.Programme{}, err
	}
	return out[0], nil
}

func (a registrationProgrammes) Active(ctx context.Context) ([]registration.Programme, error) {
	ps, err := a.p.Active(ctx)
	if err != nil {
		return nil, err
	}
	return a.withFaculties(ctx, ps)
}

func (a registrationProgrammes) withFaculties(ctx context.Context, ps []programme.Programme) ([]registration.Programme, error) {
	departments := make([]uuid.UUID, 0, len(ps))
	for _, p := range ps {
		departments = append(departments, p.DepartmentID)
	}
	units, err := a.o.Units(ctx, departments)
	if err != nil {
		return nil, err
	}
	out := make([]registration.Programme, 0, len(ps))
	for _, p := range ps {
		r := registration.Programme{ID: p.ID, Code: p.Code, DepartmentID: p.DepartmentID, Levels: p.Levels,
			MinCredits: p.MinSemesterCredits, MaxCredits: p.MaxSemesterCredits}
		if u, ok := units[p.DepartmentID]; ok && u.ParentID != nil {
			r.FacultyID = *u.ParentID
		}
		out = append(out, r)
	}
	return out, nil
}

// RegistrationCourses adapts course.Directory → registration.Courses.
func RegistrationCourses(d *course.Directory) registration.Courses { return registrationCourses{d} }

type registrationCourses struct{ d *course.Directory }

func (a registrationCourses) ByIDs(ctx context.Context, ids []uuid.UUID) ([]registration.CourseInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	cs, err := a.d.ByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]registration.CourseInfo, 0, len(cs))
	for _, c := range cs {
		out = append(out, registration.CourseInfo{ID: c.ID, DepartmentID: c.DepartmentID, Code: c.Code, TitleEN: c.TitleEN,
			TitleFR: c.TitleFR, Credits: c.Credits, Active: c.Status == course.StatusActive})
	}
	return out, nil
}

// RegistrationStaff adapts staff.Directory → registration.Staff.
func RegistrationStaff(d *staff.Directory) registration.Staff { return registrationStaff{d} }

type registrationStaff struct{ d *staff.Directory }

func (a registrationStaff) Names(ctx context.Context, people []uuid.UUID) (map[uuid.UUID]string, error) {
	return a.d.Names(ctx, people)
}

func (a registrationStaff) Search(ctx context.Context, query string, limit int) ([]registration.Lecturer, error) {
	ms, err := a.d.Search(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]registration.Lecturer, 0, len(ms))
	for _, m := range ms {
		out = append(out, registration.Lecturer{PersonID: m.PersonID, Name: strings.TrimSpace(m.GivenNames + " " + m.FamilyName)})
	}
	return out, nil
}
