package fee

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/money"
	"unisys/internal/tenancy"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// InvoiceRepo loads and saves the Invoice aggregate (store.go). Call inside a Tx.
type InvoiceRepo interface {
	CurrentForStudent(ctx context.Context, studentID, yearID uuid.UUID) (*Invoice, error) // ErrNoInvoice if none
	ForStudentYearForUpdate(ctx context.Context, studentID, yearID uuid.UUID) (*Invoice, error)
	Invoice(ctx context.Context, id uuid.UUID) (*Invoice, error)          // not locked; ErrNoInvoice
	InvoiceForUpdate(ctx context.Context, id uuid.UUID) (*Invoice, error) // locked until the Tx ends; ErrNoInvoice
	SaveAllocations(ctx context.Context, inv *Invoice, added []Allocation) error
	InsertInvoice(ctx context.Context, inv *Invoice) error // ErrInvoiceExists for the same student, year and kind
	// SaveInvoice appends the new lines and allocations, records instalments marked overdue,
	// and writes status, credited and version (optimistic: still at inv.Version-1 unless unchanged).
	SaveInvoice(ctx context.Context, inv *Invoice, change InvoiceChange) error
	OverdueCandidates(ctx context.Context, today time.Time) ([]uuid.UUID, error) // open invoices with an instalment due before today
	YearInvoices(ctx context.Context, yearID uuid.UUID) ([]InvoiceHead, error)   // every invoice of a year, loaded
}

// InvoiceChange is what one write added to an invoice.
type InvoiceChange struct {
	Lines       []Line
	Allocations []Allocation
	Overdue     []int // instalments now announced overdue
}

// InvoiceHead is an invoice with the structure key it was issued from.
type InvoiceHead struct {
	Invoice     *Invoice
	ProgrammeID uuid.UUID
	Level       int
	Category    string
}

// CreditEntry is one row of the student_credits ledger.
type CreditEntry struct {
	ID        uuid.UUID
	StudentID uuid.UUID
	Amount    money.XAF // + credit, − used
	Kind      string    // overpayment, invoice_excess, applied
	SourceRef string
	InvoiceID *uuid.UUID
	CreatedAt time.Time
}

// Credit ledger kinds.
const (
	CreditOverpayment   = "overpayment"
	CreditInvoiceExcess = "invoice_excess"
	CreditApplied       = "applied"
)

// CreditRepo is the append-only credit ledger. Call inside a Tx.
type CreditRepo interface {
	LockCredit(ctx context.Context, studentID uuid.UUID) error // serialises use of one student's credit
	CreditBalance(ctx context.Context, studentID uuid.UUID) (money.XAF, error)
	CreditBalances(ctx context.Context, studentIDs []uuid.UUID) (map[uuid.UUID]money.XAF, error)
	CreditEntries(ctx context.Context, studentID uuid.UUID) ([]CreditEntry, error)
	InsertCredit(ctx context.Context, e CreditEntry) (bool, error) // false: this kind and source_ref is already there
}

// Gap is a student enrolment found no published structure for.
type Gap struct {
	StudentID   uuid.UUID
	YearID      uuid.UUID
	ProgrammeID uuid.UUID
	Level       int
	Category    string
	Reason      string
	RecordedAt  time.Time
}

// GapRepo keeps the students without an invoice. Call inside a Tx.
type GapRepo interface {
	RecordGap(ctx context.Context, g Gap) error
	DeleteGap(ctx context.Context, studentID, yearID uuid.UUID) error
	ListGaps(ctx context.Context, yearID uuid.UUID) ([]Gap, error)
}

// WaiverFilter narrows a list of waivers; empty means any.
type WaiverFilter struct {
	Status    *WaiverStatus
	InvoiceID *uuid.UUID
	StudentID *uuid.UUID
}

// WaiverRepo persists waivers. Call inside a Tx.
type WaiverRepo interface {
	InsertWaiver(ctx context.Context, w Waiver) error
	GetWaiver(ctx context.Context, id uuid.UUID, lock bool) (Waiver, error) // ErrWaiverNotFound
	UpdateWaiver(ctx context.Context, w Waiver) error                       // ErrWaiverStale unless still at w.Version-1
	ListWaivers(ctx context.Context, f WaiverFilter, limit int) ([]Waiver, error)
}

// SchemeRepo persists scholarship schemes. Call inside a Tx.
type SchemeRepo interface {
	InsertScheme(ctx context.Context, s Scheme) error                       // ErrSchemeExists for a code in use
	GetScheme(ctx context.Context, id uuid.UUID, lock bool) (Scheme, error) // ErrSchemeNotFound
	UpdateScheme(ctx context.Context, s Scheme) error                       // ErrSchemeStale unless still at s.Version-1
	ListSchemes(ctx context.Context, status *SchemeStatus) ([]Scheme, error)
}

