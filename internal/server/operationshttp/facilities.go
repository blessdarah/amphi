package operationshttp

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"unisys/internal/operations/facility"
)

// ---------- wire types ----------

type VenueWire struct {
	ID               string   `json:"id" format:"uuid"`
	Code             string   `json:"code" example:"LAB-CS-1"`
	NameEN           string   `json:"nameEn" example:"Computer lab 1"`
	NameFR           string   `json:"nameFr" example:"Salle informatique 1"`
	Kind             string   `json:"kind" enum:"lecture_hall,classroom,lab,hall,meeting_room,sports"`
	CampusID         string   `json:"campusId" format:"uuid"`
	Campus           string   `json:"campus,omitempty"`
	Building         string   `json:"building,omitempty" example:"CS block · level 2"`
	Seats            int      `json:"seats"`
	Equipment        []string `json:"equipment" doc:"projector, pcs, whiteboard, ac, pa, stage, fume_hoods, or anything typed"`
	NeedsApproval    bool     `json:"needsApproval" doc:"Bookings wait for the Facilities office"`
	OwnerUnitID      string   `json:"ownerUnitId,omitempty" format:"uuid"`
	OwnerBooksFreely bool     `json:"ownerBooksFreely" doc:"The owning unit's staff book without approval"`
	Status           string   `json:"status" enum:"in_use,out_of_service,archived"`
	OutReason        string   `json:"outReason,omitempty"`
	Upcoming         int      `json:"upcoming" doc:"Bookings to come, booked or waiting"`
	OpenTickets      int      `json:"openTickets"`
	Version          int      `json:"version"`
}

type VenueOutput struct{ Body VenueWire }

type VenuesOutput struct {
	Body struct {
		Items []VenueWire `json:"items"`
	}
}

type VenuesInput struct {
	Status   string `query:"status" enum:"in_use,out_of_service,archived" doc:"Default: in use and out of service"`
	CampusID string `query:"campusId" format:"uuid"`
}

type VenueIDInput struct {
	VenueID string `path:"venueId" format:"uuid"`
}

type VenueBody struct {
	Code             string   `json:"code" minLength:"2" maxLength:"20" example:"LAB-CS-3" doc:"Capitals, digits and dashes; kept once added"`
	NameEN           string   `json:"nameEn" maxLength:"120"`
	NameFR           string   `json:"nameFr" maxLength:"120"`
	Kind             string   `json:"kind" enum:"lecture_hall,classroom,lab,hall,meeting_room,sports"`
	CampusID         string   `json:"campusId" format:"uuid"`
	Building         string   `json:"building,omitempty" maxLength:"120"`
	Seats            int      `json:"seats" minimum:"1" maximum:"5000"`
	Equipment        []string `json:"equipment,omitempty" maxItems:"12"`
	NeedsApproval    bool     `json:"needsApproval,omitempty"`
	OwnerUnitID      string   `json:"ownerUnitId,omitempty" format:"uuid"`
	OwnerBooksFreely bool     `json:"ownerBooksFreely,omitempty"`
}

type AddVenueInput struct{ Body VenueBody }

type EditVenueInput struct {
	VenueID string `path:"venueId" format:"uuid"`
	Body    struct {
		VenueBody
		Version int `json:"version" minimum:"1"`
	}
}

type VenueVersionInput struct {
	VenueID string `path:"venueId" format:"uuid"`
	Body    struct {
		Version int `json:"version" minimum:"1"`
	}
}

type VenueReasonInput struct {
	VenueID string `path:"venueId" format:"uuid"`
	Body    struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason" minLength:"1" maxLength:"500"`
	}
}

type FreeVenuesInput struct {
	Start  time.Time `query:"start" required:"true"`
	End    time.Time `query:"end" required:"true"`
	People int       `query:"people" minimum:"1" default:"1"`
}

