package registration

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/gate"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// OfferingFilter narrows the offerings list.
type OfferingFilter struct {
	SemesterID   uuid.UUID
	Departments  []uuid.UUID // nil: every department
	CourseID     *uuid.UUID
	Status       *OfferingStatus
	LecturerID   *uuid.UUID
	ApprovedOnly bool
}

// ExceptionFilter narrows the exceptions queue.
type ExceptionFilter struct {
	SemesterID  uuid.UUID
	Kind        *ExceptionKind
	Status      *ExceptionStatus
	Departments []uuid.UUID // nil: every department
	StudentID   *uuid.UUID
}

// BoardCount is how many registrations of one programme and level are in a status.
type BoardCount struct {
	ProgrammeID uuid.UUID
	Level       int
	Status      Status
	Count       int
}

// IdempotencyRecord is what a claimed Idempotency-Key remembers.
type IdempotencyRecord struct {
	UserID         uuid.UUID
	RegistrationID uuid.UUID
	Hash           []byte
	Inserted       bool // false: the key was claimed before
}

type Store interface {
	// offerings
	InsertOffering(ctx context.Context, o Offering) error
	UpdateOffering(ctx context.Context, o Offering) error // bumps the version it was read at
	DeleteOffering(ctx context.Context, id uuid.UUID) error
	GetOffering(ctx context.Context, id uuid.UUID, forUpdate bool) (Offering, error) // ErrOfferingNotFound
	ListOfferings(ctx context.Context, f OfferingFilter, limit int) ([]Offering, error)
	OfferingsFor(ctx context.Context, semester uuid.UUID, courses []uuid.UUID) ([]Offering, error) // approved only
	OfferingsByIDs(ctx context.Context, ids []uuid.UUID) ([]Offering, error)
	TakeSeat(ctx context.Context, offering uuid.UUID) (bool, error) // false: full or not approved
	ReleaseSeat(ctx context.Context, offering uuid.UUID) error
	OfferedCourses(ctx context.Context, semester uuid.UUID) (map[uuid.UUID]bool, error)

	// registrations
	OpenDraft(ctx context.Context, r Registration) (bool, error) // false: one exists already
	GetRegistration(ctx context.Context, id uuid.UUID, forUpdate bool) (Registration, error)
	RegistrationFor(ctx context.Context, student, semester uuid.UUID, forUpdate bool) (*Registration, error)
	SaveRegistration(ctx context.Context, r Registration) error // lines replaced, version bumped
	NextReference(ctx context.Context, semester uuid.UUID) (int, error)
	InsertChange(ctx context.Context, id, registration uuid.UUID, ch Change, by uuid.UUID, at time.Time) error
	ListChanges(ctx context.Context, registration uuid.UUID) ([]ChangeEntry, error)
	ClaimKey(ctx context.Context, key string, r IdempotencyRecord) (IdempotencyRecord, error)
	BoardCounts(ctx context.Context, semester uuid.UUID, programmes []uuid.UUID) ([]BoardCount, error)
	StatusesFor(ctx context.Context, semester uuid.UUID, students []uuid.UUID) (map[uuid.UUID]Status, error)
	ProgrammeStatuses(ctx context.Context, semester, programme uuid.UUID) (map[uuid.UUID]Status, error)
	ClassList(ctx context.Context, offering uuid.UUID) ([]uuid.UUID, error) // registered students
	Cohorts(ctx context.Context, semester uuid.UUID) ([]Cohort, error)
	CohortLines(ctx context.Context, semester, programme uuid.UUID, level int) ([]CohortLine, error)

	// exceptions
	InsertException(ctx context.Context, e Exception) error
	UpdateException(ctx context.Context, e Exception) error
	GetException(ctx context.Context, id uuid.UUID, forUpdate bool) (Exception, error)
	ListExceptions(ctx context.Context, f ExceptionFilter, limit int) ([]Exception, error)
	LateUntil(ctx context.Context, student, semester uuid.UUID) (*time.Time, error) // the latest approved late registration
	CreditMax(ctx context.Context, student, semester uuid.UUID) (*int, error)       // the highest approved over-credit
}

