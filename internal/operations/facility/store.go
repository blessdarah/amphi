package facility

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"unisys/internal/database"
	"unisys/internal/operations/facility/db"
)

type PGStore struct{}

func NewStore() PGStore { return PGStore{} }

func q(ctx context.Context) (*db.Queries, uuid.UUID, error) {
	tid, err := database.TenantID(ctx)
	if err != nil {
		return nil, uuid.Nil, err
	}
	return db.New(database.Conn(ctx)), tid, nil
}

func one[R, T any](r R, err error, conv func(R) T) (T, error) {
	var zero T
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, ErrNotFound
	}
	if err != nil {
		return zero, err
	}
	return conv(r), nil
}

func stale(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleVersion
	}
	return nil
}

// ---------- venues ----------

func (PGStore) InsertVenue(ctx context.Context, v Venue) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	err = dbq.InsertVenue(ctx, db.InsertVenueParams{ID: v.ID, TenantID: tid, Code: v.Code, NameEn: v.NameEN, NameFr: v.NameFR,
		Kind: string(v.Kind), CampusID: v.CampusID, Building: v.Building, Seats: int32(v.Seats), Equipment: nonNil(v.Equipment),
		NeedsApproval: v.NeedsApproval, OwnerUnitID: v.OwnerUnitID, OwnerBooksFreely: v.OwnerBooksFreely, Status: string(v.Status),
		OutReason: v.OutReason, OutTicketID: v.OutTicketID, Version: int32(v.Version), CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt})
	if database.IsUniqueViolation(err) {
		return ErrCodeTaken
	}
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func fromVenue(r db.Venue) Venue {
	return Venue{ID: r.ID, Code: r.Code, NameEN: r.NameEn, NameFR: r.NameFr, Kind: Kind(r.Kind), CampusID: r.CampusID, Building: r.Building,
		Seats: int(r.Seats), Equipment: r.Equipment, NeedsApproval: r.NeedsApproval, OwnerUnitID: r.OwnerUnitID,
		OwnerBooksFreely: r.OwnerBooksFreely, Status: VenueStatus(r.Status), OutReason: r.OutReason, OutTicketID: r.OutTicketID,
		Version: int(r.Version), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (PGStore) GetVenue(ctx context.Context, id uuid.UUID) (Venue, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Venue{}, err
	}
	r, err := dbq.GetVenue(ctx, db.GetVenueParams{TenantID: tid, ID: id})
	return one(r, err, fromVenue)
}

func (PGStore) GetVenueForUpdate(ctx context.Context, id uuid.UUID) (Venue, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Venue{}, err
	}
	r, err := dbq.GetVenueForUpdate(ctx, db.GetVenueForUpdateParams{TenantID: tid, ID: id})
	return one(r, err, fromVenue)
}

func (PGStore) ListVenues(ctx context.Context, f VenueFilter) ([]Venue, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	p := db.ListVenuesParams{TenantID: tid, CampusID: f.CampusID}
	if f.Status != nil {
		s := string(*f.Status)
		p.Status = &s
	}
	rows, err := dbq.ListVenues(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]Venue, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromVenue(r))
	}
	return out, nil
}

func (PGStore) UpdateVenue(ctx context.Context, v Venue) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(dbq.UpdateVenue(ctx, db.UpdateVenueParams{TenantID: tid, ID: v.ID, NameEn: v.NameEN, NameFr: v.NameFR, Kind: string(v.Kind),
		CampusID: v.CampusID, Building: v.Building, Seats: int32(v.Seats), Equipment: nonNil(v.Equipment), NeedsApproval: v.NeedsApproval,
		OwnerUnitID: v.OwnerUnitID, OwnerBooksFreely: v.OwnerBooksFreely, Status: string(v.Status), OutReason: v.OutReason,
		OutTicketID: v.OutTicketID, UpdatedAt: v.UpdatedAt, Version: int32(v.Version - 1)}))
}

