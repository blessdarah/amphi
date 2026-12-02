package results

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists deliberations with their members, decisions and frozen results (store.go).
// Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, d Deliberation) error // ErrConvened when the cohort has one
	Get(ctx context.Context, id uuid.UUID) (Deliberation, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (Deliberation, error)
	ForSemester(ctx context.Context, semester uuid.UUID) ([]Deliberation, error)    // without decisions and results
	InStatus(ctx context.Context, status Status, limit int) ([]Deliberation, error) // with members
	Update(ctx context.Context, d Deliberation) error                               // ErrStaleVersion unless still at d.Version-1
	SetDecisions(ctx context.Context, d Deliberation) error                         // replace the decisions
	SetResults(ctx context.Context, d Deliberation) error                           // write the frozen results
	PublishedFor(ctx context.Context, student uuid.UUID) ([]Published, error)       // a student's, oldest first
	PublishedIn(ctx context.Context, semester uuid.UUID) ([]PublishedLine, error)   // a semester's, every student

	// grade appeals (A-21)
	PublishedResult(ctx context.Context, student, offering uuid.UUID) (PublishedRow, error) // locked; ErrNotPublished
	UpdateResult(ctx context.Context, deliberation uuid.UUID, r StudentResult) error
	NextAppealNumber(ctx context.Context, year int) (int, error)
	InsertAppeal(ctx context.Context, a Appeal) error // ErrAppealOpen when one is in progress for the course
	GetAppeal(ctx context.Context, id uuid.UUID) (Appeal, error)
	GetAppealForUpdate(ctx context.Context, id uuid.UUID) (Appeal, error)
	ListAppeals(ctx context.Context, f AppealFilter) ([]Appeal, error)
	UpdateAppeal(ctx context.Context, a Appeal) error // ErrStaleVersion unless still at a.Version-1
	InsertGradeChange(ctx context.Context, c GradeChange) error
	GradeChanges(ctx context.Context, semester uuid.UUID, limit int) ([]GradeChange, error)

	// resit sheets (A-21)
	InsertResitSheet(ctx context.Context, s ResitSheet) error // ErrResitOpen when the course has one
	GetResitSheet(ctx context.Context, id uuid.UUID) (ResitSheet, error)
	GetResitSheetForUpdate(ctx context.Context, id uuid.UUID) (ResitSheet, error)
	ResitSheetsIn(ctx context.Context, semester uuid.UUID) ([]ResitSheet, error)            // without lines
	ResitSheetsAt(ctx context.Context, status ResitStatus, limit int) ([]ResitSheet, error) // without lines
	SetResitMarks(ctx context.Context, s ResitSheet) error
	UpdateResitSheet(ctx context.Context, s ResitSheet) error // ErrStaleVersion unless still at s.Version-1
}

// Cohort is a semester's registered students of one programme and level (M07).
type Cohort struct {
	ProgrammeID, FacultyID uuid.UUID
	Level, Students        int
}

// Registrations reads cohorts and what their students are registered on (M07). Call inside a Tx.
type Registrations interface {
	Cohorts(ctx context.Context, semester uuid.UUID) ([]Cohort, error)
	Lines(ctx context.Context, semester, programme uuid.UUID, level int) ([]Line, error)
	Courses(ctx context.Context, offerings []uuid.UUID) (map[uuid.UUID]Course, error)
	Teaching(ctx context.Context, offering uuid.UUID) (Teaching, error) // its department and lecturers (A-21)
}

// Marks reads the offerings' marks sheets (M13): the totals of the students asked for. Call
// inside a Tx.
type Marks interface {
	Sheets(ctx context.Context, students map[uuid.UUID][]uuid.UUID) (map[uuid.UUID]Sheet, error)
	Statuses(ctx context.Context, semester uuid.UUID) (map[uuid.UUID]Sheet, error) // without totals or approvers
	Script(ctx context.Context, offering, student uuid.UUID) (Script, error)       // a student's CA, exam and markers (A-21)
}

// Students reads the cohort's names and matricules (M06). Call inside a Tx.
type Students interface {
	Rows(ctx context.Context, ids []uuid.UUID) ([]Student, error)
}

// Grading is the academic rules in force for a faculty in a semester's year (A-08). ok false:
// none are approved for that year. Call inside a Tx.
type Grading interface {
	Policy(ctx context.Context, faculty, semester uuid.UUID) (p Policy, ok bool, err error)
}

// Programme is what a deliberation shows of its programme (M02).
type Programme struct {
	ID             uuid.UUID
	Code           string
	NameEN, NameFR string
}

// Programmes reads programmes (M02). Call inside a Tx.
type Programmes interface {
	Programme(ctx context.Context, id uuid.UUID) (Programme, error)
}

// Person is a staff member who can sit on a jury.
type Person struct {
	UserID            uuid.UUID
	Name, StaffNumber string
}

// Staff checks jury members are active staff, finds them and names them (M04). Call inside a Tx.
type Staff interface {
	Active(ctx context.Context, user uuid.UUID) (bool, error)
	Search(ctx context.Context, query string, limit int) ([]Person, error) // active staff only
	Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error)
}

// Teaching is who teaches an offering (M07): its department and its lecturers (persons).
type Teaching struct {
	DepartmentID uuid.UUID
	Lecturers    []uuid.UUID
}
