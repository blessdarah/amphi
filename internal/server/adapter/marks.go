package adapter

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"unisys/internal/assessment/marks"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/rules"
	"unisys/internal/lifecycle/registration"
)

// MarksOfferings adapts registration.Directory → marks.Offerings.
func MarksOfferings(d *registration.Directory) marks.Offerings { return marksOfferings{d} }

type marksOfferings struct{ d *registration.Directory }

func toMarksOffering(o registration.Offering) marks.Offering {
	return marks.Offering{
		ID:           o.ID,
		SemesterID:   o.SemesterID,
		CourseID:     o.CourseID,
		DepartmentID: o.DepartmentID,
		CourseCode:   o.CourseCode,
		Group:        o.Group,
		TitleEN:      o.TitleEN,
		TitleFR:      o.TitleFR,
		Credits:      o.Credits,
		Lecturers:    o.Lecturers,
		Approved:     o.Status == registration.OfferingApproved,
	}
}

func (m marksOfferings) Offering(ctx context.Context, id uuid.UUID) (marks.Offering, error) {
	o, err := m.d.Offering(ctx, id)
	if errors.Is(err, registration.ErrOfferingNotFound) {
		return marks.Offering{}, marks.ErrUnknownOffering
	}
	if err != nil {
		return marks.Offering{}, err
	}
	return toMarksOffering(o), nil
}

func (m marksOfferings) ClassList(ctx context.Context, offering uuid.UUID) ([]marks.Student, error) {
	rows, err := m.d.ClassList(ctx, offering)
	if err != nil {
		return nil, err
	}
	out := make([]marks.Student, 0, len(rows))
	for _, r := range rows {
		out = append(out, marks.Student{ID: r.ID, Matricule: r.Matricule, Name: r.Name})
	}
	return out, nil
}

func (m marksOfferings) Approved(ctx context.Context, semester uuid.UUID) ([]marks.Offering, error) {
	os, err := m.d.Approved(ctx, semester, nil)
	return toMarksOfferings(os, err)
}

func (m marksOfferings) Taught(ctx context.Context, semester, person uuid.UUID) ([]marks.Offering, error) {
	os, err := m.d.Taught(ctx, semester, person)
	return toMarksOfferings(os, err)
}

func toMarksOfferings(os []registration.Offering, err error) ([]marks.Offering, error) {
	if err != nil {
		return nil, err
	}
	out := make([]marks.Offering, 0, len(os))
	for _, o := range os {
		out = append(out, toMarksOffering(o))
	}
	return out, nil
}

// MarksCourses adapts course.Directory → marks.Courses: the course's CA / exam weighting
// (30 / 70 when the course has none).
func MarksCourses(d *course.Directory) marks.Courses { return marksCourses{d} }

type marksCourses struct{ d *course.Directory }

func (m marksCourses) Weighting(ctx context.Context, id uuid.UUID) (int, int, error) {
	cs, err := m.d.ByIDs(ctx, []uuid.UUID{id})
	if err != nil {
		return 0, 0, err
	}
	if len(cs) == 0 || cs[0].Weighting.CA+cs[0].Weighting.Exam != 100 {
		return 30, 70, nil
	}
	return cs[0].Weighting.CA, cs[0].Weighting.Exam, nil
}

// MarksUnits adapts orgunit.Directory → marks.Units.
func MarksUnits(d *orgunit.Directory) marks.Units { return marksUnits{d} }

type marksUnits struct{ d *orgunit.Directory }

func (m marksUnits) FacultyOf(ctx context.Context, department uuid.UUID) (uuid.UUID, error) {
	us, err := m.d.Units(ctx, []uuid.UUID{department})
	if err != nil {
		return uuid.Nil, err
	}
	u, ok := us[department]
	if !ok || u.ParentID == nil {
		return department, nil // a school with no departments marks under itself
	}
	return *u.ParentID, nil
}

// MarksHeads adapts roles.Directory → marks.Heads: who heads a department today.
func MarksHeads(d *roles.Directory) marks.Heads { return marksHeads{d} }

type marksHeads struct{ d *roles.Directory }

func (m marksHeads) HeadOf(ctx context.Context, unit uuid.UUID) (*uuid.UUID, error) {
	heads, err := m.d.CurrentHeads(ctx)
	if err != nil {
		return nil, err
	}
	h, ok := heads[unit]
	if !ok {
		return nil, nil
	}
	return &h.UserID, nil
}

// MarksGrading adapts rules.Directory and calendar.Directory → marks.Grading: totals are graded
// by the academic rules in force for the faculty in the semester's academic year (A-08).
func MarksGrading(r *rules.Directory, cal *calendar.Directory) marks.Grading {
	return marksGrading{r, cal}
}

type marksGrading struct {
	r   *rules.Directory
	cal *calendar.Directory
}

func (m marksGrading) Grader(ctx context.Context, faculty, semester uuid.UUID) (func(marks.Tenths) (marks.Grade, bool), bool, error) {
	y, err := m.cal.YearOfSemester(ctx, semester)
	if errors.Is(err, calendar.ErrYearNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	in, ok, err := m.r.InForce(ctx, &faculty, y.StartsOn.Year())
	if err != nil || !ok {
		return nil, false, err
	}
	return func(total marks.Tenths) (marks.Grade, bool) {
		res := in.Grade(total.Float())
		if res.Grade == nil {
			return marks.Grade{}, false
		}
		return marks.Grade{
			Letter:  res.Grade.Letter,
			Point:   res.Grade.Point,
			Outcome: string(res.Outcome),
		}, true
	}, true, nil
}
