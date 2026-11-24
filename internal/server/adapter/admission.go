package adapter

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/orgunit"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/foundation/staff"
	"unisys/internal/lifecycle/admission"
)

// AdmissionProgrammes adapts programme.Directory and orgunit.Directory → admission.Programmes.
func AdmissionProgrammes(p *programme.Directory, o *orgunit.Directory) admission.Programmes {
	return admissionProgrammes{p, o}
}

type admissionProgrammes struct {
	p *programme.Directory
	o *orgunit.Directory
}

func (a admissionProgrammes) Programme(ctx context.Context, id uuid.UUID) (admission.ProgrammeInfo, error) {
	p, err := a.p.Get(ctx, id)
	if errors.Is(err, programme.ErrNotFound) {
		return admission.ProgrammeInfo{}, admission.ErrUnknownProgramme
	}
	if err != nil {
		return admission.ProgrammeInfo{}, err
	}
	units, err := a.o.Units(ctx, []uuid.UUID{p.DepartmentID})
	if err != nil {
		return admission.ProgrammeInfo{}, err
	}
	d, ok := units[p.DepartmentID]
	if !ok || d.ParentID == nil {
		return admission.ProgrammeInfo{}, admission.ErrUnknownProgramme
	}
	parents, err := a.o.Units(ctx, []uuid.UUID{*d.ParentID})
	if err != nil {
		return admission.ProgrammeInfo{}, err
	}
	f, ok := parents[*d.ParentID]
	if !ok {
		return admission.ProgrammeInfo{}, admission.ErrUnknownProgramme
	}
	return admission.ProgrammeInfo{ID: p.ID, DepartmentID: p.DepartmentID, FacultyID: f.ID, Code: p.Code, NameEN: p.NameEN, NameFR: p.NameFR,
		FacultyCode: f.Code, Active: p.Status == programme.StatusActive}, nil
}

// AdmissionCalendar adapts calendar.Directory → admission.Calendar.
func AdmissionCalendar(d *calendar.Directory) admission.Calendar { return admissionCalendar{d} }

type admissionCalendar struct{ d *calendar.Directory }

func (a admissionCalendar) Today(ctx context.Context) time.Time { return a.d.Today(ctx) }

func (a admissionCalendar) YearStart(ctx context.Context, id uuid.UUID) (int, error) {
	y, err := a.d.Year(ctx, id)
	if errors.Is(err, calendar.ErrYearNotFound) {
		return 0, admission.ErrUnknownYear
	}
	if err != nil {
		return 0, err
	}
	return y.StartsOn.Year(), nil
}

// AdmissionIdentity adapts the identity provider staff use → admission.Identity.
func AdmissionIdentity(p staff.IdentityProvider) admission.Identity { return admissionIdentity{p} }

type admissionIdentity struct{ p staff.IdentityProvider }

func (a admissionIdentity) CreateLogin(ctx context.Context, realm string, l admission.Login) (string, error) {
	subject, err := a.p.CreateLogin(ctx, realm, staff.Login{Username: l.Username, Email: l.Email, GivenNames: l.GivenNames,
		FamilyName: l.FamilyName, Locale: l.Locale})
	if errors.Is(err, staff.ErrLoginExists) {
		return "", admission.ErrLoginTaken
	}
	return subject, err
}

func (a admissionIdentity) SendInvite(ctx context.Context, realm, subject string, lifetime time.Duration) error {
	return a.p.SendInvite(ctx, realm, subject, lifetime)
}

func (a admissionIdentity) DeleteLogin(ctx context.Context, realm, subject string) error {
	return a.p.DeleteLogin(ctx, realm, subject)
}

// AdmissionDeans adapts roles.Directory → admission.Deans: whoever heads the faculty today.
func AdmissionDeans(r *roles.Directory) admission.Deans { return admissionDeans{r} }

type admissionDeans struct{ r *roles.Directory }

func (a admissionDeans) DeanOf(ctx context.Context, faculty uuid.UUID) (uuid.UUID, bool, error) {
	heads, err := a.r.CurrentHeads(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	h, ok := heads[faculty]
	return h.UserID, ok, nil
}
