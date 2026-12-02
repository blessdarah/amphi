package transcript

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Filter narrows the requests list.
type Filter struct {
	Status  *Status
	Student *uuid.UUID
}

// Store persists requests and documents (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, r Request) error
	Get(ctx context.Context, id uuid.UUID) (Request, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (Request, error)
	List(ctx context.Context, f Filter, limit int) ([]Request, error) // newest first
	Update(ctx context.Context, r Request) error                      // ErrStaleVersion unless still at r.Version-1
	NextReference(ctx context.Context, prefix string, year int) (int, error)
	InsertDocument(ctx context.Context, d Document) error
	GetDocument(ctx context.Context, id uuid.UUID) (Document, error)
	GetDocumentForUpdate(ctx context.Context, id uuid.UUID) (Document, error)
	DocumentByCode(ctx context.Context, code string) (Document, error)
	UpdateDocument(ctx context.Context, d Document) error
	DocumentsFor(ctx context.Context, request uuid.UUID) ([]Document, error)     // newest first
	ValidTranscripts(ctx context.Context, student uuid.UUID) ([]Document, error) // locked (A-21)
	ReissuesDue(ctx context.Context, limit int) ([]Request, error)               // oldest first (A-21)
}

// Student is what a document says about its student (M06).
type Student struct {
	ID, ProgrammeID, FacultyID uuid.UUID
	Name, Matricule            string
	Level                      int
	Status                     string
}

// Students reads and finds students (M06). Call inside a Tx.
type Students interface {
	Student(ctx context.Context, id uuid.UUID) (Student, error) // ErrUnknownStudent
	Students(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Student, error)
	Find(ctx context.Context, query string, limit int) ([]Student, error)
}

// PublishedSemester is one semester of published results (M15), as signed.
type PublishedSemester struct {
	SemesterID, FacultyID uuid.UUID
	Level                 int
	Attempted, Earned     int
	GPA                   *float64
	Outcome               string
	Courses               []PublishedCourse
}

// PublishedCourse is one course line of published results.
type PublishedCourse struct {
	OfferingID uuid.UUID
	Code       string
	Credits    int
	Total      *int
	Letter     string
	Point      *float64
	Outcome    string
}

// Results reads a student's published results (M15), oldest first. Call inside a Tx.
type Results interface {
	Published(ctx context.Context, student uuid.UUID) ([]PublishedSemester, error)
}

// Holds says whether a hold in force blocks the student's transcripts (M17, BR-FIN-002). Call
// inside a Tx.
type Holds interface {
	Blocks(ctx context.Context, student uuid.UUID) (bool, error)
}

// SemesterName is how a transcript names a semester (M01).
type SemesterName struct {
	NameEN, NameFR, Year string
}

// Calendar names semesters and tells the year (M01). Call inside a Tx.
type Calendar interface {
	Semesters(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]SemesterName, error)
	Year(ctx context.Context) int // the school's current calendar year, for references
}

// Programme is a programme's code and names (M02).
type Programme struct {
	Code, NameEN, NameFR string
}

// Catalogue names programmes and the courses of offerings (M02, M07). Call inside a Tx.
type Catalogue interface {
	Programme(ctx context.Context, id uuid.UUID) (Programme, error)
	CourseTitles(ctx context.Context, offerings []uuid.UUID) (map[uuid.UUID][2]string, error) // en, fr
}

// Standing is how the rules count a cumulative GPA (A-08).
type Standing struct {
	Best  bool // the best attempt of a course counts, else its latest
	Round func(float64) float64
}

// Rules reads the standing rules in force for a faculty in a semester's year (A-08). ok false:
// none. Call inside a Tx.
type Rules interface {
	Standing(ctx context.Context, faculty, semester uuid.UUID) (Standing, bool, error)
}

// Clock is the time.
type Clock interface{ Now() time.Time }
