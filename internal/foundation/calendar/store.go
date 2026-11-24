package calendar

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/foundation/calendar/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func (PGStore) YearOn(ctx context.Context, day time.Time) (AcademicYear, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return AcademicYear{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetYearOn(ctx, db.GetYearOnParams{TenantID: tid, OnDate: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return AcademicYear{}, ErrNoCurrentYear
	}
	if err != nil {
		return AcademicYear{}, err
	}
	return AcademicYear{ID: r.ID, Code: r.Code, StartsOn: r.StartsOn, EndsOn: r.EndsOn}, nil
}

func (PGStore) YearByID(ctx context.Context, id uuid.UUID) (AcademicYear, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return AcademicYear{}, err
	}
	r, err := db.New(database.Conn(ctx)).GetYear(ctx, db.GetYearParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return AcademicYear{}, ErrYearNotFound
	}
	if err != nil {
		return AcademicYear{}, err
	}
	return AcademicYear{ID: r.ID, Code: r.Code, StartsOn: r.StartsOn, EndsOn: r.EndsOn}, nil
}

func (s PGStore) YearOfSemester(ctx context.Context, semester uuid.UUID) (AcademicYear, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return AcademicYear{}, err
	}
	id, err := db.New(database.Conn(ctx)).SemesterYearID(ctx, db.SemesterYearIDParams{TenantID: tid, ID: semester})
	if errors.Is(err, pgx.ErrNoRows) {
		return AcademicYear{}, ErrYearNotFound
	}
	if err != nil {
		return AcademicYear{}, err
	}
	return s.YearByID(ctx, id)
}

func (PGStore) OpenWindows(ctx context.Context, day time.Time, t *WindowType, faculty *uuid.UUID) ([]Window, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.OpenWindowsParams{TenantID: tid, OnDate: day, FacultyID: faculty}
	if t != nil {
		s := string(*t)
		p.Type = &s
	}
	rows, err := db.New(database.Conn(ctx)).OpenWindows(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Window, 0, len(rows))
	for _, r := range rows {
		out = append(out, Window{ID: r.ID, SemesterID: r.SemesterID, Type: WindowType(r.Type), FacultyID: r.FacultyID,
			StartsOn: r.StartsOn, EndsOn: r.EndsOn, OriginalEndsOn: r.OriginalEndsOn})
	}
	return out, nil
}

func (PGStore) HasPublishedYear(ctx context.Context) (bool, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return false, err
	}
	return db.New(database.Conn(ctx)).HasPublishedYear(ctx, tid)
}

// ---------- admin ----------

func (PGStore) InsertYear(ctx context.Context, y Year) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	err = db.New(database.Conn(ctx)).InsertYear(ctx, db.InsertYearParams{ID: y.ID, TenantID: tid, Code: y.Code,
		StartsOn: y.StartsOn, EndsOn: y.EndsOn, Status: string(y.Status), Version: int32(y.Version), CreatedAt: y.CreatedAt})
	if database.IsUniqueViolation(err) {
		return ErrCodeTaken
	}
	return err
}

func (PGStore) LoadYear(ctx context.Context, id uuid.UUID, lock bool) (Year, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return Year{}, err
	}
	q := db.New(database.Conn(ctx))
	if lock {
		if err := q.LockYear(ctx, db.LockYearParams{TenantID: tid, ID: id}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Year{}, err
		}
	}
	r, err := q.GetYear(ctx, db.GetYearParams{TenantID: tid, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Year{}, ErrYearNotFound
	}
	if err != nil {
		return Year{}, err
	}
	y := yearFrom(db.ListYearsRow(r))
	sems, err := q.ListSemesters(ctx, db.ListSemestersParams{TenantID: tid, YearID: id})
	if err != nil {
		return Year{}, err
	}
	for _, s := range sems {
		y.Semesters = append(y.Semesters, Semester{ID: s.ID, Number: int(s.Number), NameEN: s.NameEn, NameFR: s.NameFr,
			StartsOn: s.StartsOn, EndsOn: s.EndsOn})
	}
	wins, err := q.ListWindows(ctx, db.ListWindowsParams{TenantID: tid, YearID: id})
	if err != nil {
		return Year{}, err
	}
	for _, w := range wins {
		y.Windows = append(y.Windows, Window{ID: w.ID, SemesterID: w.SemesterID, Type: WindowType(w.Type), FacultyID: w.FacultyID,
			StartsOn: w.StartsOn, EndsOn: w.EndsOn, OriginalEndsOn: w.OriginalEndsOn})
	}
	cls, err := q.ListClosures(ctx, db.ListClosuresParams{TenantID: tid, YearID: id})
	if err != nil {
		return Year{}, err
	}
	for _, c := range cls {
		y.Closures = append(y.Closures, Closure{ID: c.ID, Kind: ClosureKind(c.Kind), NameEN: c.NameEn, NameFR: c.NameFr,
			StartsOn: c.StartsOn, EndsOn: c.EndsOn})
	}
	return y, nil
}

