package adapter

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/curriculum"
	"unisys/internal/foundation/institution"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/student"
)

// StudentCalendar adapts calendar.Directory → student.Calendar.
func StudentCalendar(d *calendar.Directory) student.Calendar { return studentCalendar{d} }

type studentCalendar struct{ d *calendar.Directory }

func (a studentCalendar) CurrentYearID(ctx context.Context) (uuid.UUID, error) {
	y, err := a.d.CurrentYear(ctx)
	return y.ID, err
}

// StudentProgrammes adapts programme.Directory and orgunit.Directory → student.Programmes.
func StudentProgrammes(p *programme.Directory, o *orgunit.Directory) student.Programmes {
	return studentProgrammes{p, o}
}

type studentProgrammes struct {
	p *programme.Directory
	o *orgunit.Directory
}

func (a studentProgrammes) info(ctx context.Context, list []programme.Programme) ([]student.ProgrammeInfo, error) {
	departments := make([]uuid.UUID, 0, len(list))
	for _, p := range list {
		departments = append(departments, p.DepartmentID)
	}
	units, err := a.o.Units(ctx, departments)
	if err != nil {
		return nil, err
	}
	faculties := make([]uuid.UUID, 0, len(units))
	for _, u := range units {
		if u.ParentID != nil {
			faculties = append(faculties, *u.ParentID)
		}
	}
	parents, err := a.o.Units(ctx, faculties)
	if err != nil {
		return nil, err
	}
	out := make([]student.ProgrammeInfo, 0, len(list))
	for _, p := range list {
		d, ok := units[p.DepartmentID]
		if !ok || d.ParentID == nil {
			return nil, student.ErrUnknownProgramme
		}
		f, ok := parents[*d.ParentID]
		if !ok {
			return nil, student.ErrUnknownProgramme
		}
		out = append(out, student.ProgrammeInfo{ID: p.ID, DepartmentID: p.DepartmentID, FacultyID: f.ID, Code: p.Code, FacultyCode: f.Code,
			Levels: p.Levels, Active: p.Status == programme.StatusActive})
	}
	return out, nil
}

func (a studentProgrammes) Programme(ctx context.Context, id uuid.UUID) (student.ProgrammeInfo, error) {
	p, err := a.p.Get(ctx, id)
	if errors.Is(err, programme.ErrNotFound) {
		return student.ProgrammeInfo{}, student.ErrUnknownProgramme
	}
	if err != nil {
		return student.ProgrammeInfo{}, err
	}
	list, err := a.info(ctx, []programme.Programme{p})
	if err != nil {
		return student.ProgrammeInfo{}, err
	}
	return list[0], nil
}

func (a studentProgrammes) ActiveByCode(ctx context.Context) (map[string]student.ProgrammeInfo, error) {
	active, err := a.p.Active(ctx)
	if err != nil {
		return nil, err
	}
	list, err := a.info(ctx, active)
	if err != nil {
		return nil, err
	}
	out := make(map[string]student.ProgrammeInfo, len(list))
	for _, p := range list {
		out[strings.ToUpper(p.Code)] = p
	}
	return out, nil
}

// StudentCurricula adapts curriculum.Directory → student.Curricula.
func StudentCurricula(d *curriculum.Directory) student.Curricula { return studentCurricula{d} }

type studentCurricula struct{ d *curriculum.Directory }

func (a studentCurricula) ForIntake(ctx context.Context, programme uuid.UUID, year int) (uuid.UUID, error) {
	id, err := a.d.ForIntake(ctx, programme, year)
	if errors.Is(err, curriculum.ErrNotFound) {
		return uuid.Nil, student.ErrUnknownCurriculum
	}
	return id, err
}

func (a studentCurricula) IsApproved(ctx context.Context, programme, version uuid.UUID) (bool, error) {
	return a.d.IsApproved(ctx, programme, version)
}

// StudentInstitution reads the matricule format from the institution profile.
func StudentInstitution(s institution.Store) student.Institution { return studentInstitution{s} }

type studentInstitution struct{ s institution.Store }

func (a studentInstitution) MatriculeFormat(ctx context.Context) (string, error) {
	p, err := a.s.Profile(ctx)
	return p.MatriculeFormat, err
}

// StudentIdentity adapts the identity provider staff use → student.Identity.
func StudentIdentity(p staff.IdentityProvider) student.Identity { return studentIdentity{p} }

type studentIdentity struct{ p staff.IdentityProvider }

func (a studentIdentity) CreateLogin(ctx context.Context, realm string, l student.Login) (string, error) {
	subject, err := a.p.CreateLogin(ctx, realm, staff.Login{Username: l.Username, Email: l.Email, GivenNames: l.GivenNames,
		FamilyName: l.FamilyName, Locale: l.Locale})
	if errors.Is(err, staff.ErrLoginExists) {
		return "", student.ErrLoginTaken
	}
	return subject, err
}

func (a studentIdentity) SendInvite(ctx context.Context, realm, subject string, lifetime time.Duration) error {
	return a.p.SendInvite(ctx, realm, subject, lifetime)
}

func (a studentIdentity) DeleteLogin(ctx context.Context, realm, subject string) error {
	return a.p.DeleteLogin(ctx, realm, subject)
}
