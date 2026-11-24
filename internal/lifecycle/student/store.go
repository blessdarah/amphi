package student

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/lifecycle/student/db"
)

// PGStore wraps the sqlc code in ./db. It never opens transactions: it uses database.Conn(ctx).
type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Student, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Student{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetStudent(ctx, db.GetStudentParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Student{}, ErrNotFound
	}
	if err != nil {
		return Student{}, err
	}
	return Student{ID: r.ID, TenantID: tid, PersonID: r.PersonID, Matricule: r.Matricule,
		ProgrammeID: r.ProgrammeID, CurriculumVersionID: r.CurriculumVersionID, FacultyID: r.FacultyID,
		Level: int(r.Level), Category: r.Category, Status: Status(r.Status), Version: int(r.Version)}, nil
}

func (PGStore) IDByPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := db.New(database.Conn(ctx)).GetStudentIDByPerson(ctx, db.GetStudentIDByPersonParams{TenantID: tid, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return id, err
}

func (PGStore) IsEnrolledFor(ctx context.Context, id, yearID uuid.UUID) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).IsEnrolledFor(ctx, db.IsEnrolledForParams{TenantID: tid, StudentID: id, AcademicYearID: yearID})
}

func (PGStore) CountCurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountCurrentInProgramme(ctx, db.CountCurrentInProgrammeParams{TenantID: tid, ProgrammeID: programmeID})
	return int(n), err
}

func (PGStore) AnyStudents(ctx context.Context) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).AnyStudents(ctx, tid)
}

func (PGStore) CountCurrentByFaculty(ctx context.Context) (map[uuid.UUID]int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountCurrentByFaculty(ctx, tid)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.FacultyID] = int(r.Students)
	}
	return out, nil
}

func (PGStore) CountInProgrammes(ctx context.Context, programmes []uuid.UUID) (int, error) {
	if len(programmes) == 0 {
		return 0, nil
	}
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountInProgrammes(ctx, db.CountInProgrammesParams{TenantID: tid, Programmes: programmes})
	return int(n), err
}

func (PGStore) Categories(ctx context.Context) ([]string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).ListCategories(ctx, tid)
}

func (PGStore) Holder(ctx context.Context, id uuid.UUID) (Holder, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Holder{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetHolder(ctx, db.GetHolderParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Holder{}, ErrNotFound
	}
	if err != nil {
		return Holder{}, err
	}
	return Holder{Name: r.GivenNames + " " + r.FamilyName, Matricule: r.Matricule}, nil
}
