package adapter

import (
	"context"

	"github.com/google/uuid"

	"unisys/internal/foundation/course"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
)

// OrgunitCourses adapts course.Directory → orgunit.CourseCounter.
func OrgunitCourses(d *course.Directory) orgunit.CourseCounter { return orgunitCourses{d} }

type orgunitCourses struct{ d *course.Directory }

func (c orgunitCourses) ActiveCourses(ctx context.Context, department uuid.UUID) (int, error) {
	return c.d.CountActiveInDepartment(ctx, department)
}

func (c orgunitCourses) ActiveByDepartment(ctx context.Context) (map[uuid.UUID]int, error) {
	return c.d.CountActiveByDepartment(ctx)
}

// OrgunitProgrammes adapts programme.Directory → orgunit.ProgrammeCounter.
func OrgunitProgrammes(d *programme.Directory) orgunit.ProgrammeCounter { return orgunitProgrammes{d} }

type orgunitProgrammes struct{ d *programme.Directory }

func (c orgunitProgrammes) OpenProgrammes(ctx context.Context, department uuid.UUID) (int, error) {
	return c.d.CountOpenInDepartment(ctx, department)
}

func (c orgunitProgrammes) OpenByDepartment(ctx context.Context) (map[uuid.UUID]int, error) {
	return c.d.CountOpenByDepartment(ctx)
}

func (c orgunitProgrammes) IDsInDepartment(ctx context.Context, department uuid.UUID) ([]uuid.UUID, error) {
	return c.d.IDsInDepartment(ctx, department)
}

// OrgunitHeads adapts roles.Directory → orgunit.Heads: who is Dean or head of each unit.
func OrgunitHeads(d *roles.Directory) orgunit.Heads { return orgunitHeads{d} }

type orgunitHeads struct{ d *roles.Directory }

func (h orgunitHeads) Current(ctx context.Context) (map[uuid.UUID]orgunit.Head, error) {
	return headsOf(h.d.CurrentHeads(ctx))
}

func (h orgunitHeads) Pending(ctx context.Context) (map[uuid.UUID]orgunit.Head, error) {
	return headsOf(h.d.PendingHeads(ctx))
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
