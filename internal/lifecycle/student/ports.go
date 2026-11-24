package student

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Store is the repository for the Student aggregate (store.go).
type Store interface {
	Get(ctx context.Context, id uuid.UUID) (Student, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (Student, error)
	Insert(ctx context.Context, st Student, now time.Time) error // ErrMatriculeTaken
	Update(ctx context.Context, st Student, now time.Time) error // ErrStale unless still at st.Version-1
	EnrolForYear(ctx context.Context, student, year uuid.UUID, level int, now time.Time) error
	NextMatricule(ctx context.Context, year int, faculty string) (int64, error)
	PeekMatricule(ctx context.Context, year int, faculty string) (int64, error)
	MatriculeTaken(ctx context.Context, matricule string) (bool, error)
	FindExisting(ctx context.Context, email, family, given string, dob time.Time) (uuid.UUID, bool, error)
	InsertAccount(ctx context.Context, a Account, by uuid.UUID, now, inviteExpires time.Time) error
	UserOfPerson(ctx context.Context, person uuid.UUID) (user uuid.UUID, subject string, err error)
	GrantStudent(ctx context.Context, user, by uuid.UUID, now time.Time) error // the Student role for an existing user
	InsertHistory(ctx context.Context, h History) error
	History(ctx context.Context, student uuid.UUID) ([]History, error)

	InsertCandidate(ctx context.Context, c Candidate) error
	GetCandidate(ctx context.Context, id uuid.UUID, lock bool) (Candidate, error)
	UpdateCandidate(ctx context.Context, c Candidate) error
	ListCandidates(ctx context.Context, f CandidateFilter, limit int) ([]Candidate, error)
	CountCandidates(ctx context.Context, query string) ([]CandidateCount, error)
	ReferencesTaken(ctx context.Context, refs []string) ([]string, error)

	Person(ctx context.Context, id uuid.UUID) (Person, error)
	UpdatePerson(ctx context.Context, p Person) error
	ProgrammesWithStudents(ctx context.Context) ([]uuid.UUID, error)
	List(ctx context.Context, programmes []uuid.UUID, f StudentFilter, limit int) ([]Listed, error)
	CountStudents(ctx context.Context, programmes []uuid.UUID, query string) ([]StudentCount, error)
	UsesFile(ctx context.Context, student, file uuid.UUID) (bool, error)

	InsertRequirement(ctx context.Context, r Requirement, now time.Time) error
	GetRequirement(ctx context.Context, id uuid.UUID, lock bool) (Requirement, error)
	UpdateRequirement(ctx context.Context, r Requirement, now time.Time) error
	Requirements(ctx context.Context, all bool) ([]Requirement, error)
	SubmissionFor(ctx context.Context, student, requirement uuid.UUID) (Submission, bool, error) // locks it
	GetSubmission(ctx context.Context, id uuid.UUID) (Submission, error)                         // locks it
	InsertSubmission(ctx context.Context, d Submission) error
	UpdateSubmission(ctx context.Context, d Submission) error
	SubmissionsOf(ctx context.Context, student uuid.UUID) ([]Submission, error)
	ReviewQueue(ctx context.Context, programmes []uuid.UUID, limit int) ([]QueueItem, error)

	InsertCorrection(ctx context.Context, c Correction) error
	GetCorrection(ctx context.Context, id uuid.UUID) (Correction, error) // locks it
	UpdateCorrection(ctx context.Context, c Correction) error
	Corrections(ctx context.Context, f CorrectionFilter, limit int) ([]Correction, error)
	CountCorrections(ctx context.Context, query string) ([]CorrectionCount, error)

	InsertRequest(ctx context.Context, r StatusRequest) error
	GetRequest(ctx context.Context, id uuid.UUID) (StatusRequest, error) // locks it
	UpdateRequest(ctx context.Context, r StatusRequest) error
	Requests(ctx context.Context, programmes []uuid.UUID, f RequestFilter, limit int) ([]StatusRequest, error)
	CountRequests(ctx context.Context, programmes []uuid.UUID, query string) ([]RequestCount, error)
	RequestsOf(ctx context.Context, student uuid.UUID) ([]StatusRequest, error)
	IDByPerson(ctx context.Context, personID uuid.UUID) (uuid.UUID, error)
	IsEnrolledFor(ctx context.Context, id, yearID uuid.UUID) (bool, error)
	CountCurrentInProgramme(ctx context.Context, programmeID uuid.UUID) (int, error)
	AnyStudents(ctx context.Context) (bool, error)
	Categories(ctx context.Context) ([]string, error)
	Holder(ctx context.Context, id uuid.UUID) (Holder, error)                           // ErrNotFound
	HolderByMatricule(ctx context.Context, matricule string) (uuid.UUID, Holder, error) // ErrNotFound
	EnrolledCounts(ctx context.Context, yearID uuid.UUID) (map[ProgrammeLevel]int, error)
	EnrolledIn(ctx context.Context, yearID, programmeID uuid.UUID, level *int) ([]Row, error)
	EnrolledPage(ctx context.Context, yearID uuid.UUID, q EnrolledQuery) ([]Row, error)
	EnrolledTally(ctx context.Context, yearID uuid.UUID, q EnrolledQuery, started []uuid.UUID) ([]EnrolledCount, error)
	Rows(ctx context.Context, ids []uuid.UUID) ([]Row, error)
	Profiles(ctx context.Context, ids []uuid.UUID) ([]ProfileRow, error)
	Matching(ctx context.Context, yearID uuid.UUID, q MatchQuery) ([]ProfileRow, error)
	CountCurrentByFaculty(ctx context.Context) (map[uuid.UUID]int, error)
	CountInProgrammes(ctx context.Context, programmes []uuid.UUID) (int, error)
}

// Calendar is what student needs from foundation.
type Calendar interface {
	CurrentYearID(ctx context.Context) (uuid.UUID, error)
}

// ProgrammeInfo is what student needs to know about a programme and its faculty.
type ProgrammeInfo struct {
	ID, DepartmentID, FacultyID uuid.UUID
	Code, FacultyCode           string
	Levels                      int
	Active                      bool
}

// Programmes reads the catalogue (M01, M02). Call inside a Tx.
type Programmes interface {
	Programme(ctx context.Context, id uuid.UUID) (ProgrammeInfo, error) // ErrUnknownProgramme
	ActiveByCode(ctx context.Context) (map[string]ProgrammeInfo, error)
}

// Curricula reads approved curriculum versions (M02). Call inside a Tx.
type Curricula interface {
	ForIntake(ctx context.Context, programme uuid.UUID, year int) (uuid.UUID, error) // ErrUnknownCurriculum
	IsApproved(ctx context.Context, programme, version uuid.UUID) (bool, error)
}

// Institution reads the school's matricule format (M01). "" until it is set. Call inside a Tx.
type Institution interface {
	MatriculeFormat(ctx context.Context) (string, error)
}

// Login is what the identity provider holds about a student. The username is the matricule.
type Login struct {
	Username, Email        string
	GivenNames, FamilyName string
	Locale                 string
}

// ErrLoginTaken: the provider already has that username or email.
var ErrLoginTaken = errors.New("student: login already exists at the identity provider")

// Identity is where students sign in (ADR-006). These calls go over the network, so they are
// made outside transactions, and a login is deleted again if saving the record fails.
type Identity interface {
	CreateLogin(ctx context.Context, realm string, l Login) (subject string, err error) // ErrLoginTaken
	SendInvite(ctx context.Context, realm, subject string, lifetime time.Duration) error
	DeleteLogin(ctx context.Context, realm, subject string) error
}

// Files reads the file store (ADR-011). Call inside a Tx.
type Files interface {
	UsableBy(ctx context.Context, file, user uuid.UUID) error
	DownloadURL(ctx context.Context, file uuid.UUID) (string, time.Time, error)
}
