package hold

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/tenancy"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

type Store interface {
	ListActive(ctx context.Context, studentID uuid.UUID) ([]Hold, error)
	ForStudent(ctx context.Context, studentID uuid.UUID) ([]Hold, error)                   // active first, then lifted, newest first
	Get(ctx context.Context, id uuid.UUID) (Hold, error)                                   // ErrNotFound
	GetForUpdate(ctx context.Context, id uuid.UUID) (Hold, error)                          // ErrNotFound; locked until the Tx ends
	ActiveFromInvoice(ctx context.Context, studentID, invoiceID uuid.UUID) ([]Hold, error) // locked until the Tx ends
	ActiveFeeHolds(ctx context.Context) ([]Hold, error)                                    // every active system fee hold
	Insert(ctx context.Context, h Hold) (bool, error)                                      // false: (student, kind, source) already has an active hold
	Lift(ctx context.Context, h Hold) error                                                // h lifted, Version already bumped; ErrStaleVersion
	Expired(ctx context.Context, today time.Time) ([]uuid.UUID, error)                     // active holds whose until is before today
	List(ctx context.Context, f StoreFilter, limit int) ([]Hold, error)                    // active first, then lifted, newest first
}

// StoreFilter is what List filters in SQL.
type StoreFilter struct {
	Kind       *Kind
	Block      *Block
	BySystem   *bool       // true: placed by the system; false: by staff
	StudentIDs []uuid.UUID // nil: any student
}

// StudentRow is what the hold lists show about a student.
type StudentRow struct {
	ID, ProgrammeID, FacultyID uuid.UUID
	Matricule, Name            string
	Level                      int
}

// Students is what hold reads from lifecycle/student.
type Students interface {
	CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error) // student.not_found
	Rows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]StudentRow, error)
	Search(ctx context.Context, q string, limit int) ([]StudentRow, error) // matricule prefix or part of a name
}

// Staff names the people who placed or lifted holds.
type Staff interface {
	Names(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error) // unknown users left out
}

// Calendar is the school's date.
type Calendar interface {
	Today(ctx context.Context) time.Time
}

// Roles are the caller's roles (access.CallerRoles): all stands for every role.
type Roles interface {
	Caller(ctx context.Context) (roles []string, all bool, err error)
}

// Tenants lists the schools with a module switched on, for the jobs.
type Tenants interface {
	WithModule(ctx context.Context, code string) ([]tenancy.Tenant, error)
}

// OverdueInstalment is one instalment fee counts as overdue today: exactly the fields of
// finance.InstalmentOverdue.v1 (LLD M17 § 10.3).
type OverdueInstalment struct {
	InvoiceID, StudentID uuid.UUID
	Seq                  int
	DueOn                time.Time
	Remaining            int64
	Blocks               []string
	LiftRoles            []string
}

// OverdueReader is fee's read side the nightly reconcile recomputes fee holds from (implemented
// in internal/server/adapter). Hold reads nothing else from fee.
type OverdueReader interface {
	Overdue(ctx context.Context) ([]OverdueInstalment, error)
}
