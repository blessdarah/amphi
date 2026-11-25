package adapter

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/finance/hold"
	"unisys/internal/foundation/calendar"
	"unisys/internal/foundation/programme"
	"unisys/internal/foundation/roles"
	"unisys/internal/lifecycle/student"
)

// FeeHolds adapts hold.Directory → fee.HoldReader.
func FeeHolds(d *hold.Directory) fee.HoldReader { return feeHolds{d} }

type feeHolds struct{ d *hold.Directory }

func (a feeHolds) ListActive(ctx context.Context, studentID uuid.UUID) ([]fee.ActiveHold, error) {
	hs, err := a.d.ListActive(ctx, studentID)
	if err != nil {
		return nil, err
	}
	out := make([]fee.ActiveHold, 0, len(hs))
	for _, h := range hs {
		out = append(out, fee.ActiveHold{Kind: feeHoldKind(h), SourceType: h.SourceType, SourceRef: h.SourceRef, Since: h.PlacedAt})
	}
	return out, nil
}

// feeHoldKind is the S-06 hold kind (registration, documents or results: what the hold stops),
// from the second slice's blocks: a hold's kind is now where it comes from (finance/hold).
func feeHoldKind(h hold.Hold) string {
	switch {
	case h.Stops(hold.BlockRegistration):
		return "registration"
	case h.Stops(hold.BlockResults):
		return "results"
	default:
		return "documents"
	}
}

// FeeCalendar adapts calendar.Directory → fee.CalendarReader.
func FeeCalendar(d *calendar.Directory) fee.CalendarReader { return feeCalendar{d} }

type feeCalendar struct{ d *calendar.Directory }

func (a feeCalendar) CurrentYear(ctx context.Context) (fee.AcademicYear, error) {
	y, err := a.d.CurrentYear(ctx)
	return fee.AcademicYear{ID: y.ID, Code: y.Code}, err
}

func (a feeCalendar) Today(ctx context.Context) time.Time { return a.d.Today(ctx) }

func (a feeCalendar) Year(ctx context.Context, id uuid.UUID) (fee.StructureYear, error) {
	y, err := a.d.Year(ctx, id)
	if errors.Is(err, calendar.ErrYearNotFound) {
		return fee.StructureYear{}, fee.ErrUnknownYear
	}
	if err != nil {
		return fee.StructureYear{}, err
	}
	return fee.StructureYear{ID: y.ID, Code: y.Code, StartsOn: y.StartsOn, EndsOn: y.EndsOn}, nil
}

// FeeProgrammes adapts programme.Directory → fee.ProgrammeReader.
func FeeProgrammes(d *programme.Directory) fee.ProgrammeReader { return feeProgrammes{d} }

type feeProgrammes struct{ d *programme.Directory }

func (a feeProgrammes) Programme(ctx context.Context, id uuid.UUID) (fee.StructureProgramme, error) {
	p, err := a.d.Get(ctx, id)
	if errors.Is(err, programme.ErrNotFound) {
		return fee.StructureProgramme{}, fee.ErrUnknownProgramme
	}
	if err != nil {
		return fee.StructureProgramme{}, err
	}
	return feeProgramme(p), nil
}

func (a feeProgrammes) ActiveProgrammes(ctx context.Context) ([]fee.StructureProgramme, error) {
	ps, err := a.d.Active(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fee.StructureProgramme, 0, len(ps))
	for _, p := range ps {
		out = append(out, feeProgramme(p))
	}
	return out, nil
}

func feeProgramme(p programme.Programme) fee.StructureProgramme {
	return fee.StructureProgramme{ID: p.ID, DepartmentID: p.DepartmentID, Code: p.Code, NameEN: p.NameEN, NameFR: p.NameFR, Levels: p.Levels,
		Active: p.Status == programme.StatusActive}
}

// ---------- finance/fee, second slice ----------

// FeeStudents adapts student.Directory → fee.StudentDirectory.
func FeeStudents(d *student.Directory) fee.StudentDirectory { return feeStudents{d} }

type feeStudents struct{ d *student.Directory }

func (a feeStudents) CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	return a.d.CurrentFor(ctx, personID)
}

func (a feeStudents) Categories(ctx context.Context) ([]string, error) { return a.d.Categories(ctx) }

func (a feeStudents) Profile(ctx context.Context, id uuid.UUID) (fee.StudentProfile, error) {
	ps, err := a.d.Profiles(ctx, []uuid.UUID{id})
	if err != nil {
		return fee.StudentProfile{}, err
	}
	if len(ps) == 0 {
		return fee.StudentProfile{}, student.ErrNotFound
	}
	return feeProfile(ps[0]), nil
}

func (a feeStudents) Profiles(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]fee.StudentProfile, error) {
	ps, err := a.d.Profiles(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]fee.StudentProfile, len(ps))
	for _, p := range ps {
		out[p.ID] = feeProfile(p)
	}
	return out, nil
}

func (a feeStudents) Matching(ctx context.Context, e fee.Eligibility, limit int) ([]fee.StudentProfile, error) {
	ps, err := a.d.Matching(ctx, student.MatchQuery{MinLevel: e.MinLevel, MaxLevel: e.MaxLevel, Faculties: e.Faculties,
		Programmes: e.Programmes, Categories: e.Categories, Sex: e.Sex, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]fee.StudentProfile, 0, len(ps))
	for _, p := range ps {
		out = append(out, feeProfile(p))
	}
	return out, nil
}

func feeProfile(p student.ProfileRow) fee.StudentProfile {
	return fee.StudentProfile{ID: p.ID, Matricule: p.Matricule, Name: p.Name, ProgrammeID: p.ProgrammeID, FacultyID: p.FacultyID,
		Level: p.Level, Category: p.Category, Sex: p.Sex, Active: p.Status == student.StatusActive}
}

// FeeRoles adapts the roles catalogue → fee.RoleCatalogue.
func FeeRoles() fee.RoleCatalogue { return feeRoles{} }

type feeRoles struct{}

func (feeRoles) RoleExists(key string) bool {
	_, ok := roles.Lookup(key)
	return ok
}
