package fee

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// InvoiceRepo loads the Invoice aggregate (store.go).
type InvoiceRepo interface {
	CurrentForStudent(ctx context.Context, studentID, yearID uuid.UUID) (*Invoice, error) // ErrNoInvoice if none
	InvoiceForUpdate(ctx context.Context, id uuid.UUID) (*Invoice, error)                 // locked until the Tx ends; ErrNoInvoice
	SaveAllocations(ctx context.Context, inv *Invoice, added []Allocation) error
}

// StudentDirectory: only what fee uses from lifecycle/student.
type StudentDirectory interface {
	CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error)
	Categories(ctx context.Context) ([]string, error) // the student categories in use (A-09 matrix)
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
	NextStructureNumber(ctx context.Context, s Structure) (int, error)
	UpdateStructure(ctx context.Context, s Structure, contents bool) error // ErrStructureStale unless still at s.Version-1
	DeleteStructure(ctx context.Context, s Structure) error                // drafts only
}
