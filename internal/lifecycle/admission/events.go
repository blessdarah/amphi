package admission

import (
	"time"

	"github.com/google/uuid"

	"unisys/internal/audit"
)

// Events this package publishes (admissions.<Name>.v1, LLD M05 §8).
const (
	EventIntakeOpened          = "admissions.IntakeOpened.v1"
	EventIntakeClosed          = "admissions.IntakeClosed.v1"
	EventApplicationSubmitted  = "admissions.ApplicationSubmitted.v1"
	EventApplicationNeedsInfo  = "admissions.ApplicationNeedsInfo.v1"
	EventApplicationDecided    = "admissions.ApplicationDecided.v1"
	EventLetterSent            = "admissions.DecisionLetterSent.v1" // the applicant's outcome is out: admitted, waitlisted or not admitted
	EventListSent              = "admissions.AdmissionListSent.v1"
	EventListApproved          = "admissions.AdmissionListApproved.v1"
	EventListReturned          = "admissions.AdmissionListReturned.v1"
	EventOfferMade             = "admissions.OfferMade.v1"
	EventOfferAccepted         = "admissions.OfferAccepted.v1"
	EventOfferDeclined         = "admissions.OfferDeclined.v1"
	EventOfferLapsed           = "admissions.OfferLapsed.v1"
	EventAdmissionFeeConfirmed = "admissions.AdmissionFeeConfirmed.v1" // → M06's ready list
)

var EventTypes = []string{EventIntakeOpened, EventIntakeClosed, EventApplicationSubmitted, EventApplicationNeedsInfo,
	EventApplicationDecided, EventLetterSent, EventListSent, EventListApproved, EventListReturned, EventOfferMade,
	EventOfferAccepted, EventOfferDeclined, EventOfferLapsed, EventAdmissionFeeConfirmed}

// IntakeChanged: an intake opened or closed.
type IntakeChanged struct {
	Type     string       `json:"-"`
	IntakeID uuid.UUID    `json:"intakeId"`
	Code     string       `json:"code"`
	Status   IntakeStatus `json:"status"`
}

func (e IntakeChanged) EventType() string      { return e.Type }
func (e IntakeChanged) AggregateID() uuid.UUID { return e.IntakeID }

// ApplicationChanged: submitted, needs info, decided, or its letter sent. No personal details
// beyond the person's id (notifications reach them by it).
type ApplicationChanged struct {
	Type          string     `json:"-"`
	ApplicationID uuid.UUID  `json:"applicationId"`
	IntakeID      uuid.UUID  `json:"intakeId"`
	PersonID      uuid.UUID  `json:"personId"`
	Number        string     `json:"number"`
	Status        Status     `json:"status"`
	ProgrammeID   *uuid.UUID `json:"programmeId,omitempty"`
	Document      string     `json:"document,omitempty"` // needs info: the document to upload again
	Deadline      *time.Time `json:"deadline,omitempty"`
}

func (e ApplicationChanged) EventType() string      { return e.Type }
func (e ApplicationChanged) AggregateID() uuid.UUID { return e.ApplicationID }

func appEvent(typ string, a Application) ApplicationChanged {
	return ApplicationChanged{Type: typ, ApplicationID: a.ID, IntakeID: a.IntakeID, PersonID: a.PersonID, Number: a.Number,
		Status: a.Status, ProgrammeID: a.DecisionProgrammeID}
}

// ListChanged: a faculty's list sent, approved or returned. DeanPersonID is who it waits on
// (sent), SenderPersonID who sent it (approved, returned).
type ListChanged struct {
	Type           string     `json:"-"`
	ListID         uuid.UUID  `json:"listId"`
	IntakeID       uuid.UUID  `json:"intakeId"`
	FacultyID      uuid.UUID  `json:"facultyId"`
	Round          int        `json:"round"`
	Status         ListStatus `json:"status"`
	Label          string     `json:"label"`
	SenderPersonID *uuid.UUID `json:"senderPersonId,omitempty"`
	DeanPersonID   *uuid.UUID `json:"deanPersonId,omitempty"`
}

func (e ListChanged) EventType() string      { return e.Type }
func (e ListChanged) AggregateID() uuid.UUID { return e.ListID }