// ---------- bookings ----------

func (PGStore) InsertBooking(ctx context.Context, b Booking) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertBooking(ctx, db.InsertBookingParams{ID: b.ID, TenantID: tid, VenueID: b.VenueID, Reference: b.Reference, StartsAt: b.Start,
		EndsAt: b.End, Purpose: b.Purpose, People: int32(b.People), Status: string(b.Status), BookedBy: b.BookedBy, BookedAt: b.BookedAt,
		DecidedBy: b.DecidedBy, DecidedAt: b.DecidedAt, Reason: b.Reason, Version: int32(b.Version)})
}

func fromBooking(r db.VenueBooking) Booking {
	return Booking{ID: r.ID, VenueID: r.VenueID, Reference: r.Reference, Start: r.StartsAt, End: r.EndsAt, Purpose: r.Purpose,
		People: int(r.People), Status: BookingStatus(r.Status), BookedBy: r.BookedBy, BookedAt: r.BookedAt, DecidedBy: r.DecidedBy,
		DecidedAt: r.DecidedAt, Reason: r.Reason, Version: int(r.Version)}
}

func (PGStore) GetBooking(ctx context.Context, id uuid.UUID) (Booking, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Booking{}, err
	}
	r, err := dbq.GetBooking(ctx, db.GetBookingParams{TenantID: tid, ID: id})
	return one(r, err, fromBooking)
}

func (PGStore) GetBookingForUpdate(ctx context.Context, id uuid.UUID) (Booking, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Booking{}, err
	}
	r, err := dbq.GetBookingForUpdate(ctx, db.GetBookingForUpdateParams{TenantID: tid, ID: id})
	return one(r, err, fromBooking)
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (PGStore) ListBookings(ctx context.Context, f BookingFilter, limit int) ([]Booking, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	statuses := []string{}
	for _, s := range f.Status {
		statuses = append(statuses, string(s))
	}
	rows, err := dbq.ListBookings(ctx, db.ListBookingsParams{TenantID: tid, Limit: int32(limit), Statuses: statuses, VenueID: f.VenueID,
		BookedBy: f.BookedBy, FromAt: timePtr(f.From), ToAt: timePtr(f.To)})
	if err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromBooking(r))
	}
	return out, nil
}

func (PGStore) LockBookings(ctx context.Context, venue uuid.UUID) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.LockVenueBookings(ctx, db.LockVenueBookingsParams{TenantID: tid, ID: venue})
}

func (PGStore) UpdateBooking(ctx context.Context, b Booking) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(dbq.UpdateBooking(ctx, db.UpdateBookingParams{TenantID: tid, ID: b.ID, Status: string(b.Status), DecidedBy: b.DecidedBy,
		DecidedAt: b.DecidedAt, Reason: b.Reason, Version: int32(b.Version - 1)}))
}

// ---------- technicians ----------

func (PGStore) InsertTechnician(ctx context.Context, t Technician) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertTechnician(ctx, db.InsertTechnicianParams{ID: t.ID, TenantID: tid, Name: t.Name, Trade: t.Trade, Active: t.Active,
		CreatedAt: t.CreatedAt})
}

func fromTechnician(r db.Technician) Technician {
	return Technician{ID: r.ID, Name: r.Name, Trade: r.Trade, Active: r.Active, CreatedAt: r.CreatedAt}
}

func (PGStore) ListTechnicians(ctx context.Context, activeOnly bool) ([]Technician, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := dbq.ListTechnicians(ctx, db.ListTechniciansParams{TenantID: tid, ActiveOnly: activeOnly})
	if err != nil {
		return nil, err
	}
	out := make([]Technician, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromTechnician(r))
	}
	return out, nil
}

func (PGStore) GetTechnician(ctx context.Context, id uuid.UUID) (Technician, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Technician{}, err
	}
	r, err := dbq.GetTechnician(ctx, db.GetTechnicianParams{TenantID: tid, ID: id})
	return one(r, err, fromTechnician)
}

