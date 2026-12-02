// Package facility is M26 Facilities & venues, first slice (Admin Flows A-37, Lecturer Flows
// L-04, State Machines 8.3 and 8.4): the Facilities office's venue register; bookings of a
// venue for a session outside the timetable, made straight away or approved by the office when
// the venue needs it (approving one refuses the requests it overlaps); and maintenance
// tickets, reported by staff and assigned to a technician. The asset register comes later, and
// timetabling (M09) doesn't read the register yet.
package facility

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// ---------- venues ----------

// Kind of venue.
type Kind string

const (
	KindLectureHall Kind = "lecture_hall"
	KindClassroom   Kind = "classroom"
	KindLab         Kind = "lab"
	KindHall        Kind = "hall"
	KindMeetingRoom Kind = "meeting_room"
	KindSports      Kind = "sports"
)

var Kinds = []Kind{KindLectureHall, KindClassroom, KindLab, KindHall, KindMeetingRoom, KindSports}

func (k Kind) Valid() bool { return slices.Contains(Kinds, k) }

// VenueStatus of a venue in the register.
type VenueStatus string

const (
	VenueInUse        VenueStatus = "in_use"
	VenueOutOfService VenueStatus = "out_of_service" // under repair: no new bookings
	VenueArchived     VenueStatus = "archived"
)

// Equipment a venue can have; anything else is typed as it is.
var Equipment = []string{"projector", "pcs", "whiteboard", "ac", "pa", "stage", "fume_hoods"}