// ChangeEntry is one logged add/drop change.
type ChangeEntry struct {
	Change
	ChangedBy uuid.UUID
	ChangedAt time.Time
}

// Student is what registration reads about a student (from lifecycle/student).
type Student struct {
	ID                  uuid.UUID
	PersonID            uuid.UUID
	ProgrammeID         uuid.UUID
	CurriculumVersionID uuid.UUID
	FacultyID           uuid.UUID
	Level               int
	Active              bool
}

// StudentRow is a student on a list (not-registered list, class list).
type StudentRow struct {
	ID          uuid.UUID
	Matricule   string
	Name        string
	ProgrammeID uuid.UUID
	Level       int
}

// EnrolledQuery pages a programme's enrolled students: optionally one level, a search (matricule
// prefix or part of a name), without Exclude and, when Only isn't nil, just those.
type EnrolledQuery struct {
	ProgrammeID   uuid.UUID
	Level         *int
	Q             string
	Exclude       []uuid.UUID
	Only          []uuid.UUID
	Offset, Limit int
}

// EnrolledCount is how many students EnrolledTally found at a level, started or not.
type EnrolledCount struct {
	Level   int
	Started bool
	N       int
}

// ProgrammeLevel keys the board.
type ProgrammeLevel struct {
	ProgrammeID uuid.UUID
	Level       int
}

type Students interface {
	ForPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) // ErrNotStudent
	Basic(ctx context.Context, id uuid.UUID) (Student, error)
	EnrolledCounts(ctx context.Context) (map[ProgrammeLevel]int, error) // active and enrolled this year
	Enrolled(ctx context.Context, programme uuid.UUID, level *int) ([]StudentRow, error)
	// EnrolledPage is a page of Enrolled, filtered and paged in the query; EnrolledTally counts
	// it across every page by level and whether each student is in started (Level, Only, Offset
	// and Limit don't apply to it).
	EnrolledPage(ctx context.Context, q EnrolledQuery) ([]StudentRow, error)
	EnrolledTally(ctx context.Context, q EnrolledQuery, started []uuid.UUID) ([]EnrolledCount, error)
	Rows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]StudentRow, error)
}

// Calendar is the current year's semesters (from foundation/calendar).
type Calendar interface {
	Today(ctx context.Context) time.Time
	Semesters(ctx context.Context, faculty uuid.UUID) ([]Semester, error)
	Semester(ctx context.Context, id uuid.UUID) (Semester, error) // ErrSemesterNotFound; windows are the institution's
}

// CurriculumEntry is a course of a curriculum version for one level and semester.
type CurriculumEntry struct {
	CourseID uuid.UUID
	Core     bool
}

type Curricula interface {
	Entries(ctx context.Context, version uuid.UUID, level, semester int) ([]CurriculumEntry, error)
	CoursesInSemester(ctx context.Context, semester int) ([]uuid.UUID, error) // approved versions only
}

// Programme is what registration reads about a programme (from foundation/programme).
type Programme struct {
	ID           uuid.UUID
	Code         string
	DepartmentID uuid.UUID
	FacultyID    uuid.UUID
	Levels       int
	MinCredits   *int
	MaxCredits   *int
}

type Programmes interface {
	Get(ctx context.Context, id uuid.UUID) (Programme, error)
	Active(ctx context.Context) ([]Programme, error)
}

type Courses interface {
	ByIDs(ctx context.Context, ids []uuid.UUID) ([]CourseInfo, error)
}

// Staff names lecturers; people who aren't staff are left out.
type Staff interface {
	Names(ctx context.Context, personIDs []uuid.UUID) (map[uuid.UUID]string, error)
	// Search finds current staff (active or invited) by name, email or staff number.
	Search(ctx context.Context, query string, limit int) ([]Lecturer, error)
}

// Lecturer is a staff member who can teach an offering.
type Lecturer struct {
	PersonID uuid.UUID
	Name     string
}

// Eligibility is the gate registry (ADR-008).
type Eligibility = gate.Eligibility
