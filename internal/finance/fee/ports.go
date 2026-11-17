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
}

// StudentDirectory: only what fee uses from lifecycle/student.
type StudentDirectory interface {
	CurrentFor(ctx context.Context, personID uuid.UUID) (uuid.UUID, error)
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
}