const (
	MaxSeats     = 5000
	MaxName      = 120
	MaxBuilding  = 120
	MaxEquipment = 12
	MaxReason    = 500
	MaxPurpose   = 200
	MaxProblem   = 160
	MaxDetail    = 2000
	MaxNote      = 500
	MaxHours     = 14 // a booking is for a session: one day at most
	MaxAhead     = 365 * 24 * time.Hour
	CloseAfter   = 7 * 24 * time.Hour // a done ticket closes by itself after this (State Machines 8.4)
)

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{1,19}$`)

// Venue is a room, lab or hall in the register.
type Venue struct {
	ID               uuid.UUID
	Code             string
	NameEN, NameFR   string
	Kind             Kind
	CampusID         uuid.UUID
	Building         string
	Seats            int
	Equipment        []string
	NeedsApproval    bool
	OwnerUnitID      *uuid.UUID
	OwnerBooksFreely bool // the owning unit's staff book without approval
	Status           VenueStatus
	OutReason        string
	OutTicketID      *uuid.UUID
	Version          int
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Name is the venue's name in a language, falling back to the other.
func (v Venue) Name(lang string) string {
	if lang == "fr" && v.NameFR != "" || v.NameEN == "" {
		return v.NameFR
	}
	return v.NameEN
}

// VenueInput is what is typed for a venue.
type VenueInput struct {
	Code             string
	NameEN, NameFR   string
	Kind             Kind
	CampusID         uuid.UUID
	Building         string
	Seats            int
	Equipment        []string
	NeedsApproval    bool
	OwnerUnitID      *uuid.UUID
	OwnerBooksFreely bool
}

var (
	ErrNotFound       = apperr.NotFound("facilities.not_found")
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
	ErrCodeTaken      = apperr.Conflict("facilities.code_taken")
	ErrUnknownCampus  = apperr.Invalid("facilities.unknown_campus", nil)
	ErrUnknownUnit    = apperr.Invalid("facilities.unknown_unit", nil)
	ErrNotBookable    = apperr.Conflict("facilities.not_bookable")      // out of service or archived
	ErrClash          = apperr.Conflict("facilities.clash")             // overlaps a booking the venue already has
	ErrOverCapacity   = apperr.Invalid("facilities.over_capacity", nil) // more people than seats
	ErrInPast         = apperr.Invalid("facilities.in_past", nil)
	ErrNotYours       = apperr.Forbidden()
	ErrStarted        = apperr.Conflict("facilities.started") // a booking that has begun can't be cancelled
	ErrUnknownTech    = apperr.Invalid("facilities.unknown_technician", nil)
	ErrHasBookings    = apperr.Conflict("facilities.has_bookings") // archiving a venue with bookings to come
	ErrReopenWithheld = apperr.Conflict("facilities.closed")       // a closed ticket can't be reopened
	ErrNotReporter    = apperr.Forbidden()
)

// ErrorCodes are this package's error codes (the i18n catalogue has a message for each).
var ErrorCodes = []string{"facilities.not_found", "facilities.code_taken", "facilities.unknown_campus", "facilities.unknown_unit",
	"facilities.not_bookable", "facilities.clash", "facilities.over_capacity", "facilities.in_past", "facilities.started",
	"facilities.unknown_technician", "facilities.has_bookings", "facilities.closed", "facilities.wrong_status"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have any, allowed ...any) error {
	return &apperr.Error{Code: "facilities.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": allowed}}
}

func tooLong(s string, n int) bool { return len([]rune(s)) > n }

// NewVenue checks a venue before it joins the register.
func NewVenue(in VenueInput, now time.Time) (Venue, error) {
	v := Venue{Status: VenueInUse, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := v.apply(in); err != nil {
		return Venue{}, err
	}
	return v, nil
}

// Edit changes what the register says about a venue; its code stays.
func (v *Venue) Edit(in VenueInput, now time.Time) error {
	if v.Status == VenueArchived {
		return wrongStatus(v.Status, VenueInUse, VenueOutOfService)
	}
	in.Code = v.Code
	if err := v.apply(in); err != nil {
		return err
	}
	v.UpdatedAt = now
	v.Version++
	return nil
}

func (v *Venue) apply(in VenueInput) error {
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	nameEN, nameFR := strings.TrimSpace(in.NameEN), strings.TrimSpace(in.NameFR)
	building := strings.TrimSpace(in.Building)
	var equipment []string
	for _, e := range in.Equipment {
		e = strings.TrimSpace(e)
		if e != "" && !slices.Contains(equipment, e) {
			equipment = append(equipment, e)
		}
	}
	switch {
	case !codePattern.MatchString(code):
		return invalid("code", "pattern")
	case nameEN == "" && nameFR == "":
		return invalid("name", "required")
	case tooLong(nameEN, MaxName) || tooLong(nameFR, MaxName):
		return invalid("name", "max")
	case !in.Kind.Valid():
		return invalid("kind", "enum")
	case in.CampusID == uuid.Nil:
		return invalid("campusId", "required")
	case tooLong(building, MaxBuilding):
		return invalid("building", "max")
	case in.Seats < 1 || in.Seats > MaxSeats:
		return invalid("seats", "range")
	case len(equipment) > MaxEquipment:
		return invalid("equipment", "max")
	case in.OwnerBooksFreely && in.OwnerUnitID == nil:
		return invalid("ownerBooksFreely", "needs_owner")
	}
	if nameEN == "" {
		nameEN = nameFR
	}
	if nameFR == "" {
		nameFR = nameEN
	}
	v.Code, v.NameEN, v.NameFR, v.Kind, v.CampusID, v.Building = code, nameEN, nameFR, in.Kind, in.CampusID, building
	v.Seats, v.Equipment, v.NeedsApproval, v.OwnerUnitID, v.OwnerBooksFreely = in.Seats, equipment, in.NeedsApproval, in.OwnerUnitID, in.OwnerBooksFreely
	return nil
}

// TakeOutOfService stops new bookings while the venue is repaired; ticket is the repair, if any.
func (v *Venue) TakeOutOfService(reason string, ticket *uuid.UUID, now time.Time) error {
	if v.Status != VenueInUse {
		return wrongStatus(v.Status, VenueInUse)
	}
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return invalid("reason", "required")
	case tooLong(reason, MaxReason):
		return invalid("reason", "max")
	}
	v.Status, v.OutReason, v.OutTicketID, v.UpdatedAt = VenueOutOfService, reason, ticket, now
	v.Version++
	return nil
}

// BackInService takes bookings again.
func (v *Venue) BackInService(now time.Time) error {
	if v.Status != VenueOutOfService {
		return wrongStatus(v.Status, VenueOutOfService)
	}
	v.Status, v.OutReason, v.OutTicketID, v.UpdatedAt = VenueInUse, "", nil, now
	v.Version++
	return nil
}

// Archive takes a venue off the register (it stays in history). The service refuses it while
// bookings are to come.
func (v *Venue) Archive(now time.Time) error {
	if v.Status == VenueArchived {
		return wrongStatus(v.Status, VenueInUse, VenueOutOfService)
	}
	v.Status, v.UpdatedAt = VenueArchived, now
	v.Version++
	return nil
}

// ---------- bookings (State Machines 8.3) ----------

// BookingStatus of a booking. "Used" isn't stored: a booked booking whose end has passed.
type BookingStatus string

const (
	BookingRequested BookingStatus = "requested" // the venue needs approval: waiting for the office
	BookingBooked    BookingStatus = "booked"
	BookingRefused   BookingStatus = "refused"
	BookingCancelled BookingStatus = "cancelled"
)

// Booking is a venue held for a session outside the timetable.
type Booking struct {
	ID, VenueID uuid.UUID
	Reference   string
	Start, End  time.Time
	Purpose     string
	People      int
	Status      BookingStatus
	BookedBy    uuid.UUID
	BookedAt    time.Time
	DecidedBy   *uuid.UUID
	DecidedAt   *time.Time
	Reason      string
	Version     int
}

// Used: booked and over.
func (b Booking) Used(now time.Time) bool { return b.Status == BookingBooked && !b.End.After(now) }

// Holds: the booking keeps the venue for its times (booked, or waiting for approval).
func (b Booking) Holds() bool { return b.Status == BookingBooked || b.Status == BookingRequested }

// Overlaps: the two time ranges share a moment (one ending as the other starts doesn't count).
func (b Booking) Overlaps(start, end time.Time) bool {
	return b.Start.Before(end) && start.Before(b.End)
}

// BookingInput is what a booker asks for.
type BookingInput struct {
	VenueID    uuid.UUID
	Start, End time.Time
	Purpose    string
	People     int
}

// NewBooking checks a booking of v at now. direct: the booker may take the venue without
// approval (it needs none, or they belong to the owning unit and it lets them).
func NewBooking(v Venue, in BookingInput, direct bool, now time.Time) (Booking, error) {
	purpose := strings.TrimSpace(in.Purpose)
	switch {
	case v.Status != VenueInUse:
		return Booking{}, ErrNotBookable
	case !in.End.After(in.Start):
		return Booking{}, invalid("end", "after_start")
	case in.End.Sub(in.Start) > MaxHours*time.Hour:
		return Booking{}, invalid("end", "max_hours")
	case !in.Start.After(now):
		return Booking{}, ErrInPast
	case in.Start.Sub(now) > MaxAhead:
		return Booking{}, invalid("start", "too_far")
	case purpose == "":
		return Booking{}, invalid("purpose", "required")
	case tooLong(purpose, MaxPurpose):
		return Booking{}, invalid("purpose", "max")
	case in.People < 1:
		return Booking{}, invalid("people", "range")
	case in.People > v.Seats:
		return Booking{}, &apperr.Error{Code: "facilities.over_capacity", Status: 422, Params: map[string]any{"seats": v.Seats}}
	}
	b := Booking{VenueID: v.ID, Start: in.Start, End: in.End, Purpose: purpose, People: in.People, Status: BookingRequested, BookedAt: now, Version: 1}
	if direct {
		b.Status = BookingBooked
	}
	return b, nil
}

// Clashes: a booking the venue already has takes these times. Requests don't block a request,
// only what is booked does (the office chooses between overlapping requests).
func Clashes(start, end time.Time, others []Booking, except uuid.UUID) bool {
	for _, o := range others {
		if o.ID != except && o.Status == BookingBooked && o.Overlaps(start, end) {
			return true
		}
	}
	return false
}

// Overlapping are the requests a booking for these times would push out.
func Overlapping(b Booking, others []Booking) []Booking {
	var out []Booking
	for _, o := range others {
		if o.ID != b.ID && o.Status == BookingRequested && o.Overlaps(b.Start, b.End) {
			out = append(out, o)
		}
	}
	return out
}

// Approve books a requested booking.
func (b *Booking) Approve(by uuid.UUID, note string, now time.Time) error {
	if b.Status != BookingRequested {
		return wrongStatus(b.Status, BookingRequested)
	}
	note = strings.TrimSpace(note)
	if tooLong(note, MaxReason) {
		return invalid("note", "max")
	}
	b.Status, b.DecidedBy, b.DecidedAt, b.Reason = BookingBooked, &by, &now, note
	b.Version++
	return nil
}

// Refuse turns a request down, saying why.
func (b *Booking) Refuse(by uuid.UUID, reason string, now time.Time) error {
	if b.Status != BookingRequested {
		return wrongStatus(b.Status, BookingRequested)
	}
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return invalid("reason", "required")
	case tooLong(reason, MaxReason):
		return invalid("reason", "max")
	}
	b.Status, b.DecidedBy, b.DecidedAt, b.Reason = BookingRefused, &by, &now, reason
	b.Version++
	return nil
}

// Cancel withdraws a booking or a request before it starts.
func (b *Booking) Cancel(by uuid.UUID, reason string, now time.Time) error {
	if !b.Holds() {
		return wrongStatus(b.Status, BookingRequested, BookingBooked)
	}
	if !b.Start.After(now) {
		return ErrStarted
	}
	reason = strings.TrimSpace(reason)
	if tooLong(reason, MaxReason) {
		return invalid("reason", "max")
	}
	b.Status, b.DecidedBy, b.DecidedAt, b.Reason = BookingCancelled, &by, &now, reason
	b.Version++
	return nil
}

// Reference makes a reference: BK-2026-000123, MNT-2026-000151.
func Reference(prefix string, year, n int) string { return fmt.Sprintf("%s-%d-%06d", prefix, year, n) }

const (
	PrefixBooking = "BK"
	PrefixTicket  = "MNT"
)

// ---------- technicians ----------

// Technician is someone the office sends to fix things.
type Technician struct {
	ID          uuid.UUID
	Name, Trade string
	Active      bool
	CreatedAt   time.Time
}

// NewTechnician checks a technician.
func NewTechnician(name, trade string, now time.Time) (Technician, error) {
	name, trade = strings.TrimSpace(name), strings.TrimSpace(trade)
	switch {
	case name == "":
		return Technician{}, invalid("name", "required")
	case tooLong(name, MaxName) || tooLong(trade, MaxName):
		return Technician{}, invalid("name", "max")
	}
	return Technician{Name: name, Trade: trade, Active: true, CreatedAt: now}, nil
}

// ---------- maintenance tickets (State Machines 8.4) ----------

// Priority of a ticket.
type Priority string

const (
	PriorityNormal Priority = "normal"
	PriorityUrgent Priority = "urgent"
)

func (p Priority) Valid() bool { return p == PriorityNormal || p == PriorityUrgent }

// TicketStatus of a ticket. A done ticket reads as closed CloseAfter its fix (Status).
type TicketStatus string

const (
	TicketReported   TicketStatus = "reported"
	TicketAssigned   TicketStatus = "assigned"
	TicketInProgress TicketStatus = "in_progress"
	TicketDone       TicketStatus = "done"
	TicketClosed     TicketStatus = "closed"
)

// Ticket is a problem reported in a venue or somewhere on campus.
type Ticket struct {
	ID           uuid.UUID
	Reference    string
	VenueID      *uuid.UUID
	Location     string
	Problem      string
	Detail       string
	Priority     Priority
	Status       TicketStatus
	ReportedBy   uuid.UUID
	ReportedAt   time.Time
	TechnicianID *uuid.UUID
	AssignedAt   *time.Time
	DoneAt       *time.Time
	ClosedAt     *time.Time
	Note         string
	Reopened     int
	Version      int
}

// StatusAt is the ticket's status as people see it at now: a done ticket closes by itself
// CloseAfter its fix unless the reporter says it isn't fixed.
func (t Ticket) StatusAt(now time.Time) TicketStatus {
	if t.Status == TicketDone && t.DoneAt != nil && !now.Before(t.DoneAt.Add(CloseAfter)) {
		return TicketClosed
	}
	return t.Status
}

// ClosesAt is when a done ticket closes by itself.
func (t Ticket) ClosesAt() *time.Time {
	if t.Status != TicketDone || t.DoneAt == nil {
		return nil
	}
	c := t.DoneAt.Add(CloseAfter)
	return &c
}

// Open: still waiting for a fix.
func (t Ticket) Open(now time.Time) bool {
	s := t.StatusAt(now)
	return s == TicketReported || s == TicketAssigned || s == TicketInProgress
}

// TicketInput is what a reporter says.
type TicketInput struct {
	VenueID  *uuid.UUID
	Location string
	Problem  string
	Detail   string
	Urgent   bool
}

// NewTicket checks a report.
func NewTicket(in TicketInput, now time.Time) (Ticket, error) {
	location, problem, detail := strings.TrimSpace(in.Location), strings.TrimSpace(in.Problem), strings.TrimSpace(in.Detail)
	switch {
	case in.VenueID == nil && location == "":
		return Ticket{}, invalid("location", "required")
	case tooLong(location, MaxBuilding):
		return Ticket{}, invalid("location", "max")
	case problem == "":
		return Ticket{}, invalid("problem", "required")
	case tooLong(problem, MaxProblem):
		return Ticket{}, invalid("problem", "max")
	case tooLong(detail, MaxDetail):
		return Ticket{}, invalid("detail", "max")
	}
	t := Ticket{VenueID: in.VenueID, Location: location, Problem: problem, Detail: detail, Priority: PriorityNormal, Status: TicketReported,
		ReportedAt: now, Version: 1}
	if in.Urgent {
		t.Priority = PriorityUrgent
	}
	return t, nil
}

// Assign sends the ticket to a technician (again, while it isn't done), with a priority and note.
func (t *Ticket) Assign(tech uuid.UUID, p Priority, note string, now time.Time) error {
	switch t.StatusAt(now) {
	case TicketReported, TicketAssigned, TicketInProgress:
	default:
		return wrongStatus(t.Status, TicketReported, TicketAssigned, TicketInProgress)
	}
	note = strings.TrimSpace(note)
	switch {
	case !p.Valid():
		return invalid("priority", "enum")
	case tooLong(note, MaxNote):
		return invalid("note", "max")
	}
	if t.Status == TicketReported {
		t.Status = TicketAssigned
	}
	t.TechnicianID, t.Priority, t.Note, t.AssignedAt = &tech, p, note, &now
	t.Version++
	return nil
}

// Start: the technician is on it.
func (t *Ticket) Start() error {
	if t.Status != TicketAssigned {
		return wrongStatus(t.Status, TicketAssigned)
	}
	t.Status = TicketInProgress
	t.Version++
	return nil
}

// Done: fixed. The reporter is told and has CloseAfter to say it isn't.
func (t *Ticket) Done(now time.Time) error {
	if t.Status != TicketAssigned && t.Status != TicketInProgress {
		return wrongStatus(t.Status, TicketAssigned, TicketInProgress)
	}
	t.Status, t.DoneAt = TicketDone, &now
	t.Version++
	return nil
}

// Reopen: the reporter says it isn't fixed; it goes back to the office.
func (t *Ticket) Reopen(now time.Time) error {
	if t.StatusAt(now) != TicketDone {
		if t.StatusAt(now) == TicketClosed {
			return ErrReopenWithheld
		}
		return wrongStatus(t.Status, TicketDone)
	}
	t.Status, t.DoneAt = TicketReported, nil
	t.Reopened++
	t.Version++
	return nil
}

// Close: the reporter confirms the fix, or the office closes it.
func (t *Ticket) Close(now time.Time) error {
	if t.StatusAt(now) != TicketDone {
		return wrongStatus(t.Status, TicketDone)
	}
	t.Status, t.ClosedAt = TicketClosed, &now
	t.Version++
	return nil
}