func (PGStore) ListYears(ctx context.Context, status *YearStatus, includeDrafts bool) ([]Year, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListYearsParams{TenantID: tid, IncludeDrafts: includeDrafts}
	if status != nil {
		s := string(*status)
		p.Status = &s
	}
	rows, err := db.New(database.Conn(ctx)).ListYears(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Year, 0, len(rows))
	for _, r := range rows {
		out = append(out, yearFrom(r))
	}
	return out, nil
}

func (PGStore) SaveYear(ctx context.Context, y Year) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	n, err := db.New(database.Conn(ctx)).UpdateYear(ctx, db.UpdateYearParams{TenantID: tid, ID: y.ID, Code: y.Code,
		StartsOn: y.StartsOn, EndsOn: y.EndsOn, Status: string(y.Status), PublishedAt: y.PublishedAt, ClosedAt: y.ClosedAt,
		Version: int32(y.Version)})
	if database.IsUniqueViolation(err) {
		return ErrCodeTaken
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

func (PGStore) DeleteYear(ctx context.Context, id uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).DeleteYear(ctx, db.DeleteYearParams{TenantID: tid, ID: id})
}

func (PGStore) InsertSemester(ctx context.Context, yearID uuid.UUID, s Semester) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertSemester(ctx, db.InsertSemesterParams{ID: s.ID, TenantID: tid, YearID: yearID,
		Number: int32(s.Number), NameEn: s.NameEN, NameFr: s.NameFR, StartsOn: s.StartsOn, EndsOn: s.EndsOn})
}

func (PGStore) UpdateSemester(ctx context.Context, s Semester) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).UpdateSemester(ctx, db.UpdateSemesterParams{TenantID: tid, ID: s.ID,
		Number: int32(s.Number), NameEn: s.NameEN, NameFr: s.NameFR, StartsOn: s.StartsOn, EndsOn: s.EndsOn})
}

func (PGStore) DeleteSemester(ctx context.Context, id uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).DeleteSemester(ctx, db.DeleteSemesterParams{TenantID: tid, ID: id})
}

func (PGStore) InsertWindow(ctx context.Context, w Window) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertWindow(ctx, db.InsertWindowParams{ID: w.ID, TenantID: tid, SemesterID: w.SemesterID,
		Type: string(w.Type), FacultyID: w.FacultyID, StartsOn: w.StartsOn, EndsOn: w.EndsOn, OriginalEndsOn: w.OriginalEndsOn})
}

func (PGStore) UpdateWindow(ctx context.Context, w Window) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).UpdateWindow(ctx, db.UpdateWindowParams{TenantID: tid, ID: w.ID, StartsOn: w.StartsOn,
		EndsOn: w.EndsOn, OriginalEndsOn: w.OriginalEndsOn})
}

func (PGStore) DeleteWindow(ctx context.Context, id uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).DeleteWindow(ctx, db.DeleteWindowParams{TenantID: tid, ID: id})
}

func (PGStore) InsertClosure(ctx context.Context, yearID uuid.UUID, c Closure) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).InsertClosure(ctx, db.InsertClosureParams{ID: c.ID, TenantID: tid, YearID: yearID,
		Kind: string(c.Kind), NameEn: c.NameEN, NameFr: c.NameFR, StartsOn: c.StartsOn, EndsOn: c.EndsOn})
}

func (PGStore) DeleteClosure(ctx context.Context, id uuid.UUID) error {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return err
	}
	return db.New(database.Conn(ctx)).DeleteClosure(ctx, db.DeleteClosureParams{TenantID: tid, ID: id})
}

func yearFrom(r db.ListYearsRow) Year {
	return Year{ID: r.ID, Code: r.Code, StartsOn: r.StartsOn, EndsOn: r.EndsOn, Status: YearStatus(r.Status),
		Version: int(r.Version), PublishedAt: r.PublishedAt, ClosedAt: r.ClosedAt, CreatedAt: r.CreatedAt}
}