// OfferChanged: an offer made, accepted, declined or lapsed.
type OfferChanged struct {
	Type          string      `json:"-"`
	OfferID       uuid.UUID   `json:"offerId"`
	ApplicationID uuid.UUID   `json:"applicationId"`
	PersonID      uuid.UUID   `json:"personId"`
	ProgrammeID   uuid.UUID   `json:"programmeId"`
	Kind          OfferKind   `json:"kind"`
	Status        OfferStatus `json:"status"`
	Deadline      time.Time   `json:"deadline"`
}

func (e OfferChanged) EventType() string      { return e.Type }
func (e OfferChanged) AggregateID() uuid.UUID { return e.OfferID }

func offerEvent(typ string, o Offer, person uuid.UUID) OfferChanged {
	return OfferChanged{Type: typ, OfferID: o.ID, ApplicationID: o.ApplicationID, PersonID: person, ProgrammeID: o.ProgrammeID,
		Kind: o.Kind, Status: o.Status, Deadline: o.Deadline}
}

// FeeConfirmed is admissions.AdmissionFeeConfirmed.v1: M06 puts the person on its ready list
// (id = the application's), and matriculation reuses their person and user (ADR-006, S-01).
type FeeConfirmed struct {
	ApplicationID uuid.UUID `json:"applicationId"`
	OfferID       uuid.UUID `json:"offerId"`
	Number        string    `json:"number"`
	PersonID      uuid.UUID `json:"personId"`
	UserID        uuid.UUID `json:"userId"`
	ProgrammeID   uuid.UUID `json:"programmeId"`
	IntakeYear    int       `json:"intakeYear"` // the academic year's start: 2026 for 2026/27
	FamilyName    string    `json:"familyName"`
	GivenNames    string    `json:"givenNames"`
	DateOfBirth   string    `json:"dateOfBirth"` // YYYY-MM-DD
	PlaceOfBirth  string    `json:"placeOfBirth,omitempty"`
	Sex           string    `json:"sex,omitempty"`
	Nationality   string    `json:"nationality,omitempty"`
	Email         string    `json:"email"`
	Phone         string    `json:"phone,omitempty"`
}

func (e FeeConfirmed) EventType() string      { return EventAdmissionFeeConfirmed }
func (e FeeConfirmed) AggregateID() uuid.UUID { return e.OfferID }

// Audit actions this package writes.
const (
	AuditIntakeCreate  audit.Action = "admission.intake.create"
	AuditIntakeUpdate  audit.Action = "admission.intake.update"
	AuditIntakeOpen    audit.Action = "admission.intake.open"
	AuditIntakeClose   audit.Action = "admission.intake.close"
	AuditIntakeArchive audit.Action = "admission.intake.archive"
	AuditIntakeDelete  audit.Action = "admission.intake.delete"
	AuditSignUp        audit.Action = "admission.applicant.sign_up"
	AuditContact       audit.Action = "admission.applicant.contact"
	AuditStart         audit.Action = "admission.application.start"
	AuditEdit          audit.Action = "admission.application.edit"
	AuditSubmit        audit.Action = "admission.application.submit"
	AuditWithdraw      audit.Action = "admission.application.withdraw"
	AuditFee           audit.Action = "admission.application.fee"
	AuditDocument      audit.Action = "admission.application.document"
	AuditScore         audit.Action = "admission.application.score"
	AuditFlag          audit.Action = "admission.application.flag"
	AuditDecide        audit.Action = "admission.application.decide"
	AuditReopen        audit.Action = "admission.application.reopen"
	AuditExpire        audit.Action = "admission.application.expire"
	AuditLetter        audit.Action = "admission.application.letter"
	AuditListSend      audit.Action = "admission.list.send"
	AuditListApprove   audit.Action = "admission.list.approve"
	AuditListReturn    audit.Action = "admission.list.return"
	AuditOfferMake     audit.Action = "admission.offer.make"
	AuditOfferAccept   audit.Action = "admission.offer.accept"
	AuditOfferDecline  audit.Action = "admission.offer.decline"
	AuditOfferLapse    audit.Action = "admission.offer.lapse"
	AuditAcceptanceFee audit.Action = "admission.offer.acceptance_fee"
)
