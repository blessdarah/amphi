package facility

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func code(err error) string {
	if err == nil {
		return ""
	}
	return string(apperr.As(err).Code)
}

func venueIn() VenueInput {
	return VenueInput{Code: " lab-cs-3 ", NameEN: "Computer lab 3", Kind: KindLab, CampusID: uuid.New(), Seats: 40,
		Equipment: []string{"pcs", "projector", "pcs", " "}}
}

func TestNewVenue(t *testing.T) {
	v, err := NewVenue(venueIn(), now)
	if err != nil {
		t.Fatal(err)
	}
	if v.Code != "LAB-CS-3" || v.NameFR != "Computer lab 3" || v.Status != VenueInUse || len(v.Equipment) != 2 {
		t.Fatalf("got %+v", v)
	}
	for name, mod := range map[string]func(*VenueInput){
		"code":   func(in *VenueInput) { in.Code = "a" },
		"name":   func(in *VenueInput) { in.NameEN = "" },
		"kind":   func(in *VenueInput) { in.Kind = "garage" },
		"campus": func(in *VenueInput) { in.CampusID = uuid.Nil },
		"seats":  func(in *VenueInput) { in.Seats = 0 },
		"owner":  func(in *VenueInput) { in.OwnerBooksFreely = true },
	} {
		in := venueIn()
		mod(&in)
		if _, err := NewVenue(in, now); code(err) != string(apperr.CodeBadRequest) {
			t.Errorf("%s: want invalid, got %v", name, err)
		}
	}
}

func TestVenueService(t *testing.T) {
	v, _ := NewVenue(venueIn(), now)
	if err := v.BackInService(now); code(err) != "facilities.wrong_status" {
		t.Fatalf("back in service while in use: %v", err)
	}
	if err := v.TakeOutOfService("", nil, now); err == nil {
		t.Fatal("out of service needs a reason")
	}
	if err := v.TakeOutOfService("Ceiling leak", nil, now); err != nil || v.Status != VenueOutOfService || v.Version != 2 {
		t.Fatalf("out of service: %v %+v", err, v)
	}
	if _, err := NewBooking(v, BookingInput{Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), Purpose: "x", People: 1}, true, now); err != ErrNotBookable {
		t.Fatalf("booking an out-of-service venue: %v", err)
	}
	if err := v.BackInService(now); err != nil || v.Status != VenueInUse || v.OutReason != "" {
		t.Fatalf("back in service: %v %+v", err, v)
	}
	if err := v.Archive(now); err != nil {
		t.Fatal(err)
	}
	if err := v.Edit(venueIn(), now); code(err) != "facilities.wrong_status" {
		t.Fatalf("editing an archived venue: %v", err)
	}
}

func TestNewBooking(t *testing.T) {
	v, _ := NewVenue(venueIn(), now)
	in := BookingInput{VenueID: v.ID, Start: now.Add(24 * time.Hour), End: now.Add(27 * time.Hour), Purpose: "CSC 301 make-up class", People: 36}
	b, err := NewBooking(v, in, false, now)
	if err != nil || b.Status != BookingRequested {
		t.Fatalf("request: %v %+v", err, b)
	}
	if b, _ := NewBooking(v, in, true, now); b.Status != BookingBooked {
		t.Fatalf("direct booking: %+v", b)
	}
	cases := map[string]struct {
		mod  func(*BookingInput)
		want string
	}{
		"in the past":   {func(in *BookingInput) { in.Start, in.End = now.Add(-time.Hour), now.Add(time.Hour) }, "facilities.in_past"},
		"end first":     {func(in *BookingInput) { in.End = in.Start }, string(apperr.CodeBadRequest)},
		"too long":      {func(in *BookingInput) { in.End = in.Start.Add(15 * time.Hour) }, string(apperr.CodeBadRequest)},
		"no purpose":    {func(in *BookingInput) { in.Purpose = " " }, string(apperr.CodeBadRequest)},
		"over capacity": {func(in *BookingInput) { in.People = 41 }, "facilities.over_capacity"},
		"nobody":        {func(in *BookingInput) { in.People = 0 }, string(apperr.CodeBadRequest)},
		"too far ahead": {func(in *BookingInput) {
			in.Start, in.End = now.Add(400*24*time.Hour), now.Add(400*24*time.Hour+time.Hour)
		}, string(apperr.CodeBadRequest)},
	}
	for name, c := range cases {
		x := in
		c.mod(&x)
		if _, err := NewBooking(v, x, true, now); code(err) != c.want {
			t.Errorf("%s: want %s, got %v", name, c.want, err)
		}
	}
}

