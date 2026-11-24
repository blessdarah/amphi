package marks

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists sheets with their items, cells, entrants and decisions (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, s Sheet) error // ErrStaleVersion when the offering already has a sheet
	Get(ctx context.Context, id uuid.UUID) (Sheet, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (Sheet, error)
	ByOffering(ctx context.Context, offering uuid.UUID) (Sheet, error)              // ErrNotFound
	List(ctx context.Context, semester uuid.UUID, status *Status) ([]Sheet, error)  // without items, cells, decisions
	InStatus(ctx context.Context, status Status, limit int) ([]Sheet, error)        // with entrants
	Update(ctx context.Context, s Sheet) error                                      // ErrStaleVersion unless still at s.Version-1
	SetItems(ctx context.Context, s Sheet) error                                    // replace the items; drop marks of removed ones
	SetCells(ctx context.Context, sheet uuid.UUID, put []Cell, clear []Entry) error // upsert and delete cells
	AddEntrant(ctx context.Context, sheet, user uuid.UUID) error
	AddDecision(ctx context.Context, sheet uuid.UUID, d Decision) error
}

// Offering is what a sheet needs to know about its offering (M07).
type Offering struct {
	ID, SemesterID, CourseID, DepartmentID uuid.UUID
	CourseCode, Group, TitleEN, TitleFR    string
	Credits                                int
	Lecturers                              []uuid.UUID // persons
	Approved                               bool
}

// Offerings reads offerings and who is registered on them (M07). Call inside a Tx.
type Offerings interface {
	Offering(ctx context.Context, id uuid.UUID) (Offering, error) // ErrUnknownOffering
	ClassList(ctx context.Context, offering uuid.UUID) ([]Student, error)
	Approved(ctx context.Context, semester uuid.UUID) ([]Offering, error)
	Taught(ctx context.Context, semester, person uuid.UUID) ([]Offering, error)
}

// Courses reads a course's CA / exam weighting (M03), copied when its sheet is opened. Call inside a Tx.
type Courses interface {
	Weighting(ctx context.Context, course uuid.UUID) (ca, exam int, err error)
}

// Units says which faculty a department belongs to (M01). Call inside a Tx.
type Units interface {
	FacultyOf(ctx context.Context, department uuid.UUID) (uuid.UUID, error)
}

// Heads says who heads a unit today (M04): the user, or nil when the post is vacant. Call inside a Tx.
type Heads interface {
	HeadOf(ctx context.Context, unit uuid.UUID) (*uuid.UUID, error)
}

// Grade is a total graded under the academic rules (A-08).
type Grade struct {
	Letter  string
	Point   float64
	Outcome string // passed, compensable, failed
}

// Grading grades totals under the rules in force for a faculty in a semester's academic year
// (A-08). ok false: no rules are approved for that year. Call inside a Tx.
type Grading interface {
	Grader(ctx context.Context, faculty, semester uuid.UUID) (grade func(total Tenths) (Grade, bool), ok bool, err error)
}
