package adapter

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/course"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/programme"
)

// CurriculumProgrammes adapts programme.Directory → curriculum.Programmes.
func CurriculumProgrammes(d *programme.Directory) curriculum.Programmes {
	return curriculumProgrammes{d}
}

type curriculumProgrammes struct{ d *programme.Directory }

func (c curriculumProgrammes) Programme(ctx context.Context, id uuid.UUID) (curriculum.Programme, error) {
	p, err := c.d.Get(ctx, id)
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

// CurriculumCourses adapts course.Directory → curriculum.Courses.
func CurriculumCourses(d *course.Directory) curriculum.Courses { return curriculumCourses{d} }

type curriculumCourses struct{ d *course.Directory }

func (c curriculumCourses) Courses(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]curriculum.Course, error) {
	cs, err := c.d.ByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]curriculum.Course, len(cs))
	for _, x := range cs {
		out[x.ID] = curriculum.Course{ID: x.ID, Code: x.Code, Credits: x.Credits, Active: x.Status == course.StatusActive}
	}
	return out, nil
}

// CurriculumCalendar adapts calendar.Directory → curriculum.Calendar: the intake year is the
// start year of the academic year covering today, or this calendar year when none does.
func CurriculumCalendar(d *calendar.Directory) curriculum.Calendar { return curriculumCalendar{d} }

type curriculumCalendar struct{ d *calendar.Directory }

func (c curriculumCalendar) IntakeYear(ctx context.Context) (int, error) {
	y, err := c.d.CurrentYear(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return c.d.Today(ctx).Year(), nil
	}
	if err != nil {
		return 0, err
	}
	return y.StartsOn.Year(), nil
}