type BookingWire struct {
	ID        string     `json:"id" format:"uuid"`
	Reference string     `json:"reference" example:"BK-2026-000123"`
	VenueID   string     `json:"venueId" format:"uuid"`
	Venue     string     `json:"venue" example:"Conference hall"`
	VenueCode string     `json:"venueCode" example:"HALL-CONF"`
	Start     time.Time  `json:"start"`
	End       time.Time  `json:"end"`
	Purpose   string     `json:"purpose"`
	People    int        `json:"people"`
	Status    string     `json:"status" enum:"requested,booked,refused,cancelled"`
	Used      bool       `json:"used" doc:"Booked and over"`
	BookedBy  string     `json:"bookedBy" format:"uuid"`
	Booker    string     `json:"booker,omitempty"`
	BookedAt  time.Time  `json:"bookedAt"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	Reason    string     `json:"reason,omitempty" doc:"Why refused or cancelled, or the approver's note. overlap:<reference> when another booking was approved"`
	Overlaps  int        `json:"overlaps" doc:"Requests it overlaps, refused if it is approved"`
	Clash     bool       `json:"clash" doc:"A booked booking already takes its times"`
	Version   int        `json:"version"`
}

type BookingRightsWire struct {
	Approve bool `json:"approve"`
	Refuse  bool `json:"refuse"`
	Cancel  bool `json:"cancel"`
}

type BookingDetail struct {
	BookingWire
	Pushes []BookingWire      `json:"pushes,omitempty" doc:"The requests approving it refuses"`
	Rights *BookingRightsWire `json:"rights,omitempty"`
}

type BookingOutput struct{ Body BookingDetail }

type BookingsOutput struct {
	Body struct {
		Items []BookingWire `json:"items"`
	}
}

type BookingsInput struct {
	Tab  string `query:"tab" enum:"waiting,upcoming,past,declined" default:"upcoming"`
	Mine bool   `query:"mine" doc:"Only your own (always so without facilities.manage)"`
}

type BookingIDInput struct {
	BookingID string `path:"bookingId" format:"uuid"`
}

type BookInput struct {
	Body struct {
		VenueID string    `json:"venueId" format:"uuid"`
		Start   time.Time `json:"start"`
		End     time.Time `json:"end" doc:"14 hours after the start at most"`
		Purpose string    `json:"purpose" minLength:"1" maxLength:"200"`
		People  int       `json:"people" minimum:"1"`
	}
}

type BookingDecisionInput struct {
	BookingID string `path:"bookingId" format:"uuid"`
	Body      struct {
		Version int    `json:"version" minimum:"1"`
		Text    string `json:"text,omitempty" maxLength:"500" doc:"Approve: a note to the booker. Refuse: the reason (required). Cancel: why"`
	}
}

type TicketWire struct {
	ID           string     `json:"id" format:"uuid"`
	Reference    string     `json:"reference" example:"MNT-2026-000151"`
	VenueID      string     `json:"venueId,omitempty" format:"uuid"`
	Venue        string     `json:"venue,omitempty"`
	Location     string     `json:"location,omitempty"`
	Problem      string     `json:"problem"`
	Detail       string     `json:"detail,omitempty"`
	Priority     string     `json:"priority" enum:"normal,urgent"`
	Status       string     `json:"status" enum:"reported,assigned,in_progress,done,closed" doc:"As it reads now: done closes by itself after 7 days"`
	ReportedBy   string     `json:"reportedBy" format:"uuid"`
	Reporter     string     `json:"reporter,omitempty"`
	ReportedAt   time.Time  `json:"reportedAt"`
	TechnicianID string     `json:"technicianId,omitempty" format:"uuid"`
	Technician   string     `json:"technician,omitempty"`
	AssignedAt   *time.Time `json:"assignedAt,omitempty"`
	DoneAt       *time.Time `json:"doneAt,omitempty"`
	ClosesAt     *time.Time `json:"closesAt,omitempty"`
	Note         string     `json:"note,omitempty"`
	Reopened     int        `json:"reopened"`
	Version      int        `json:"version"`
}

type TicketRightsWire struct {
	Assign  bool `json:"assign"`
	Start   bool `json:"start"`
	Done    bool `json:"done"`
	Reopen  bool `json:"reopen"`
	Close   bool `json:"close"`
	TakeOut bool `json:"takeOut" doc:"Its venue can be taken out of service with the assignment"`
}

type TechnicianWire struct {
	ID     string `json:"id" format:"uuid"`
	Name   string `json:"name"`
	Trade  string `json:"trade,omitempty"`
	Active bool   `json:"active"`
	Open   int    `json:"open" doc:"Tickets assigned or in progress"`
}

type TicketDetail struct {
	TicketWire
	Technicians []TechnicianWire  `json:"technicians,omitempty"`
	Affected    int               `json:"affected" doc:"Bookings to come in its venue"`
	Rights      *TicketRightsWire `json:"rights,omitempty"`
}

type TicketOutput struct{ Body TicketDetail }

type TicketsOutput struct {
	Body struct {
		Items []TicketWire `json:"items"`
	}
}

type TicketsInput struct {
	Tab  string `query:"tab" enum:"open,done,closed" default:"open"`
	Mine bool   `query:"mine"`
}

type TicketIDInput struct {
	TicketID string `path:"ticketId" format:"uuid"`
}

type ReportInput struct {
	Body struct {
		VenueID  string `json:"venueId,omitempty" format:"uuid"`
		Location string `json:"location,omitempty" maxLength:"120" doc:"Where, when it isn't a venue of the register"`
		Problem  string `json:"problem" minLength:"1" maxLength:"160"`
		Detail   string `json:"detail,omitempty" maxLength:"2000"`
		Urgent   bool   `json:"urgent,omitempty"`
	}
}

type AssignInputWire struct {
	TicketID string `path:"ticketId" format:"uuid"`
	Body     struct {
		Version      int    `json:"version" minimum:"1"`
		TechnicianID string `json:"technicianId" format:"uuid"`
		Priority     string `json:"priority" enum:"normal,urgent"`
		Note         string `json:"note,omitempty" maxLength:"500"`
		OutOfService bool   `json:"outOfService,omitempty" doc:"Take its venue out of service until it is fixed"`
	}
}

type TicketVersionInput struct {
	TicketID string `path:"ticketId" format:"uuid"`
	Body     struct {
		Version int    `json:"version" minimum:"1"`
		Reason  string `json:"reason,omitempty" maxLength:"500"`
	}
}

type TechniciansOutput struct {
	Body struct {
		Items []TechnicianWire `json:"items"`
	}
}

type AddTechnicianInput struct {
	Body struct {
		Name  string `json:"name" minLength:"1" maxLength:"120"`
		Trade string `json:"trade,omitempty" maxLength:"120"`
	}
}

type TechnicianOutput struct{ Body TechnicianWire }

type TechnicianIDInput struct {
	TechnicianID string `path:"technicianId" format:"uuid"`
}

// ---------- operations ----------

func venueOp(tag string, o huma.Operation) huma.Operation { return op("M26", tag, o) }

// RegisterFacilities adds the facilities and venues operations (M26) to api.
func RegisterFacilities(api huma.API, svc *facility.Service) {
	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "listVenues", Method: http.MethodGet, Path: "/v1/venues",
		Summary: "The venue register, by code (any member of staff)"}),
		func(ctx context.Context, in *VenuesInput) (*VenuesOutput, error) {
			f := facility.VenueFilter{}
			if in.Status != "" {
				st := facility.VenueStatus(in.Status)
				f.Status = &st
			}
			if in.CampusID != "" {
				id := uuid.MustParse(in.CampusID)
				f.CampusID = &id
			}
			rows, err := svc.Register(ctx, f)
			if err != nil {
				return nil, err
			}
			return venuesOut(rows), nil
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "findFreeVenues", Method: http.MethodGet, Path: "/v1/venue-availability",
		Summary: "Venues free for a session: in use, enough seats, nothing booked then (L-04)"}),
		func(ctx context.Context, in *FreeVenuesInput) (*VenuesOutput, error) {
			rows, err := svc.Free(ctx, in.Start, in.End, in.People)
			if err != nil {
				return nil, err
			}
			return venuesOut(rows), nil
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "addVenue", Method: http.MethodPost, Path: "/v1/venues",
		DefaultStatus: http.StatusCreated, Summary: "Add a venue to the register (the Facilities office)",
		Description: "`facilities.code_taken` (409): another venue has the code."}),
		func(ctx context.Context, in *AddVenueInput) (*VenueOutput, error) {
			v, err := svc.AddVenue(ctx, venueInput(in.Body))
			return venueOut(ctx, svc, v.ID, err)
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "getVenue", Method: http.MethodGet, Path: "/v1/venues/{venueId}",
		Summary: "One venue"}),
		func(ctx context.Context, in *VenueIDInput) (*VenueOutput, error) {
			return venueOut(ctx, svc, uuid.MustParse(in.VenueID), nil)
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "editVenue", Method: http.MethodPatch, Path: "/v1/venues/{venueId}",
		Summary: "Change a venue; its code stays (the Facilities office)"}),
		func(ctx context.Context, in *EditVenueInput) (*VenueOutput, error) {
			v, err := svc.EditVenue(ctx, uuid.MustParse(in.VenueID), in.Body.Version, venueInput(in.Body.VenueBody))
			return venueOut(ctx, svc, v.ID, err)
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "takeVenueOutOfService", Method: http.MethodPost,
		Path: "/v1/venues/{venueId}/out-of-service", Summary: "Stop new bookings while a venue is repaired; bookings made stay"}),
		func(ctx context.Context, in *VenueReasonInput) (*VenueOutput, error) {
			v, err := svc.TakeOutOfService(ctx, uuid.MustParse(in.VenueID), in.Body.Version, in.Body.Reason)
			return venueOut(ctx, svc, v.ID, err)
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "putVenueBackInService", Method: http.MethodPost,
		Path: "/v1/venues/{venueId}/back-in-service", Summary: "Take bookings of a venue again"}),
		func(ctx context.Context, in *VenueVersionInput) (*VenueOutput, error) {
			v, err := svc.BackInService(ctx, uuid.MustParse(in.VenueID), in.Body.Version)
			return venueOut(ctx, svc, v.ID, err)
		})

	huma.Register(api, venueOp(tagVenues, huma.Operation{OperationID: "archiveVenue", Method: http.MethodPost, Path: "/v1/venues/{venueId}/archive",
		Summary: "Take a venue off the register", Description: "`facilities.has_bookings` (409): bookings are to come; cancel or move them first."}),
		func(ctx context.Context, in *VenueVersionInput) (*VenueOutput, error) {
			v, err := svc.ArchiveVenue(ctx, uuid.MustParse(in.VenueID), in.Body.Version)
			return venueOut(ctx, svc, v.ID, err)
		})

	// bookings
	huma.Register(api, venueOp(tagBookings, huma.Operation{OperationID: "listVenueBookings", Method: http.MethodGet, Path: "/v1/venue-bookings",
		Summary: "Bookings of a tab: the Facilities office sees every one, others their own"}),
		func(ctx context.Context, in *BookingsInput) (*BookingsOutput, error) {
			rows, err := svc.Bookings(ctx, facility.BookingQuery{Tab: in.Tab, Mine: in.Mine})
			if err != nil {
				return nil, err
			}
			out := &BookingsOutput{}
			out.Body.Items = make([]BookingWire, 0, len(rows))
			now := time.Now()
			for _, r := range rows {
				out.Body.Items = append(out.Body.Items, toBooking(r, now))
			}
			return out, nil
		})

	huma.Register(api, venueOp(tagBookings, huma.Operation{OperationID: "bookVenue", Method: http.MethodPost, Path: "/v1/venue-bookings",
		DefaultStatus: http.StatusCreated, Summary: "Book a venue: booked at once, or requested when the venue needs approval",
		Description: "Booked at once when the venue needs no approval, when the booker is of the owning unit and the venue lets it, or for " +
			"the Facilities office. `facilities.clash` (409): something booked takes those times. `facilities.not_bookable` (409): out of " +
			"service. `facilities.over_capacity` (422): more people than seats."}),
		func(ctx context.Context, in *BookInput) (*BookingOutput, error) {
			b, err := svc.Book(ctx, facility.BookingInput{VenueID: uuid.MustParse(in.Body.VenueID), Start: in.Body.Start, End: in.Body.End,
				Purpose: in.Body.Purpose, People: in.Body.People})
			return bookingOut(ctx, svc, b.ID, err)
		})

	huma.Register(api, venueOp(tagBookings, huma.Operation{OperationID: "getVenueBooking", Method: http.MethodGet, Path: "/v1/venue-bookings/{bookingId}",
		Summary: "One booking, with the requests approving it would refuse"}),
		func(ctx context.Context, in *BookingIDInput) (*BookingOutput, error) {
			return bookingOut(ctx, svc, uuid.MustParse(in.BookingID), nil)
		})

	huma.Register(api, venueOp(tagBookings, huma.Operation{OperationID: "approveVenueBooking", Method: http.MethodPost,
		Path: "/v1/venue-bookings/{bookingId}/approve", Summary: "Approve a request; the requests it overlaps are refused, each saying why",
		Description: "`facilities.clash` (409): something booked already takes its times. `facilities.not_bookable` (409): the venue is out of service or archived now. `facilities.over_capacity` (422): the venue has fewer seats now."}),
		func(ctx context.Context, in *BookingDecisionInput) (*BookingOutput, error) {
			b, err := svc.Approve(ctx, uuid.MustParse(in.BookingID), in.Body.Version, in.Body.Text)
			return bookingOut(ctx, svc, b.ID, err)
		})

	huma.Register(api, venueOp(tagBookings, huma.Operation{OperationID: "refuseVenueBooking", Method: http.MethodPost,
		Path: "/v1/venue-bookings/{bookingId}/refuse", Summary: "Refuse a request, saying why"}),
		func(ctx context.Context, in *BookingDecisionInput) (*BookingOutput, error) {
			b, err := svc.Refuse(ctx, uuid.MustParse(in.BookingID), in.Body.Version, in.Body.Text)
			return bookingOut(ctx, svc, b.ID, err)
		})

	huma.Register(api, venueOp(tagBookings, huma.Operation{OperationID: "cancelVenueBooking", Method: http.MethodPost,
		Path: "/v1/venue-bookings/{bookingId}/cancel", Summary: "Cancel a booking or request before it starts: your own, or any for the office"}),
		func(ctx context.Context, in *BookingDecisionInput) (*BookingOutput, error) {
			b, err := svc.Cancel(ctx, uuid.MustParse(in.BookingID), in.Body.Version, in.Body.Text)
			return bookingOut(ctx, svc, b.ID, err)
		})

	// tickets
	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "listMaintenanceTickets", Method: http.MethodGet, Path: "/v1/maintenance-tickets",
		Summary: "Tickets of a tab: the Facilities office sees every one, others those they reported; open ones urgent first"}),
		func(ctx context.Context, in *TicketsInput) (*TicketsOutput, error) {
			rows, err := svc.Tickets(ctx, facility.TicketQuery{Tab: in.Tab, Mine: in.Mine})
			if err != nil {
				return nil, err
			}
			out := &TicketsOutput{}
			out.Body.Items = make([]TicketWire, 0, len(rows))
			for _, r := range rows {
				out.Body.Items = append(out.Body.Items, toTicket(r))
			}
			return out, nil
		})

	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "reportProblem", Method: http.MethodPost, Path: "/v1/maintenance-tickets",
		DefaultStatus: http.StatusCreated, Summary: "Report a problem in a venue or somewhere on campus (any member of staff)"}),
		func(ctx context.Context, in *ReportInput) (*TicketOutput, error) {
			ti := facility.TicketInput{Location: in.Body.Location, Problem: in.Body.Problem, Detail: in.Body.Detail, Urgent: in.Body.Urgent}
			if in.Body.VenueID != "" {
				id := uuid.MustParse(in.Body.VenueID)
				ti.VenueID = &id
			}
			t, err := svc.Report(ctx, ti)
			return ticketOut(ctx, svc, t.ID, err)
		})

	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "getMaintenanceTicket", Method: http.MethodGet,
		Path: "/v1/maintenance-tickets/{ticketId}", Summary: "One ticket; for the office, the technicians and what its venue's bookings are"}),
		func(ctx context.Context, in *TicketIDInput) (*TicketOutput, error) {
			return ticketOut(ctx, svc, uuid.MustParse(in.TicketID), nil)
		})

	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "assignMaintenanceTicket", Method: http.MethodPost,
		Path: "/v1/maintenance-tickets/{ticketId}/assign", Summary: "Send a ticket to a technician, and maybe take its venue out of service"}),
		func(ctx context.Context, in *AssignInputWire) (*TicketOutput, error) {
			t, err := svc.Assign(ctx, uuid.MustParse(in.TicketID), in.Body.Version, facility.AssignInput{Technician: uuid.MustParse(in.Body.TechnicianID),
				Priority: facility.Priority(in.Body.Priority), Note: in.Body.Note, OutOfService: in.Body.OutOfService})
			return ticketOut(ctx, svc, t.ID, err)
		})

	for _, step := range []struct{ id, path, summary string }{
		{"startMaintenanceTicket", "start", "The technician is on it"},
		{"finishMaintenanceTicket", "done", "Fixed: a venue it took out of service is back; the reporter has 7 days to say it isn't"},
		{"reopenMaintenanceTicket", "reopen", "The reporter says it isn't fixed"},
		{"closeMaintenanceTicket", "close", "The reporter confirms the fix, or the office closes it"},
	} {
		huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: step.id, Method: http.MethodPost,
			Path: "/v1/maintenance-tickets/{ticketId}/" + step.path, Summary: step.summary}),
			func(ctx context.Context, in *TicketVersionInput) (*TicketOutput, error) {
				id := uuid.MustParse(in.TicketID)
				var t facility.Ticket
				var err error
				switch step.path {
				case "start":
					t, err = svc.Start(ctx, id, in.Body.Version)
				case "done":
					t, err = svc.Done(ctx, id, in.Body.Version)
				case "reopen":
					t, err = svc.Reopen(ctx, id, in.Body.Version, in.Body.Reason)
				default:
					t, err = svc.Close(ctx, id, in.Body.Version)
				}
				return ticketOut(ctx, svc, t.ID, err)
			})
	}

	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "listTechnicians", Method: http.MethodGet, Path: "/v1/technicians",
		Summary: "Technicians with the open tickets each holds (the Facilities office)"}),
		func(ctx context.Context, _ *struct{}) (*TechniciansOutput, error) {
			ts, err := svc.Technicians(ctx)
			if err != nil {
				return nil, err
			}
			out := &TechniciansOutput{}
			out.Body.Items = make([]TechnicianWire, 0, len(ts))
			for _, t := range ts {
				out.Body.Items = append(out.Body.Items, toTechnician(t))
			}
			return out, nil
		})

	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "addTechnician", Method: http.MethodPost, Path: "/v1/technicians",
		DefaultStatus: http.StatusCreated, Summary: "Add someone the office sends to fix things"}),
		func(ctx context.Context, in *AddTechnicianInput) (*TechnicianOutput, error) {
			t, err := svc.AddTechnician(ctx, in.Body.Name, in.Body.Trade)
			if err != nil {
				return nil, err
			}
			return &TechnicianOutput{Body: toTechnician(facility.TechnicianRow{Technician: t})}, nil
		})

	huma.Register(api, venueOp(tagTickets, huma.Operation{OperationID: "deactivateTechnician", Method: http.MethodPost,
		Path: "/v1/technicians/{technicianId}/deactivate", DefaultStatus: http.StatusNoContent, Summary: "Stop offering a technician; their tickets stay theirs"}),
		func(ctx context.Context, in *TechnicianIDInput) (*struct{}, error) {
			return nil, svc.DeactivateTechnician(ctx, uuid.MustParse(in.TechnicianID))
		})
}

func venueInput(b VenueBody) facility.VenueInput {
	in := facility.VenueInput{Code: b.Code, NameEN: b.NameEN, NameFR: b.NameFR, Kind: facility.Kind(b.Kind), Building: b.Building, Seats: b.Seats,
		Equipment: b.Equipment, NeedsApproval: b.NeedsApproval, OwnerBooksFreely: b.OwnerBooksFreely}
	if id, err := uuid.Parse(b.CampusID); err == nil {
		in.CampusID = id
	}
	if b.OwnerUnitID != "" {
		id := uuid.MustParse(b.OwnerUnitID)
		in.OwnerUnitID = &id
	}
	return in
}

func toVenue(r facility.VenueRow) VenueWire {
	w := VenueWire{ID: r.ID.String(), Code: r.Code, NameEN: r.NameEN, NameFR: r.NameFR, Kind: string(r.Kind), CampusID: r.CampusID.String(),
		Campus: r.Campus.NameEN, Building: r.Building, Seats: r.Seats, Equipment: r.Equipment, NeedsApproval: r.NeedsApproval,
		OwnerBooksFreely: r.OwnerBooksFreely, Status: string(r.Status), OutReason: r.OutReason, Upcoming: r.Upcoming, OpenTickets: r.OpenTickets,
		Version: r.Version}
	if w.Equipment == nil {
		w.Equipment = []string{}
	}
	if r.OwnerUnitID != nil {
		w.OwnerUnitID = r.OwnerUnitID.String()
	}
	return w
}

func venuesOut(rows []facility.VenueRow) *VenuesOutput {
	out := &VenuesOutput{}
	out.Body.Items = make([]VenueWire, 0, len(rows))
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, toVenue(r))
	}
	return out
}

func venueOut(ctx context.Context, svc *facility.Service, id uuid.UUID, err error) (*VenueOutput, error) {
	if err != nil {
		return nil, err
	}
	v, err := svc.Venue(ctx, id)
	if err != nil {
		return nil, err
	}
	return &VenueOutput{Body: toVenue(v.VenueRow)}, nil
}

func toBooking(r facility.BookingRow, now time.Time) BookingWire {
	return BookingWire{ID: r.ID.String(), Reference: r.Reference, VenueID: r.VenueID.String(), Venue: r.Venue.NameEN, VenueCode: r.Venue.Code,
		Start: r.Start, End: r.End, Purpose: r.Purpose, People: r.People, Status: string(r.Status), Used: r.Used(now),
		BookedBy: r.BookedBy.String(), Booker: r.Booker, BookedAt: r.BookedAt, DecidedAt: r.DecidedAt, Reason: r.Reason, Overlaps: r.Overlaps,
		Clash: r.Clash, Version: r.Version}
}

func bookingOut(ctx context.Context, svc *facility.Service, id uuid.UUID, err error) (*BookingOutput, error) {
	if err != nil {
		return nil, err
	}
	v, err := svc.Booking(ctx, id)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	d := BookingDetail{BookingWire: toBooking(v.BookingRow, now),
		Rights: &BookingRightsWire{Approve: v.Rights.Approve, Refuse: v.Rights.Refuse, Cancel: v.Rights.Cancel}}
	for _, p := range v.Pushes {
		d.Pushes = append(d.Pushes, toBooking(p, now))
	}
	return &BookingOutput{Body: d}, nil
}

func toTicket(r facility.TicketRow) TicketWire {
	w := TicketWire{ID: r.ID.String(), Reference: r.Reference, Location: r.Location, Problem: r.Problem, Detail: r.Detail,
		Priority: string(r.Priority), Status: string(r.Shown), ReportedBy: r.ReportedBy.String(), Reporter: r.Reporter, ReportedAt: r.ReportedAt,
		AssignedAt: r.AssignedAt, DoneAt: r.DoneAt, ClosesAt: r.ClosesAt(), Note: r.Note, Reopened: r.Reopened, Version: r.Version}
	if r.Venue != nil {
		w.VenueID, w.Venue = r.Venue.ID.String(), r.Venue.NameEN
	}
	if r.Technician != nil {
		w.TechnicianID, w.Technician = r.Technician.ID.String(), r.Technician.Name
	}
	return w
}

func toTechnician(t facility.TechnicianRow) TechnicianWire {
	return TechnicianWire{ID: t.ID.String(), Name: t.Name, Trade: t.Trade, Active: t.Active, Open: t.Open}
}

func ticketOut(ctx context.Context, svc *facility.Service, id uuid.UUID, err error) (*TicketOutput, error) {
	if err != nil {
		return nil, err
	}
	v, err := svc.Ticket(ctx, id)
	if err != nil {
		return nil, err
	}
	d := TicketDetail{TicketWire: toTicket(v.TicketRow), Affected: v.Affected, Rights: &TicketRightsWire{Assign: v.Rights.Assign, Start: v.Rights.Start,
		Done: v.Rights.Done, Reopen: v.Rights.Reopen, Close: v.Rights.Close, TakeOut: v.Rights.TakeOut}}
	for _, t := range v.Technicians {
		d.Technicians = append(d.Technicians, toTechnician(t))
	}
	return &TicketOutput{Body: d}, nil
}
