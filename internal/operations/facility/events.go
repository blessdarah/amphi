package facility

import (
	"time"

	"github.com/google/uuid"

	"unisys/internal/audit"
)

// ---------- events (outbox) ----------

const (
	EventVenueChanged   = "operations.VenueChanged.v1"   // added, edited, out of or back in service, archived
	EventBookingChanged = "operations.BookingChanged.v1" // requested, booked, refused, cancelled
	EventTicketChanged  = "operations.TicketChanged.v1"  // reported, assigned, started, done, reopened, closed
)

var EventTypes = []string{EventVenueChanged, EventBookingChanged, EventTicketChanged}

// VenueChanged is published for every change to a venue.
type VenueChanged struct {
	VenueID uuid.UUID   `json:"venueId"`
	Code    string      `json:"code"`
	Status  VenueStatus `json:"status"`
	Version int         `json:"version"`
}

func (e VenueChanged) EventType() string      { return EventVenueChanged }
func (e VenueChanged) AggregateID() uuid.UUID { return e.VenueID }

// BookingChanged is published for every change to a booking. The booker hears of it (M28).
type BookingChanged struct {
	BookingID uuid.UUID     `json:"bookingId"`
	VenueID   uuid.UUID     `json:"venueId"`
	Reference string        `json:"reference"`
	Status    BookingStatus `json:"status"`
	BookedBy  uuid.UUID     `json:"bookedBy"`
	Start     time.Time     `json:"start"`
	End       time.Time     `json:"end"`
	Version   int           `json:"version"`
}

func (e BookingChanged) EventType() string      { return EventBookingChanged }
func (e BookingChanged) AggregateID() uuid.UUID { return e.BookingID }

// TicketChanged is published for every change to a ticket. The reporter hears of it (M28).
type TicketChanged struct {
	TicketID   uuid.UUID    `json:"ticketId"`
	Reference  string       `json:"reference"`
	VenueID    *uuid.UUID   `json:"venueId,omitempty"`
	Status     TicketStatus `json:"status"`
	Priority   Priority     `json:"priority"`
	ReportedBy uuid.UUID    `json:"reportedBy"`
	Version    int          `json:"version"`
}

func (e TicketChanged) EventType() string      { return EventTicketChanged }
func (e TicketChanged) AggregateID() uuid.UUID { return e.TicketID }

// ---------- audit ----------

const (
	AuditVenueAdd        audit.Action = "facilities.venue.add"
	AuditVenueEdit       audit.Action = "facilities.venue.edit"
	AuditVenueOut        audit.Action = "facilities.venue.out_of_service"
	AuditVenueBack       audit.Action = "facilities.venue.back_in_service"
	AuditVenueArchive    audit.Action = "facilities.venue.archive"
	AuditBook            audit.Action = "facilities.booking.book"
	AuditBookingApprove  audit.Action = "facilities.booking.approve"
	AuditBookingRefuse   audit.Action = "facilities.booking.refuse"
	AuditBookingCancel   audit.Action = "facilities.booking.cancel"
	AuditTicketReport    audit.Action = "facilities.ticket.report"
	AuditTicketAssign    audit.Action = "facilities.ticket.assign"
	AuditTicketStart     audit.Action = "facilities.ticket.start"
	AuditTicketDone      audit.Action = "facilities.ticket.done"
	AuditTicketReopen    audit.Action = "facilities.ticket.reopen"
	AuditTicketClose     audit.Action = "facilities.ticket.close"
	AuditTechnicianAdd   audit.Action = "facilities.technician.add"
	AuditTechnicianLeave audit.Action = "facilities.technician.deactivate"
)
