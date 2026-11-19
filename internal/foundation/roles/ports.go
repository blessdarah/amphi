package roles

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// Times are the api's clock (it stamps valid_from and revocations), never the database's now().

// Store persists role assignments and reads the people they go to (store.go). Call inside a Tx.
type Store interface {
	Insert(ctx context.Context, a Assignment) error
	Get(ctx context.Context, id uuid.UUID) (Assignment, error)                         // ErrNotFound
	GetForUpdate(ctx context.Context, id uuid.UUID) (Assignment, error)                // locks the row until the Tx ends
	List(ctx context.Context, f Filter, at time.Time, limit int) ([]Assignment, error) // states as of at
	Update(ctx context.Context, a Assignment) error                                    // ErrStaleVersion unless the row is still at a.Version-1
	// CountOtherCurrentHolders counts people other than this assignment who hold role right now.
	CountOtherCurrentHolders(ctx context.Context, role string, except uuid.UUID, at time.Time) (int, error)
	// Overlaps reports whether the user already holds this role over this scope for part of the period.
	Overlaps(ctx context.Context, a Assignment) (bool, error)
	User(ctx context.Context, id uuid.UUID) (Person, error) // ErrUnknownUser
	Users(ctx context.Context, query string, after *uuid.UUID, limit int) ([]Person, error)
	// Holders and Summary are the directory's read model (directory.go).
	Holders(ctx context.Context, f Filter, at time.Time, limit int) ([]Holder, error)
	Summary(ctx context.Context, at time.Time) (holders map[string]int, last map[string]Change, err error)
	// Head appointments (appointments.go).
	InsertAppointment(ctx context.Context, a Appointment) error                     // ErrAppointmentWaiting when one already waits for the post
	GetAppointmentForUpdate(ctx context.Context, id uuid.UUID) (Appointment, error) // ErrAppointmentNotFound
	UpdateAppointment(ctx context.Context, a Appointment) error                     // ErrStaleVersion unless still at a.Version-1
	Appointments(ctx context.Context, f AppointmentFilter, limit int) ([]Appointment, error)
	// PostTaken reports whether anyone holds role over unit for part of the term.
	PostTaken(ctx context.Context, role string, unit uuid.UUID, from time.Time, to *time.Time) (bool, error)
	CurrentHeads(ctx context.Context, at time.Time) ([]Head, error) // Deans and heads of department at at
}

// Person is someone with an account, as far as appointing them goes.
type Person struct {
	UserID     uuid.UUID
	PersonID   uuid.UUID
	GivenNames string
	FamilyName string
	Active     bool // invited or active: can be given roles
}

// Units answers what kind of org unit an id is (M01).
type Units interface {
	// ActiveUnitScope returns the role scope an active unit can carry: faculty for a faculty
	// or school, department for a department; false when it isn't an active unit of those kinds.
	ActiveUnitScope(ctx context.Context, id uuid.UUID) (Scope, bool, error)
}
