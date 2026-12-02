package notification

import (
	"encoding/json"

	"github.com/google/uuid"
)

// Rule turns one event type into a notification (ADR-013's policy table). Producing modules
// publish facts; this table decides who hears about them, what it says and where it links.
// Adding a notification is a row here and two catalogue keys.
type Rule struct {
	Event      string   // outbox event type
	Subscriber string   // the subscription's name
	Kinds      []string // every kind Build can return (their templates are checked at start-up)
	Critical   bool     // can't be muted; later: SMS when push isn't delivered (NFR-DEV-04)
	Build      func(payload []byte) (Draft, error)
}

// Draft is what a rule makes of an event. Exactly one of StudentID and PersonID is set; Skip means
// the event concerns nobody to notify.
type Draft struct {
	StudentID *uuid.UUID
	PersonID  *uuid.UUID
	Kind      string
	Params    map[string]string
	Link      Link
	Skip      bool
}

func decode[T any](payload []byte) (T, error) {
	var v T
	err := json.Unmarshal(payload, &v)
	return v, err
}

func forStudent(id uuid.UUID, kind string, params map[string]string, link Link) Draft {
	if params == nil {
		params = map[string]string{}
	}
	return Draft{StudentID: &id, Kind: kind, Params: params, Link: link}
}

func link(screen string, kv ...string) Link {
	l := Link{Screen: screen, Params: map[string]string{}}
	for i := 0; i+1 < len(kv); i += 2 {
		l.Params[kv[i]] = kv[i+1]
	}
	return l
}

