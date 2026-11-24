package calendar

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Store is what the read side needs (Service: current year, open windows). Call inside a Tx.
type Store interface {
	YearOn(ctx context.Context, day time.Time) (AcademicYear, error)
	YearByID(ctx context.Context, id uuid.UUID) (AcademicYear, error)             // ErrYearNotFound
	YearOfSemester(ctx context.Context, semester uuid.UUID) (AcademicYear, error) // ErrYearNotFound
	OpenWindows(ctx context.Context, day time.Time, t *WindowType, faculty *uuid.UUID) ([]Window, error)
	HasPublishedYear(ctx context.Context) (bool, error)
	LoadYear(ctx context.Context, id uuid.UUID, lock bool) (Year, error) // with semesters, windows, closures; ErrYearNotFound
}

// AdminStore persists whole calendars (store.go). Call inside a Tx. Each write names one row;
// the Admin service bumps the year's version with SaveYear in the same transaction.
type AdminStore interface {
	Store
	InsertYear(ctx context.Context, y Year) error                                          // ErrCodeTaken on a duplicate code
	ListYears(ctx context.Context, status *YearStatus, includeDrafts bool) ([]Year, error) // headers only, newest first
	SaveYear(ctx context.Context, y Year) error                                            // header + version; ErrStaleVersion unless still at y.Version-1
	DeleteYear(ctx context.Context, id uuid.UUID) error
	InsertSemester(ctx context.Context, yearID uuid.UUID, s Semester) error
	UpdateSemester(ctx context.Context, s Semester) error
	DeleteSemester(ctx context.Context, id uuid.UUID) error
	InsertWindow(ctx context.Context, w Window) error
	UpdateWindow(ctx context.Context, w Window) error
	DeleteWindow(ctx context.Context, id uuid.UUID) error
	InsertClosure(ctx context.Context, yearID uuid.UUID, c Closure) error
	DeleteClosure(ctx context.Context, id uuid.UUID) error
}

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
	Batch(ctx context.Context, fn func(context.Context) error) error
}

// Faculties answers "is this an active faculty or school?" for Dean overrides (M01 §B).
type Faculties interface {
	IsActiveFaculty(ctx context.Context, id uuid.UUID) (bool, error)
}
