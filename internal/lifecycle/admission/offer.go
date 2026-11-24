package admission

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// OfferKind: from the approved list (letters), or a place released to the waitlist.
type OfferKind string

const (
	OfferFromList     OfferKind = "list"
	OfferFromWaitlist OfferKind = "waitlist"
)

// OfferStatus is State Machines §3.3.
type OfferStatus string

const (
	OfferMade     OfferStatus = "made"
	OfferAccepted OfferStatus = "accepted"
	OfferDeclined OfferStatus = "declined"
	OfferLapsed   OfferStatus = "lapsed"
	OfferPaid     OfferStatus = "paid"
)

// Live: the offer still holds a place and may become paid.
func (s OfferStatus) Live() bool { return s == OfferMade || s == OfferAccepted }

// Holds: the offer takes one of the programme's places (live or paid).
func (s OfferStatus) Holds() bool { return s.Live() || s == OfferPaid }

// Offer is a place offered to an applicant in one programme.
type Offer struct {
	ID            uuid.UUID
	ApplicationID uuid.UUID
	ProgrammeID   uuid.UUID
	Kind          OfferKind
	Status        OfferStatus
	Deadline      time.Time // accept and pay by then, or it lapses
	RespondedAt   *time.Time
	FeeRef        string
	PaidOn        *time.Time
	RecordedBy    *uuid.UUID
	Version       int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NewOffer makes an offer.
func NewOffer(id, application, programme uuid.UUID, kind OfferKind, deadline, now time.Time) Offer {
	return Offer{ID: id, ApplicationID: application, ProgrammeID: programme, Kind: kind, Status: OfferMade, Deadline: deadline,
		Version: 1, CreatedAt: now, UpdatedAt: now}
}

func (o *Offer) touch(now time.Time) { o.Version, o.UpdatedAt = o.Version+1, now }

// Accept: the applicant accepts before the deadline.
func (o *Offer) Accept(now time.Time) error {
	if o.Status != OfferMade {
		return wrongStatus(o.Status, OfferMade)
	}
	if now.After(o.Deadline) {
		return ErrOfferExpired
	}
	o.Status, o.RespondedAt = OfferAccepted, &now
	o.touch(now)
	return nil
}

// Decline: the applicant declines; the place goes back to the waitlist.
func (o *Offer) Decline(now time.Time) error {
	if o.Status != OfferMade {
		return wrongStatus(o.Status, OfferMade)
	}
	o.Status, o.RespondedAt = OfferDeclined, &now
	o.touch(now)
	return nil
}

// Lapse: not accepted, or accepted but not paid, by the deadline (the job). The place is freed.
func (o *Offer) Lapse(now time.Time) bool {
	if !o.Status.Live() || !now.After(o.Deadline) {
		return false
	}
	o.Status = OfferLapsed
	o.touch(now)
	return true
}

// Pay: an officer records the acceptance fee; the person goes to the ready list.
func (o *Offer) Pay(ref string, paidOn time.Time, by uuid.UUID, now time.Time) error {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 60 {
		return invalid("reference", "1 to 60 characters")
	}
	if o.Status != OfferAccepted {
		return wrongStatus(o.Status, OfferAccepted)
	}
	o.Status, o.FeeRef, o.PaidOn, o.RecordedBy = OfferPaid, ref, &paidOn, &by
	o.touch(now)
	return nil
}

// Free is how many of a programme's places no offer holds (never below 0): a programme never has
// more live and paid offers than places.
func Free(places int, offers []Offer) int {
	held := 0
	for _, o := range offers {
		if o.Status.Holds() {
			held++
		}
	}
	return max(places-held, 0)
}

// Board is one programme's offers at a glance.
type Board struct {
	ProgrammeID                                     uuid.UUID
	Places                                          int
	Offered, Accepted, Paid, Declined, Lapsed, Free int
	Waitlisted                                      int
}

// Tally counts a programme's offers.
func Tally(p IntakeProgramme, offers []Offer, waitlisted int) Board {
	b := Board{ProgrammeID: p.ProgrammeID, Places: p.Places, Waitlisted: waitlisted}
	for _, o := range offers {
		if o.ProgrammeID != p.ProgrammeID {
			continue
		}
		b.Offered++
		switch o.Status {
		case OfferAccepted:
			b.Accepted++
		case OfferPaid:
			b.Paid++
		case OfferDeclined:
			b.Declined++
		case OfferLapsed:
			b.Lapsed++
		}
	}
	var mine []Offer
	for _, o := range offers {
		if o.ProgrammeID == p.ProgrammeID {
			mine = append(mine, o)
		}
	}
	b.Free = Free(p.Places, mine)
	return b
}
