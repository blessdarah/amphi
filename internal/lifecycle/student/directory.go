package student

import (
	"context"

	"github.com/google/uuid"
)

// Directory is what other modules read. Plain methods, no exported interface:
// each consumer declares its own port. Must be called inside a Tx.
type Directory struct {
	store    Store
	calendar Calendar
}

func NewDirectory(s Store, c Calendar) *Directory { return &Directory{store: s, calendar: c} }

// StudentBasic is a plain struct, safe to copy.
type StudentBasic struct {
	ID, PersonID, ProgrammeID, CurriculumVersionID, FacultyID uuid.UUID
	Level                                                     int
	Status                                                    Status
	Category                                                  string
}

func (d *Directory) Basic(ctx context.Context, id uuid.UUID) (StudentBasic, error) {
	s, err := d.store.Get(ctx, id)
	if err != nil {
		return StudentBasic{}, err
	}
	return StudentBasic{ID: s.ID, PersonID: s.PersonID, ProgrammeID: s.ProgrammeID,
		CurriculumVersionID: s.CurriculumVersionID, FacultyID: s.FacultyID,
		Level: s.Level, Status: s.Status, Category: s.Category}, nil
}

// CurrentFor maps "me" (the actor's person) to their student id.
func (d *Directory) CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	return d.store.IDByPerson(ctx, personID)
}

func (d *Directory) IsEnrolledForCurrentYear(ctx context.Context, id uuid.UUID) (bool, error) {
	year, err := d.calendar.CurrentYearID(ctx)
	if err != nil {
		return false, err
	}
	return d.store.IsEnrolledFor(ctx, id, year)
}

// CurrentInProgramme counts students still studying in a programme (active, deferred or
// suspended). Offered to programme's retire check. Call inside a Tx.
func (d *Directory) CurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error) {
	return d.store.CountCurrentInProgramme(ctx, programmeID)
}

// AnyStudents is true once any student holds a matricule. Offered to institution, whose
// matricule format then locks (BR-FND-007). Call inside a Tx.
func (d *Directory) AnyStudents(ctx context.Context) (bool, error) {
	return d.store.AnyStudents(ctx)
}