// Rules is the Wave 1 minimum (S-26): every event that exists today and affects a student.
// Not yet: registration window reminders, timetable and exam changes, requests (M27).
var Rules = []Rule{
	{Event: "lifecycle.StudentEnrolled.v1", Subscriber: "comms.notification.matricule_issued", Kinds: []string{"matricule_issued"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				PersonID  uuid.UUID `json:"personId"`
				Matricule string    `json:"matricule"`
			}](p)
			return Draft{PersonID: &e.PersonID, Kind: "matricule_issued", Params: map[string]string{"matricule": e.Matricule},
				Link: link(ScreenProfile)}, err
		}},
	{Event: "lifecycle.DocumentReviewed.v1", Subscriber: "comms.notification.document_reviewed",
		Kinds: []string{"document_accepted", "document_rejected"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				Detail    string    `json:"detail"`
				Accepted  *bool     `json:"accepted"`
			}](p)
			kind := "document_rejected"
			if e.Accepted != nil && *e.Accepted {
				kind = "document_accepted"
			}
			return forStudent(e.StudentID, kind, map[string]string{"document": e.Detail}, link(ScreenDocuments, "requirement", e.Detail)), err
		}},
	{Event: "lifecycle.StudentStatusChanged.v1", Subscriber: "comms.notification.status_changed", Kinds: []string{"status_changed"},
		Critical: true,
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				To        string    `json:"to"`
			}](p)
			return forStudent(e.StudentID, "status_changed", map[string]string{"status": e.To}, link(ScreenProfile)), err
		}},
	{Event: "lifecycle.RecordCorrected.v1", Subscriber: "comms.notification.record_corrected", Kinds: []string{"record_corrected"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				Detail    string    `json:"detail"`
			}](p)
			return forStudent(e.StudentID, "record_corrected", map[string]string{"field": e.Detail}, link(ScreenProfile)), err
		}},
	// The receipt comes once the payment is applied to the invoice, so one notification says both.
	{Event: "finance.ReceiptIssued.v1", Subscriber: "comms.notification.payment_confirmed", Kinds: []string{"payment_confirmed"},
		Critical: true,
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID     uuid.UUID `json:"studentId"`
				ReceiptID     uuid.UUID `json:"receiptId"`
				ReceiptNumber string    `json:"receiptNumber"`
			}](p)
			return forStudent(e.StudentID, "payment_confirmed", map[string]string{"receipt": e.ReceiptNumber},
				link(ScreenReceipt, "receiptId", e.ReceiptID.String())), err
		}},
	{Event: "finance.PaymentFailed.v1", Subscriber: "comms.notification.payment_failed", Kinds: []string{"payment_failed"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				PaymentID uuid.UUID `json:"paymentId"`
				StudentID uuid.UUID `json:"studentId"`
			}](p)
			return forStudent(e.StudentID, "payment_failed", nil, link(ScreenPayment, "paymentId", e.PaymentID.String())), err
		}},
	// The cashier's reason can quote amounts, so it stays on the slip screen.
	{Event: "finance.BankSlipRejected.v1", Subscriber: "comms.notification.bank_slip_rejected", Kinds: []string{"bank_slip_rejected"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				SlipID    uuid.UUID `json:"slipId"`
				StudentID uuid.UUID `json:"studentId"`
			}](p)
			return forStudent(e.StudentID, "bank_slip_rejected", nil, link(ScreenBankSlip, "slipId", e.SlipID.String())), err
		}},
	{Event: "finance.HoldPlaced.v1", Subscriber: "comms.notification.hold_placed", Kinds: []string{"hold_placed"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				Kind      string    `json:"kind"`
			}](p)
			return forStudent(e.StudentID, "hold_placed", map[string]string{"hold": e.Kind}, link(ScreenFees)), err
		}},
	{Event: "finance.HoldLifted.v1", Subscriber: "comms.notification.hold_lifted", Kinds: []string{"hold_lifted"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				Kind      string    `json:"kind"`
			}](p)
			return forStudent(e.StudentID, "hold_lifted", map[string]string{"hold": e.Kind}, link(ScreenFees)), err
		}},
	// A jury's results published (M15, A-20): only that they are out, never a grade or GPA.
	{Event: "assessment.ResultPublished.v1", Subscriber: "comms.notification.results_published", Kinds: []string{"results_published"},
		Critical: true,
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID  uuid.UUID `json:"studentId"`
				SemesterID uuid.UUID `json:"semesterId"`
			}](p)
			return forStudent(e.StudentID, "results_published", nil, link(ScreenResults, "semesterId", e.SemesterID.String())), err
		}},
	// A published grade changed after an appeal, or a resit was recorded (M15, A-21): which course,
	// never the grade (BR-ACCESS-007).
	{Event: "assessment.GradeChanged.v1", Subscriber: "comms.notification.grade_changed", Kinds: []string{"grade_changed", "resit_recorded"},
		Critical: true,
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID  uuid.UUID `json:"studentId"`
				SemesterID uuid.UUID `json:"semesterId"`
				CourseCode string    `json:"courseCode"`
				Kind       string    `json:"kind"`
			}](p)
			kind := "grade_changed"
			if e.Kind == "resit" {
				kind = "resit_recorded"
			}
			return forStudent(e.StudentID, kind, map[string]string{"course": e.CourseCode}, link(ScreenResults, "semesterId", e.SemesterID.String())), err
		}},
	{Event: "lifecycle.StudentRegistered.v1", Subscriber: "comms.notification.registered", Kinds: []string{"registered"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				Reference string    `json:"reference"`
			}](p)
			return forStudent(e.StudentID, "registered", map[string]string{"reference": e.Reference}, link(ScreenRegistration)), err
		}},
	{Event: "lifecycle.RegistrationChanged.v1", Subscriber: "comms.notification.registration_changed", Kinds: []string{"registration_changed"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
			}](p)
			return forStudent(e.StudentID, "registration_changed", nil, link(ScreenRegistration)), err
		}},
	{Event: "lifecycle.RegistrationExceptionDecided.v1", Subscriber: "comms.notification.registration_exception",
		Kinds: []string{"late_approved", "late_refused", "over_credit_approved", "over_credit_refused"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[struct {
				StudentID uuid.UUID `json:"studentId"`
				Kind      string    `json:"kind"`
				Status    string    `json:"status"`
			}](p)
			if e.Status != "approved" && e.Status != "refused" {
				return Draft{Skip: true}, err
			}
			return forStudent(e.StudentID, e.Kind+"_"+e.Status, nil, link(ScreenRegistration)), err
		}},
}

