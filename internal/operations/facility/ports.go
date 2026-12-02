package facility

import (
	"context"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
)

type Tx interface {
	Tx(ctx context.Context, fn func(context.Context) error) error
	ReadTx(ctx context.Context, fn func(context.Context) error) error
}

// VenueFilter narrows the register. Nil Status: every venue but the archived ones.
type VenueFilter struct {
	Status   *VenueStatus
	CampusID *uuid.UUID
}

// BookingFilter narrows bookings. Zero times: no bound.
type BookingFilter struct {
	Status   []BookingStatus
	VenueID  *uuid.UUID
	BookedBy *uuid.UUID
	From, To time.Time // bookings that end after From and start before To
}

// TicketFilter narrows tickets.
type TicketFilter struct {
	Status     []TicketStatus
	ReportedBy *uuid.UUID
	VenueID    *uuid.UUID
}

// Store persists venues, bookings, technicians and tickets (store.go). Call inside a Tx.
type Store interface {
	InsertVenue(ctx context.Context, v Venue) error // ErrCodeTaken
	GetVenue(ctx context.Context, id uuid.UUID) (Venue, error)
	GetVenueForUpdate(ctx context.Context, id uuid.UUID) (Venue, error)
	ListVenues(ctx context.Context, f VenueFilter) ([]Venue, error) // by code
	UpdateVenue(ctx context.Context, v Venue) error                 // ErrStaleVersion unless still at v.Version-1

	InsertBooking(ctx context.Context, b Booking) error
	GetBooking(ctx context.Context, id uuid.UUID) (Booking, error)
	GetBookingForUpdate(ctx context.Context, id uuid.UUID) (Booking, error)
	ListBookings(ctx context.Context, f BookingFilter, limit int) ([]Booking, error) // by start
	LockBookings(ctx context.Context, venue uuid.UUID) error                         // serialises bookings of one venue
	UpdateBooking(ctx context.Context, b Booking) error

	InsertTechnician(ctx context.Context, t Technician) error
	ListTechnicians(ctx context.Context, activeOnly bool) ([]Technician, error) // by name
	GetTechnician(ctx context.Context, id uuid.UUID) (Technician, error)
	SetTechnicianActive(ctx context.Context, id uuid.UUID, active bool) error

	InsertTicket(ctx context.Context, t Ticket) error
	GetTicket(ctx context.Context, id uuid.UUID) (Ticket, error)
	GetTicketForUpdate(ctx context.Context, id uuid.UUID) (Ticket, error)
	ListTickets(ctx context.Context, f TicketFilter, limit int) ([]Ticket, error) // newest first
	UpdateTicket(ctx context.Context, t Ticket) error

	NextNumber(ctx context.Context, prefix string, year int) (int, error)
}

// Campus is a campus a venue can be on (M01).
type Campus struct {
	ID             uuid.UUID
	Code           string
	NameEN, NameFR string
}

// Campuses reads the school's campuses (M01). Call inside a Tx.
type Campuses interface {
	Active(ctx context.Context) ([]Campus, error)
}

// Unit is a faculty or department that can own a venue (M01).
type Unit struct {
	ID             uuid.UUID
	Code           string
	NameEN, NameFR string
	ParentID       *uuid.UUID
}

// Units names org units and walks up the tree (M01). Call inside a Tx.
type Units interface {
	Units(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Unit, error)
	Active(ctx context.Context) ([]Unit, error) // faculties and departments, by code
}

// People names users (bookers, reporters) from their person record (M04). Call inside a Tx.
type People interface {
	Names(ctx context.Context, users []uuid.UUID) (map[uuid.UUID]string, error)
}

// Assignments are the caller's roles with their scope, for the owning unit's free booking
// (access.CallerAssignments). Call inside a Tx.
type Assignments func(ctx context.Context) ([]access.Assignment, bool, error)

// Clock is the time.
type Clock interface{ Now() time.Time }
