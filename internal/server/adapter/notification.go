package adapter

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"unisys/internal/comms/notification"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/student"
)

// NotificationStudents adapts student, programme and orgunit directories → notification.Students.
func NotificationStudents(s *student.Directory, p *programme.Directory, o *orgunit.Directory) notification.Students {
	return notificationStudents{s, p, o}
}

type notificationStudents struct {
	s *student.Directory
	p *programme.Directory
	o *orgunit.Directory
}

func (a notificationStudents) PersonOf(ctx context.Context, studentID uuid.UUID) (uuid.UUID, error) {
	b, err := a.s.Basic(ctx, studentID)
	if errors.Is(err, student.ErrNotFound) {
		return uuid.Nil, nil // nobody to tell
	}
	return b.PersonID, err
}

func (a notificationStudents) PlacementOf(ctx context.Context, personID uuid.UUID) (*notification.Placement, error) {
	st, err := a.s.ForPerson(ctx, personID)
	if err != nil || st == nil {
		return nil, err
	}
	p, err := a.p.Get(ctx, st.ProgrammeID)
	if errors.Is(err, programme.ErrNotFound) {
		return &notification.Placement{FacultyID: st.FacultyID, ProgrammeID: st.ProgrammeID, Level: st.Level}, nil
	}
	if err != nil {
		return nil, err
	}
	return &notification.Placement{FacultyID: st.FacultyID, DepartmentID: p.DepartmentID, ProgrammeID: st.ProgrammeID, Level: st.Level}, nil
}

// Reach sums this year's enrolled active students over the programmes and levels an audience
// covers.
func (a notificationStudents) Reach(ctx context.Context, aud notification.Audience) (int, error) {
	counts, err := a.s.EnrolledCounts(ctx)
	if errors.Is(err, calendar.ErrNoCurrentYear) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	ps, err := a.p.Active(ctx)
	if err != nil {
		return 0, err
	}
	departments := make([]uuid.UUID, 0, len(ps))
	for _, p := range ps {
		departments = append(departments, p.DepartmentID)
	}
	units, err := a.o.Units(ctx, departments)
	if err != nil {
		return 0, err
	}
	place := map[uuid.UUID]notification.Placement{}
	for _, p := range ps {
		pl := notification.Placement{DepartmentID: p.DepartmentID, ProgrammeID: p.ID}
		if u, ok := units[p.DepartmentID]; ok && u.ParentID != nil {
			pl.FacultyID = *u.ParentID
		}
		place[p.ID] = pl
	}
	n := 0
	for k, c := range counts {
		pl, ok := place[k.ProgrammeID]
		if !ok {
			continue
		}
		pl.Level = k.Level
		if aud.Reaches(pl) {
			n += c
		}
	}
	return n, nil
}

// NotificationUnits adapts orgunit and programme directories → notification.Units.
func NotificationUnits(o *orgunit.Directory, p *programme.Directory) notification.Units {
	return notificationUnits{o, p}
}

type notificationUnits struct {
	o *orgunit.Directory
	p *programme.Directory
}

func (a notificationUnits) OrgUnitOf(ctx context.Context, aud notification.Audience) (uuid.UUID, error) {
	switch aud.Type {
	case notification.AudienceProgramme:
		p, err := a.p.Get(ctx, *aud.ID)
		if errors.Is(err, programme.ErrNotFound) {
			return uuid.Nil, notification.ErrUnknownAudience
		}
		return p.DepartmentID, err
	case notification.AudienceFaculty, notification.AudienceDepartment:
		kind, ok, err := a.o.UnitKind(ctx, *aud.ID)
		if err != nil {
			return uuid.Nil, err
		}
		faculty := kind == orgunit.TypeFaculty || kind == orgunit.TypeSchool
		if !ok || (aud.Type == notification.AudienceFaculty) != faculty || (aud.Type == notification.AudienceDepartment && kind != orgunit.TypeDepartment) {
			return uuid.Nil, notification.ErrUnknownAudience
		}
		return *aud.ID, nil
	}
	return uuid.Nil, notification.ErrUnknownAudience
}

// NotificationPeople names senders from their staff record (empty when they have none).
func NotificationPeople(s *staff.Directory) notification.People { return notificationPeople{s} }

type notificationPeople struct{ s *staff.Directory }

func (a notificationPeople) Name(ctx context.Context, personID uuid.UUID) (string, error) {
	names, err := a.s.Names(ctx, []uuid.UUID{personID})
	return names[personID], err
}