// Admissions (M05) tells the applicant about their application and offer, and the Dean and the
// officer about a faculty's list (in-app only).
var admissionRules = []Rule{
	{Event: "admissions.ApplicationNeedsInfo.v1", Subscriber: "comms.notification.admission_needs_info", Kinds: []string{"admission_needs_info"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[admissionEvent](p)
			return Draft{PersonID: &e.PersonID, Kind: "admission_needs_info", Params: map[string]string{"number": e.Number, "document": e.Document},
				Link: link(ScreenApplication, "applicationId", e.ApplicationID.String())}, err
		}},
	{Event: "admissions.DecisionLetterSent.v1", Subscriber: "comms.notification.admission_letter",
		Kinds: []string{"admission_admitted", "admission_waitlisted", "admission_not_admitted"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[admissionEvent](p)
			kind := "admission_" + e.Status
			if e.Status != "admitted" && e.Status != "waitlisted" && e.Status != "not_admitted" {
				return Draft{Skip: true}, err
			}
			return Draft{PersonID: &e.PersonID, Kind: kind, Params: map[string]string{"number": e.Number},
				Link: link(ScreenApplication, "applicationId", e.ApplicationID.String())}, err
		}},
	// A list offer is announced by its letter; a waitlist offer needs its own notice (72 hours).
	{Event: "admissions.OfferMade.v1", Subscriber: "comms.notification.admission_waitlist_offer", Kinds: []string{"admission_waitlist_offer"},
		Critical: true,
		Build: func(p []byte) (Draft, error) {
			e, err := decode[admissionEvent](p)
			if e.Kind != "waitlist" {
				return Draft{Skip: true}, err
			}
			return Draft{PersonID: &e.PersonID, Kind: "admission_waitlist_offer", Params: map[string]string{},
				Link: link(ScreenApplication, "applicationId", e.ApplicationID.String())}, err
		}},
	{Event: "admissions.OfferLapsed.v1", Subscriber: "comms.notification.admission_offer_lapsed", Kinds: []string{"admission_offer_lapsed"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[admissionEvent](p)
			return Draft{PersonID: &e.PersonID, Kind: "admission_offer_lapsed", Params: map[string]string{},
				Link: link(ScreenApplication, "applicationId", e.ApplicationID.String())}, err
		}},
	{Event: "admissions.AdmissionListSent.v1", Subscriber: "comms.notification.admission_list_sent", Kinds: []string{"admission_list_sent"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[admissionEvent](p)
			if e.DeanPersonID == nil {
				return Draft{Skip: true}, err
			}
			return Draft{PersonID: e.DeanPersonID, Kind: "admission_list_sent", Params: map[string]string{"list": e.Label},
				Link: link(ScreenAdmissionList, "intakeId", e.IntakeID.String(), "facultyId", e.FacultyID.String())}, err
		}},
	{Event: "admissions.AdmissionListReturned.v1", Subscriber: "comms.notification.admission_list_returned", Kinds: []string{"admission_list_returned"},
		Build: func(p []byte) (Draft, error) {
			e, err := decode[admissionEvent](p)
			if e.SenderPersonID == nil {
				return Draft{Skip: true}, err
			}
			return Draft{PersonID: e.SenderPersonID, Kind: "admission_list_returned", Params: map[string]string{"list": e.Label},
				Link: link(ScreenAdmissionList, "intakeId", e.IntakeID.String(), "facultyId", e.FacultyID.String())}, err
		}},
}

// admissionEvent is the part of the admissions events notifications read.
type admissionEvent struct {
	ApplicationID  uuid.UUID  `json:"applicationId"`
	IntakeID       uuid.UUID  `json:"intakeId"`
	FacultyID      uuid.UUID  `json:"facultyId"`
	PersonID       uuid.UUID  `json:"personId"`
	Number         string     `json:"number"`
	Status         string     `json:"status"`
	Kind           string     `json:"kind"`
	Document       string     `json:"document"`
	Label          string     `json:"label"`
	SenderPersonID *uuid.UUID `json:"senderPersonId"`
	DeanPersonID   *uuid.UUID `json:"deanPersonId"`
}

func init() { Rules = append(Rules, admissionRules...) }

// TemplateKeys lists the catalogue keys the rules need (the start-up i18n check).
func TemplateKeys() []string {
	var keys []string
	for _, r := range Rules {
		for _, k := range r.Kinds {
			keys = append(keys, "notification."+k+".title", "notification."+k+".body")
		}
	}
	return keys
}