func (PGStore) SetTechnicianActive(ctx context.Context, id uuid.UUID, active bool) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	n, err := dbq.SetTechnicianActive(ctx, db.SetTechnicianActiveParams{TenantID: tid, ID: id, Active: active})
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// ---------- tickets ----------

func (PGStore) InsertTicket(ctx context.Context, t Ticket) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return dbq.InsertTicket(ctx, db.InsertTicketParams{ID: t.ID, TenantID: tid, Reference: t.Reference, VenueID: t.VenueID, Location: t.Location,
		Problem: t.Problem, Detail: t.Detail, Priority: string(t.Priority), Status: string(t.Status), ReportedBy: t.ReportedBy,
		ReportedAt: t.ReportedAt, TechnicianID: t.TechnicianID, AssignedAt: t.AssignedAt, DoneAt: t.DoneAt, ClosedAt: t.ClosedAt,
		Note: t.Note, Reopened: int32(t.Reopened), Version: int32(t.Version)})
}

func fromTicket(r db.MaintenanceTicket) Ticket {
	return Ticket{ID: r.ID, Reference: r.Reference, VenueID: r.VenueID, Location: r.Location, Problem: r.Problem, Detail: r.Detail,
		Priority: Priority(r.Priority), Status: TicketStatus(r.Status), ReportedBy: r.ReportedBy, ReportedAt: r.ReportedAt,
		TechnicianID: r.TechnicianID, AssignedAt: r.AssignedAt, DoneAt: r.DoneAt, ClosedAt: r.ClosedAt, Note: r.Note,
		Reopened: int(r.Reopened), Version: int(r.Version)}
}

func (PGStore) GetTicket(ctx context.Context, id uuid.UUID) (Ticket, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Ticket{}, err
	}
	r, err := dbq.GetTicket(ctx, db.GetTicketParams{TenantID: tid, ID: id})
	return one(r, err, fromTicket)
}

func (PGStore) GetTicketForUpdate(ctx context.Context, id uuid.UUID) (Ticket, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return Ticket{}, err
	}
	r, err := dbq.GetTicketForUpdate(ctx, db.GetTicketForUpdateParams{TenantID: tid, ID: id})
	return one(r, err, fromTicket)
}

func (PGStore) ListTickets(ctx context.Context, f TicketFilter, limit int) ([]Ticket, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return nil, err
	}
	statuses := []string{}
	for _, s := range f.Status {
		statuses = append(statuses, string(s))
	}
	rows, err := dbq.ListTickets(ctx, db.ListTicketsParams{TenantID: tid, Limit: int32(limit), Statuses: statuses, ReportedBy: f.ReportedBy,
		VenueID: f.VenueID})
	if err != nil {
		return nil, err
	}
	out := make([]Ticket, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromTicket(r))
	}
	return out, nil
}

func (PGStore) UpdateTicket(ctx context.Context, t Ticket) error {
	dbq, tid, err := q(ctx)
	if err != nil {
		return err
	}
	return stale(dbq.UpdateTicket(ctx, db.UpdateTicketParams{TenantID: tid, ID: t.ID, Priority: string(t.Priority), Status: string(t.Status),
		TechnicianID: t.TechnicianID, AssignedAt: t.AssignedAt, DoneAt: t.DoneAt, ClosedAt: t.ClosedAt, Note: t.Note,
		Reopened: int32(t.Reopened), Version: int32(t.Version - 1)}))
}

func (PGStore) NextNumber(ctx context.Context, prefix string, year int) (int, error) {
	dbq, tid, err := q(ctx)
	if err != nil {
		return 0, err
	}
	n, err := dbq.NextFacilityNumber(ctx, db.NextFacilityNumberParams{TenantID: tid, Prefix: prefix, Year: int32(year)})
	return int(n), err
}
