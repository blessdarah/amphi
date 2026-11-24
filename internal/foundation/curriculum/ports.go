package curriculum

import (
	"context"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store persists versions with their groups, entries and decisions (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, v Version) error                     // ErrYearTaken on a second version for the same intake year
	Get(ctx context.Context, id uuid.UUID) (Version, error)          // with groups, entries, decisions; ErrNotFound
	GetForUpdate(ctx context.Context, id uuid.UUID) (Version, error) // locks the row until the Tx ends
	List(ctx context.Context, f Filter, limit int) ([]Version, error)
	Update(ctx context.Context, v Version, contents bool) error // ErrStaleVersion unless still at v.Version-1; contents: rewrite groups and entries
	AddDecision(ctx context.Context, id uuid.UUID, d Decision) error
	Delete(ctx context.Context, v Version) error // ErrStaleVersion unless still at v.Version
	NextNumber(ctx context.Context, programmeID uuid.UUID) (int, error)
	// ApprovedYears is the from_year of every approved version, per programme (phases).
	ApprovedYears(ctx context.Context, programmeIDs []uuid.UUID) (map[uuid.UUID][]int, error)
	// LatestApproved is the newest approved version of a programme with from_year < before; ErrNotFound if none.
	LatestApproved(ctx context.Context, programmeID uuid.UUID, before int) (Version, error)
	CourseInApproved(ctx context.Context, courseID uuid.UUID) (bool, error)
	CoursesInSemester(ctx context.Context, semester int) ([]uuid.UUID, error) // approved versions only
	// Placements is every place a course has in any version, newest version of each programme first.
	Placements(ctx context.Context, courseID uuid.UUID) ([]Placement, error)
}

// Programmes reads the programme a version belongs to (M02 programme part). ErrUnknownProgramme
// if there is none. Call inside a Tx.
type Programmes interface {
	Programme(ctx context.Context, id uuid.UUID) (Programme, error)
}

// Courses reads the course bank (M03): the courses with these ids that still exist (deleted
// courses are left out). Call inside a Tx.
type Courses interface {
	Courses(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Course, error)
}

// Calendar says which intake year it is: the start year of the current academic year, or this
// calendar year when no year covers today (M01). Call inside a Tx.
type Calendar interface {
	IntakeYear(ctx context.Context) (int, error)
}
