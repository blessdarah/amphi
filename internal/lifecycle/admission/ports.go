package admission

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"unisys/internal/tenancy"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// QueueFilter narrows the review queue. Empty fields match everything.
type QueueFilter struct {
	IntakeID    uuid.UUID
	Statuses    []Status
	Programmes  []uuid.UUID // the reader's scope: applications with a choice in one of them (nil: all)
	ProgrammeID *uuid.UUID
	Route       *Route
	MinScore    *float64
	FeePaid     *bool
	Flagged     *bool
	Query       string // number prefix or part of the name
	After       string // the last number of the previous page (the API's keyset)
	Offset      int
}

// Store persists intakes, applicants, applications, lists and offers (store.go). Call inside a Tx.
type Store interface {
	InsertIntake(ctx context.Context, in Intake) error                      // ErrCodeTaken
	GetIntake(ctx context.Context, id uuid.UUID, lock bool) (Intake, error) // ErrIntakeNotFound
	ListIntakes(ctx context.Context, status *IntakeStatus) ([]Intake, error)
	UpdateIntake(ctx context.Context, in Intake) error // with its programmes; ErrStale unless still at in.Version-1
	DeleteIntake(ctx context.Context, in Intake) error // a draft at in.Version
	IntakesDue(ctx context.Context, today time.Time) ([]uuid.UUID, error)

	ApplicantEmailTaken(ctx context.Context, email string) (bool, error)
	InsertApplicant(ctx context.Context, ap Applicant, subject string, inviteExpires time.Time) error // person, user, role, applicant
	GetApplicant(ctx context.Context, person uuid.UUID) (Applicant, error)                            // ErrNotApplicant
	UpdateApplicant(ctx context.Context, ap Applicant) error
	PersonOfUser(ctx context.Context, user uuid.UUID) (uuid.UUID, error)

	NextNumber(ctx context.Context, year int) (int64, error)
	InsertApplication(ctx context.Context, a Application) error                       // ErrAlreadyApplied
	GetApplication(ctx context.Context, id uuid.UUID, lock bool) (Application, error) // with choices and documents
	UpdateApplication(ctx context.Context, a Application) error                       // with choices and documents; ErrStale
	ApplicationsOf(ctx context.Context, person uuid.UUID) ([]Application, error)
	Queue(ctx context.Context, f QueueFilter, limit int) ([]Application, error)
	IntakeApplications(ctx context.Context, intake uuid.UUID) ([]Application, error) // past draft
	ApplicationsByNumber(ctx context.Context, intake uuid.UUID, numbers []string) ([]Application, error)
	NeedsInfoDue(ctx context.Context, now time.Time) ([]uuid.UUID, error)

	GetList(ctx context.Context, intake, faculty uuid.UUID, lock bool) (AdmissionList, bool, error)
	Lists(ctx context.Context, intake uuid.UUID) ([]AdmissionList, error)
	InsertList(ctx context.Context, l AdmissionList) error
	UpdateList(ctx context.Context, l AdmissionList) error // ErrStale

	InsertOffer(ctx context.Context, o Offer) error // ErrNoPlaces when the application already has a live offer
	GetOffer(ctx context.Context, id uuid.UUID, lock bool) (Offer, error)
	UpdateOffer(ctx context.Context, o Offer) error // ErrStale
	OffersOf(ctx context.Context, applications []uuid.UUID) ([]Offer, error)
	OffersOfIntake(ctx context.Context, intake uuid.UUID) ([]Offer, error)
	OffersDue(ctx context.Context, now time.Time) ([]uuid.UUID, error)
	LockProgramme(ctx context.Context, intake, programme uuid.UUID) error
}

// ProgrammeInfo is what admissions needs to know about a programme and its faculty (M01, M02).
type ProgrammeInfo struct {
	ID, DepartmentID, FacultyID uuid.UUID
	Code, NameEN, NameFR        string
	FacultyCode                 string
	Active                      bool
}

// Programmes reads the catalogue. Call inside a Tx.
type Programmes interface {
	Programme(ctx context.Context, id uuid.UUID) (ProgrammeInfo, error) // ErrUnknownProgramme
}

// Calendar is what admissions reads from the academic calendar (M01). Call inside a Tx.
type Calendar interface {
	Today(ctx context.Context) time.Time                        // in the school's time zone
	YearStart(ctx context.Context, year uuid.UUID) (int, error) // ErrUnknownYear; 2026 for 2026/27
}

// Login is what the identity provider holds about an applicant. The username is the email.
type Login struct {
	Username, Email        string
	GivenNames, FamilyName string
	Locale                 string
}

// ErrLoginTaken: the provider already has that username or email.
var ErrLoginTaken = errors.New("admission: login already exists at the identity provider")

// Identity is where applicants sign in (ADR-006). Network calls: made outside transactions,
// and a login is deleted again if saving the account fails.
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

// Deans says who is the Dean of a faculty today (M04), for the list's notification. Call inside a Tx.
type Deans interface {
	DeanOf(ctx context.Context, faculty uuid.UUID) (user uuid.UUID, ok bool, err error)
}

// Tenants lists the schools with a module switched on, for the jobs.
type Tenants interface {
	WithModule(ctx context.Context, code string) ([]tenancy.Tenant, error)
}