func TestClashesAndOverlaps(t *testing.T) {
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	booked := Booking{ID: uuid.New(), Start: at(10), End: at(12), Status: BookingBooked}
	waiting := Booking{ID: uuid.New(), Start: at(11), End: at(13), Status: BookingRequested}
	cancelled := Booking{ID: uuid.New(), Start: at(9), End: at(14), Status: BookingCancelled}
	others := []Booking{booked, waiting, cancelled}
	if !Clashes(at(11), at(12), others, uuid.Nil) {
		t.Error("inside a booked booking clashes")
	}
	if Clashes(at(12), at(13), others, uuid.Nil) {
		t.Error("starting as a booking ends doesn't clash")
	}
	if Clashes(at(10), at(12), others, booked.ID) {
		t.Error("a booking doesn't clash with itself")
	}
	if Clashes(at(13), at(14), others, uuid.Nil) {
		t.Error("requests and cancelled bookings don't block")
	}
	approving := Booking{ID: uuid.New(), Start: at(12), End: at(14), Status: BookingRequested}
	if got := Overlapping(approving, others); len(got) != 1 || got[0].ID != waiting.ID {
		t.Errorf("overlapping requests: %+v", got)
	}
}

func TestBookingDecisions(t *testing.T) {
	by := uuid.New()
	b := Booking{Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), Status: BookingRequested, Version: 1}
	if err := b.Refuse(by, " ", now); err == nil {
		t.Fatal("refusing needs a reason")
	}
	if err := b.Approve(by, "Porters open at 08:30", now); err != nil || b.Status != BookingBooked || b.Version != 2 {
		t.Fatalf("approve: %v %+v", err, b)
	}
	if err := b.Approve(by, "", now); code(err) != "facilities.wrong_status" {
		t.Fatalf("approving twice: %v", err)
	}
	if err := b.Cancel(by, "", now.Add(90*time.Minute)); err != ErrStarted {
		t.Fatalf("cancelling once started: %v", err)
	}
	if err := b.Cancel(by, "Class moved", now); err != nil || b.Status != BookingCancelled {
		t.Fatalf("cancel: %v %+v", err, b)
	}
	if !(Booking{Status: BookingBooked, End: now}).Used(now) {
		t.Error("a booked booking whose end has passed is used")
	}
}

func TestTicketLifecycle(t *testing.T) {
	venue := uuid.New()
	if _, err := NewTicket(TicketInput{Problem: "Leak"}, now); err == nil {
		t.Fatal("a ticket needs a venue or a location")
	}
	tk, err := NewTicket(TicketInput{VenueID: &venue, Problem: "Projector won't switch on", Urgent: true}, now)
	if err != nil || tk.Priority != PriorityUrgent || tk.Status != TicketReported {
		t.Fatalf("report: %v %+v", err, tk)
	}
	if err := tk.Start(); code(err) != "facilities.wrong_status" {
		t.Fatalf("starting before it is assigned: %v", err)
	}
	tech := uuid.New()
	if err := tk.Assign(tech, "soon", "", now); err == nil {
		t.Fatal("a priority must be normal or urgent")
	}
	if err := tk.Assign(tech, PriorityUrgent, "Class at 10:00", now); err != nil || tk.Status != TicketAssigned {
		t.Fatalf("assign: %v %+v", err, tk)
	}
	if err := tk.Start(); err != nil || tk.Status != TicketInProgress {
		t.Fatalf("start: %v", err)
	}
	if err := tk.Done(now); err != nil || tk.StatusAt(now) != TicketDone {
		t.Fatalf("done: %v", err)
	}
	if err := tk.Reopen(now.Add(time.Hour)); err != nil || tk.Status != TicketReported || tk.Reopened != 1 || tk.DoneAt != nil {
		t.Fatalf("reopen: %v %+v", err, tk)
	}
	_ = tk.Assign(tech, PriorityUrgent, "", now)
	_ = tk.Done(now)
	later := now.Add(CloseAfter)
	if tk.StatusAt(later) != TicketClosed || tk.Open(later) {
		t.Fatalf("a done ticket closes by itself after %s: %s", CloseAfter, tk.StatusAt(later))
	}
	if err := tk.Reopen(later); err != ErrReopenWithheld {
		t.Fatalf("reopening a closed ticket: %v", err)
	}
	tk2, _ := NewTicket(TicketInput{Location: "Hall B · Room C-214", Problem: "Window latch broken"}, now)
	_ = tk2.Assign(tech, PriorityNormal, "", now)
	_ = tk2.Done(now)
	if err := tk2.Close(now.Add(time.Hour)); err != nil || tk2.Status != TicketClosed {
		t.Fatalf("close: %v", err)
	}
}

func TestReference(t *testing.T) {
	if got := Reference(PrefixBooking, 2026, 123); got != "BK-2026-000123" {
		t.Fatal(got)
	}
}
