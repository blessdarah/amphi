package course

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"unisys/internal/database"
	"unisys/internal/foundation/course/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) Insert(ctx context.Context, c Course) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertCourse(ctx, db.InsertCourseParams{
		ID: c.ID, TenantID: tid, DepartmentID: c.DepartmentID, Code: c.Code,
		TitleEn: c.TitleEN, TitleFr: c.TitleFR, Credits: int32(c.Credits),
		LectureHours: int32(c.Hours.Lecture), TutorialHours: int32(c.Hours.Tutorial), PracticalHours: int32(c.Hours.Practical),
		CaWeight: int32(c.Weighting.CA), ExamWeight: int32(c.Weighting.Exam), Language: string(c.Language),
		Description: c.Description, LearningOutcomes: c.LearningOutcomes, Status: string(c.Status),
		Version: int32(c.Version), CreatedAt: c.CreatedAt,
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" { // unique (tenant_id, code)
		return ErrCodeTaken
	}
	return err
}

func (PGStore) Get(ctx context.Context, id uuid.UUID) (Course, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Course{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetCourse(ctx, db.GetCourseParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) GetForUpdate(ctx context.Context, id uuid.UUID) (Course, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Course{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetCourseForUpdate(ctx, db.GetCourseForUpdateParams{TenantID: tid, ID: id})
	return one(r, err)
}

func (PGStore) List(ctx context.Context, f Filter, limit int) ([]Course, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListCoursesParams{TenantID: tid, DepartmentID: f.DepartmentID, After: f.After, RowLimit: int32(limit)}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	if f.Credits != nil {
		c := int32(*f.Credits)
		p.Credits = &c
	}
	if f.Query != "" {
		q := escapeLike(f.Query)
		p.Q = &q
	}
	rows, err := db.New(database.Conn(ctx)).ListCourses(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Course, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

func (PGStore) Update(ctx context.Context, c Course) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateCourse(ctx, db.UpdateCourseParams{
		TenantID: tid, ID: c.ID, TitleEn: c.TitleEN, TitleFr: c.TitleFR, Credits: int32(c.Credits),
		LectureHours: int32(c.Hours.Lecture), TutorialHours: int32(c.Hours.Tutorial), PracticalHours: int32(c.Hours.Practical),
		CaWeight: int32(c.Weighting.CA), ExamWeight: int32(c.Weighting.Exam), Language: string(c.Language),
		Description: c.Description, LearningOutcomes: c.LearningOutcomes, Status: string(c.Status),
		RetiredAt: c.RetiredAt, Version: int32(c.Version), UpdatedAt: c.UpdatedAt,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) CountActiveInDepartment(ctx context.Context, department uuid.UUID) (int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.New(database.Conn(ctx)).CountActiveInDepartment(ctx, db.CountActiveInDepartmentParams{TenantID: tid, DepartmentID: department})
	return int(n), err
}

func (PGStore) TakenCodes(ctx context.Context, codes []string) ([]string, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	return db.New(database.Conn(ctx)).ListTakenCodes(ctx, db.ListTakenCodesParams{TenantID: tid, Codes: codes})
}

func one(r db.Course, err error) (Course, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Course{}, ErrNotFound
	}
	if err != nil {
		return Course{}, err
	}
	return fromRow(r), nil
}

func fromRow(r db.Course) Course {
	return Course{
		ID: r.ID, DepartmentID: r.DepartmentID, Code: r.Code, TitleEN: r.TitleEn, TitleFR: r.TitleFr,
		Credits:   int(r.Credits),
		Hours:     Hours{Lecture: int(r.LectureHours), Tutorial: int(r.TutorialHours), Practical: int(r.PracticalHours)},
		Weighting: Weighting{CA: int(r.CaWeight), Exam: int(r.ExamWeight)}, Language: Language(r.Language),
		Description: r.Description, LearningOutcomes: r.LearningOutcomes, Status: Status(r.Status),
		Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, RetiredAt: r.RetiredAt,
	}
}

// escapeLike makes % and _ in a search term match themselves.
func escapeLike(s string) string {
	r := []rune{}
	for _, c := range s {
		if c == '%' || c == '_' || c == '\\' {
			r = append(r, '\\')
		}
		r = append(r, c)
	}
	return string(r)
}

func (PGStore) CountActiveByDepartment(ctx context.Context) (map[uuid.UUID]int, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CountActiveByDepartment(ctx, tid)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]int, len(rows))
	for _, r := range rows {
		out[r.DepartmentID] = int(r.Courses)
	}
	return out, nil
}

func (PGStore) ByIDs(ctx context.Context, ids []uuid.UUID) ([]Course, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(database.Conn(ctx)).CoursesByIDs(ctx, db.CoursesByIDsParams{TenantID: tid, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make([]Course, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}