// AwardFilter narrows a list of awards; empty means any.
type AwardFilter struct {
	SchemeID     *uuid.UUID
	NominationID *uuid.UUID
	YearID       *uuid.UUID
	StudentID    *uuid.UUID
	Statuses     []AwardStatus
}

// SchemeSpend is what a scheme has given (approved, not revoked) and has waiting (nominated) in a year.
type SchemeSpend struct {
	Spent, Pending  money.XAF
	Recipients, Nom int
}

// AwardRepo persists nominations and awards. Call inside a Tx.
type AwardRepo interface {
	InsertNomination(ctx context.Context, n Nomination) error
	GetNomination(ctx context.Context, id uuid.UUID) (Nomination, error) // ErrAwardNotFound
	ListNominations(ctx context.Context, ids []uuid.UUID) ([]Nomination, error)
	InsertAward(ctx context.Context, a Award) error                       // ErrAwardExists: already nominated or awarded for the year
	GetAward(ctx context.Context, id uuid.UUID, lock bool) (Award, error) // ErrAwardNotFound
	UpdateAward(ctx context.Context, a Award) error                       // ErrSchemeStale unless still at a.Version-1
	ListAwards(ctx context.Context, f AwardFilter, limit int) ([]Award, error)
	SchemeSpend(ctx context.Context, yearID uuid.UUID) (map[uuid.UUID]SchemeSpend, error)
}

// StudentDirectory: only what fee uses from lifecycle/student.
type StudentDirectory interface {
	CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error)
	Categories(ctx context.Context) ([]string, error) // the student categories in use (A-09 matrix)
	Profile(ctx context.Context, id uuid.UUID) (StudentProfile, error)
	Profiles(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]StudentProfile, error)
	// Matching lists active students enrolled in the current year who meet e (CGPA aside).
	Matching(ctx context.Context, e Eligibility, limit int) ([]StudentProfile, error)
}

// RoleCatalogue: whether a role key exists (foundation/roles), for who may lift a fee hold.
type RoleCatalogue interface {
	RoleExists(key string) bool
}

// Tenants lists the schools with a module switched on, for the daily job.
type Tenants interface {
	WithModule(ctx context.Context, code string) ([]tenancy.Tenant, error)
}

// ActiveHold is fee's view of a hold.
type ActiveHold struct {
	Kind       string
	SourceType string
	SourceRef  string
	Since      time.Time
}

// HoldReader: what fee uses from finance/hold.
type HoldReader interface {
	ListActive(ctx context.Context, studentID uuid.UUID) ([]ActiveHold, error)
}

// AcademicYear is fee's view of the calendar's year.
type AcademicYear struct {
	ID   uuid.UUID
	Code string
}

// CalendarReader: what fee uses from foundation/calendar.
type CalendarReader interface {
	CurrentYear(ctx context.Context) (AcademicYear, error)
	Today(ctx context.Context) time.Time
	Year(ctx context.Context, id uuid.UUID) (StructureYear, error) // ErrUnknownYear
}

// ProgrammeReader: what fee structures use from foundation/programme. Call inside a Tx.
type ProgrammeReader interface {
	Programme(ctx context.Context, id uuid.UUID) (StructureProgramme, error) // ErrUnknownProgramme
	ActiveProgrammes(ctx context.Context) ([]StructureProgramme, error)      // by code
}

// StructureFilter narrows a list of fee structures; nil means any.
type StructureFilter struct {
	YearID, ProgrammeID *uuid.UUID
	Level               *int
	Category            *string
	Status              *StructureStatus
}

// StructureRepo persists fee structures with their items and instalments (store.go). Call inside a Tx.
type StructureRepo interface {
	InsertStructure(ctx context.Context, s Structure) error                       // ErrStructureExists when a draft is already open
	GetStructure(ctx context.Context, id uuid.UUID, lock bool) (Structure, error) // ErrStructureNotFound
	ListStructures(ctx context.Context, f StructureFilter, limit int) ([]Structure, error)
	PublishedStructure(ctx context.Context, s Structure) (*Structure, error) // the one in force for s's key, locked; nil if none
	PublishedFor(ctx context.Context, s Structure) (*Structure, error)       // the same, not locked (reads)
	NextStructureNumber(ctx context.Context, s Structure) (int, error)
	UpdateStructure(ctx context.Context, s Structure, contents bool) error // ErrStructureStale unless still at s.Version-1
	DeleteStructure(ctx context.Context, s Structure) error                // drafts only
}
