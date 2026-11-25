// Package student is M06 Enrolment & records (LLD M06 Student Records): the ready list and
// matriculation (A-13), student records and status changes (A-14), and what a student does
// with their own record (S-01 to S-05). Pure rules live in the files without ctx.
package student

import (
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusDeferred  Status = "deferred"
	StatusSuspended Status = "suspended"
	StatusWithdrawn Status = "withdrawn"
	StatusGraduated Status = "graduated"
)

// Origin is how a record came to exist.
type Origin string

const (
	OriginMatriculated Origin = "matriculated"
	OriginMigrated     Origin = "migrated" // brought over from the old system, with its matricule
)

// transitions is State Machines §3.5. Withdrawn and graduated are final; coming back after
// them is a re-admission (Readmit), which keeps the matricule (BR-LIFE-001).
var transitions = map[Status][]Status{
	StatusActive:    {StatusDeferred, StatusSuspended, StatusWithdrawn, StatusGraduated},
	StatusDeferred:  {StatusActive},
	StatusSuspended: {StatusActive, StatusWithdrawn},
}

// Contact is what the student edits themselves (S-02). A new phone stays unverified until the
// OTP flow exists, and nothing may rely on an unverified number for sign-in or recovery.
type Contact struct {
	Phone, Email, Address, EmergencyName, EmergencyPhone string
	PhoneVerified                                        bool
}

// Placement is where a student studies.
type Placement struct {
	ProgrammeID, CurriculumVersionID, FacultyID uuid.UUID
	Level                                       int
}

// Student is the aggregate root. The matricule has no setter (BR-LIFE-001).
type Student struct {
	ID                  uuid.UUID
	TenantID            uuid.UUID
	PersonID            uuid.UUID
	ApplicationID       uuid.UUID
	Matricule           string
	ProgrammeID         uuid.UUID
	CurriculumVersionID uuid.UUID
	FacultyID           uuid.UUID
	Level               int
	Category            string
	Status              Status
	Origin              Origin
	EntryYear           *int
	Contact             Contact
	Version             int
}

func (s Student) AuditView() any {
	return map[string]any{"id": s.ID, "matricule": s.Matricule, "status": s.Status, "level": s.Level,
		"programmeId": s.ProgrammeID, "curriculumVersionId": s.CurriculumVersionID, "facultyId": s.FacultyID}
}

// Placement is where the student studies now.
func (s Student) Placement() Placement {
	return Placement{ProgrammeID: s.ProgrammeID, CurriculumVersionID: s.CurriculumVersionID, FacultyID: s.FacultyID, Level: s.Level}
}

func (s *Student) place(p Placement) {
	s.ProgrammeID, s.CurriculumVersionID, s.FacultyID, s.Level = p.ProgrammeID, p.CurriculumVersionID, p.FacultyID, p.Level
}

// ChangeStatus moves along the allowed graph only.
func (s *Student) ChangeStatus(to Status) error {
	if !slices.Contains(transitions[s.Status], to) {
		return ErrInvalidTransition
	}
	s.Status = to
	s.Version++
	return nil
}

// Transfer moves an active student to another programme (US-M06-07, BR-FND-009).
func (s *Student) Transfer(to Placement) error {
	if s.Status != StatusActive {
		return ErrInvalidTransition
	}
	if to.ProgrammeID == s.ProgrammeID {
		return ErrSameProgramme
	}
	s.place(to)
	s.Version++
	return nil
}

// Readmit brings a withdrawn or graduated student back on a programme, under the same matricule.
func (s *Student) Readmit(to Placement) error {
	if s.Status != StatusWithdrawn && s.Status != StatusGraduated {
		return ErrAlreadyStudent
	}
	s.place(to)
	s.Status = StatusActive
	s.Version++
	return nil
}

// ContactChanges are the fields a student sends; nil leaves a field as it is.
type ContactChanges struct {
	Phone, Email, Address, EmergencyName, EmergencyPhone *string
}

// UpdateContact applies the changes. A changed phone becomes unverified.
func (s *Student) UpdateContact(ch ContactChanges) error {
	next := s.Contact
	set := func(to *string, from *string) {
		if from != nil {
			*to = strings.TrimSpace(*from)
		}
	}
	set(&next.Phone, ch.Phone)
	set(&next.Email, ch.Email)
	set(&next.Address, ch.Address)
	set(&next.EmergencyName, ch.EmergencyName)
	set(&next.EmergencyPhone, ch.EmergencyPhone)
	switch {
	case next.Phone != "" && !phonePattern.MatchString(next.Phone):
		return invalid("phone", "international format, e.g. +237670000000")
	case next.EmergencyPhone != "" && !phonePattern.MatchString(next.EmergencyPhone):
		return invalid("emergencyPhone", "international format, e.g. +237670000000")
	case next.Email == "" || !validEmail(next.Email):
		return invalid("email", "a valid address")
	case len(next.Address) > 300:
		return invalid("address", "at most 300 characters")
	case len(next.EmergencyName) > 200:
		return invalid("emergencyName", "at most 200 characters")
	}
	if next.Phone != s.Contact.Phone {
		next.PhoneVerified = false
	}
	s.Contact = next
	s.Version++
	return nil
}

// ---------- validation ----------

var (
	phonePattern    = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	categoryPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)
)

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ValidLevel: levels are 100, 200 … up to the programme's length.
func ValidLevel(level, years int) bool { return level >= 100 && level%100 == 0 && level <= years*100 }

// ---------- errors ----------

var (
	ErrNotFound          = apperr.NotFound("student.not_found")
	ErrInvalidTransition = apperr.Conflict("student.invalid_status_transition")
	ErrSameProgramme     = apperr.Invalid("student.same_programme", nil)
	ErrAlreadyStudent    = apperr.Conflict("student.already_student")
	ErrStale             = apperr.Conflict(apperr.CodeConflict)
	ErrUnknownProgramme  = apperr.Invalid("student.unknown_programme", nil)
	ErrUnknownCurriculum = apperr.Invalid("student.unknown_curriculum", nil)
	ErrInvalidLevel      = apperr.Invalid("student.invalid_level", nil)
	ErrNoFormat          = apperr.Conflict("student.no_matricule_format")
	ErrNoCurrentYear     = apperr.Conflict("student.no_current_year")
	ErrMatriculeTaken    = apperr.Conflict("student.matricule_taken")
	ErrMatriculeOverflow = apperr.Conflict("student.matricule_overflow")
	ErrLoginExists       = apperr.Conflict("student.login_exists")
	ErrIdentityDown      = &apperr.Error{Code: "student.identity_provider_unavailable", Status: 502}
	ErrCandidateNotFound = apperr.NotFound("student.candidate_not_found")
	ErrCandidateClosed   = apperr.Conflict("student.candidate_closed")
	ErrReferenceTaken    = apperr.Conflict("student.reference_taken")
	ErrEmailQueued       = apperr.Conflict("student.email_on_ready_list")
	ErrRequirementGone   = apperr.NotFound("student.requirement_not_found")
	ErrRequirementTaken  = apperr.Conflict("student.requirement_exists")
	ErrSubmissionGone    = apperr.NotFound("student.document_not_found")
	ErrAlreadyAccepted   = apperr.Conflict("student.document_accepted")
	ErrNotAwaitingReview = apperr.Conflict("student.document_not_uploaded")
	ErrOwnDocument       = &apperr.Error{Code: "student.own_document", Status: 403}
	ErrCorrectionGone    = apperr.NotFound("student.correction_not_found")
	ErrCorrectionOpen    = apperr.Conflict("student.correction_open")
	ErrCorrectionState   = apperr.Conflict("student.correction_wrong_state")
	ErrOwnCorrection     = &apperr.Error{Code: "student.own_correction", Status: 403}
	ErrRequestGone       = apperr.NotFound("student.request_not_found")
	ErrRequestOpen       = apperr.Conflict("student.request_open")
	ErrRequestState      = apperr.Conflict("student.request_wrong_state")
	ErrOwnRequest        = &apperr.Error{Code: "student.own_request", Status: 403}
	ErrKindNotAllowed    = &apperr.Error{Code: "student.request_kind_not_allowed", Status: 403}
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"student.not_found", "student.invalid_status_transition", "student.same_programme",
	"student.already_student", "student.unknown_programme", "student.unknown_curriculum", "student.invalid_level",
	"student.no_matricule_format", "student.no_current_year", "student.matricule_taken", "student.matricule_overflow",
	"student.login_exists", "student.identity_provider_unavailable", "student.candidate_not_found", "student.candidate_closed",
	"student.reference_taken", "student.email_on_ready_list", "student.requirement_not_found", "student.requirement_exists",
	"student.document_not_found", "student.document_accepted", "student.document_not_uploaded", "student.own_document",
	"student.correction_not_found", "student.correction_open", "student.correction_wrong_state", "student.own_correction",
	"student.request_not_found", "student.request_open", "student.request_wrong_state", "student.own_request",
	"student.request_kind_not_allowed", "student.file_not_linked"}

// ---------- the ready list (A-13) ----------

type CandidateStatus string

const (
	CandidateReady        CandidateStatus = "ready"
	CandidateMatriculated CandidateStatus = "matriculated"
	CandidateRemoved      CandidateStatus = "removed"
)

// CandidateInput is someone admitted and ready to matriculate. Admissions (M05) will fill the
// list later; until then the registrar does.
type CandidateInput struct {
	Reference, FamilyName, GivenNames string
	DateOfBirth                       time.Time
	PlaceOfBirth, Sex, Nationality    string
	Email, Phone                      string
	ProgrammeID                       uuid.UUID
	CurriculumVersionID               *uuid.UUID // nil: the version in force for the entry year
	Level                             int
	Category                          string
	EntryYear                         int
}

type Candidate struct {
	ID uuid.UUID
	CandidateInput
	Status    CandidateStatus
	PersonID  *uuid.UUID // set when admissions (M05) sent them: matriculation reuses this person and their user
	Matricule string     // reserved at the first attempt, so a retry keeps it
	StudentID *uuid.UUID
	LastError string
	CreatedBy uuid.UUID
	Version   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Check normalises an input and applies the rules that need no database.
func (in CandidateInput) Check(now time.Time) (CandidateInput, error) {
	for _, f := range []*string{&in.Reference, &in.FamilyName, &in.GivenNames, &in.PlaceOfBirth, &in.Nationality, &in.Email, &in.Phone} {
		*f = strings.TrimSpace(*f)
	}
	in.Reference, in.Sex, in.Email, in.Category = strings.ToUpper(in.Reference), strings.ToLower(strings.TrimSpace(in.Sex)),
		strings.ToLower(in.Email), strings.ToLower(strings.TrimSpace(in.Category))
	switch {
	case in.Reference == "" || len(in.Reference) > 40:
		return in, invalid("reference", "1-40 characters")
	case in.FamilyName == "" || len(in.FamilyName) > 100:
		return in, invalid("familyName", "1-100 characters")
	case in.GivenNames == "" || len(in.GivenNames) > 100:
		return in, invalid("givenNames", "1-100 characters")
	case in.DateOfBirth.IsZero() || !in.DateOfBirth.Before(now):
		return in, invalid("dateOfBirth", "a date in the past")
	case in.Sex != "" && in.Sex != "female" && in.Sex != "male":
		return in, invalid("sex", "female or male")
	case !validEmail(in.Email):
		return in, invalid("email", "a valid address")
	case in.Phone != "" && !phonePattern.MatchString(in.Phone):
		return in, invalid("phone", "international format, e.g. +237670000000")
	case !categoryPattern.MatchString(in.Category):
		return in, invalid("category", "lower-case letters, digits and _")
	case in.EntryYear < 2000 || in.EntryYear > now.Year()+1:
		return in, invalid("entryYear", "a year from 2000 to next year")
	}
	return in, nil
}

// ---------- required documents (S-03) ----------

type DocumentStatus string

const (
	DocumentUploaded DocumentStatus = "uploaded"
	DocumentAccepted DocumentStatus = "accepted"
	DocumentRejected DocumentStatus = "rejected"
)

var requirementCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

type Requirement struct {
	ID             uuid.UUID
	Code           string
	NameEN, NameFR string
	Required       bool
	Active         bool
	Version        int
}

func (r Requirement) check() error {
	switch {
	case !requirementCode.MatchString(r.Code):
		return invalid("code", "lower-case letters, digits and _")
	case r.NameEN == "" || len(r.NameEN) > 200:
		return invalid("nameEn", "1-200 characters")
	case r.NameFR == "" || len(r.NameFR) > 200:
		return invalid("nameFr", "1-200 characters")
	}
	return nil
}

type Submission struct {
	ID            uuid.UUID
	StudentID     uuid.UUID
	RequirementID uuid.UUID
	FileID        uuid.UUID
	Status        DocumentStatus
	ReviewedBy    *uuid.UUID
	ReviewedAt    *time.Time
	RejectReason  string
	Version       int
	UpdatedAt     time.Time
}

// Replace is a new upload: not once a document is accepted.
func (d *Submission) Replace(file uuid.UUID, now time.Time) error {
	if d.Status == DocumentAccepted {
		return ErrAlreadyAccepted
	}
	d.FileID, d.Status, d.ReviewedBy, d.ReviewedAt, d.RejectReason = file, DocumentUploaded, nil, nil, ""
	d.Version, d.UpdatedAt = d.Version+1, now
	return nil
}

// Review accepts or rejects (with a reason) a document waiting for review.
func (d *Submission) Review(accept bool, reason string, by uuid.UUID, now time.Time) error {
	if d.Status != DocumentUploaded {
		return ErrNotAwaitingReview
	}
	reason = strings.TrimSpace(reason)
	if !accept && (reason == "" || len(reason) > 500) {
		return invalid("reason", "required to reject, at most 500 characters")
	}
	d.Status, d.RejectReason = DocumentAccepted, ""
	if !accept {
		d.Status, d.RejectReason = DocumentRejected, reason
	}
	d.ReviewedBy, d.ReviewedAt, d.Version, d.UpdatedAt = &by, &now, d.Version+1, now
	return nil
}

// ---------- record corrections (S-04) ----------

type CorrectionStatus string

const (
	CorrectionSubmitted CorrectionStatus = "submitted"
	CorrectionNeedsInfo CorrectionStatus = "needs_info"
	CorrectionApproved  CorrectionStatus = "approved"
	CorrectionRejected  CorrectionStatus = "rejected"
)

// CorrectionFields are the locked identity fields a correction can change.
var CorrectionFields = []string{"family_name", "given_names", "date_of_birth", "place_of_birth", "sex", "nationality"}

// Person is the identity on a student's record.
type Person struct {
	ID                             uuid.UUID
	FamilyName, GivenNames         string
	DateOfBirth                    *time.Time
	PlaceOfBirth, Sex, Nationality string
}

// Value is the field's current text.
func (p Person) Value(field string) string {
	switch field {
	case "family_name":
		return p.FamilyName
	case "given_names":
		return p.GivenNames
	case "date_of_birth":
		if p.DateOfBirth != nil {
			return p.DateOfBirth.Format(time.DateOnly)
		}
	case "place_of_birth":
		return p.PlaceOfBirth
	case "sex":
		return p.Sex
	case "nationality":
		return p.Nationality
	}
	return ""
}

// Apply sets a field, with its rule.
func (p *Person) Apply(field, value string, now time.Time) error {
	value = strings.TrimSpace(value)
	switch field {
	case "family_name", "given_names":
		if value == "" || len(value) > 100 {
			return invalid("newValue", "1-100 characters")
		}
		if field == "family_name" {
			p.FamilyName = value
		} else {
			p.GivenNames = value
		}
	case "date_of_birth":
		t, err := time.Parse(time.DateOnly, value)
		if err != nil || !t.Before(now) {
			return invalid("newValue", "a date in the past, YYYY-MM-DD")
		}
		p.DateOfBirth = &t
	case "place_of_birth":
		if value == "" || len(value) > 100 {
			return invalid("newValue", "1-100 characters")
		}
		p.PlaceOfBirth = value
	case "sex":
		if value != "female" && value != "male" {
			return invalid("newValue", "female or male")
		}
		p.Sex = value
	case "nationality":
		if value == "" || len(value) > 100 {
			return invalid("newValue", "1-100 characters")
		}
		p.Nationality = value
	default:
		return invalid("field", strings.Join(CorrectionFields, ", "))
	}
	return nil
}

type Correction struct {
	ID          uuid.UUID
	StudentID   uuid.UUID
	Field       string
	OldValue    string
	NewValue    string
	Reason      string
	ProofFileID uuid.UUID
	Status      CorrectionStatus
	RequestedBy uuid.UUID
	DecidedBy   *uuid.UUID
	DecidedAt   *time.Time
	Note        string
	Version     int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (c *Correction) step(now time.Time) { c.Version, c.UpdatedAt = c.Version+1, now }

func (c *Correction) decide(to CorrectionStatus, by uuid.UUID, note string, noteNeeded bool, now time.Time) error {
	if c.Status != CorrectionSubmitted {
		return ErrCorrectionState
	}
	if c.RequestedBy == by {
		return ErrOwnCorrection
	}
	note = strings.TrimSpace(note)
	if (noteNeeded && note == "") || len(note) > 500 {
		return invalid("note", "required, at most 500 characters")
	}
	c.Status, c.Note = to, note
	if to != CorrectionNeedsInfo {
		c.DecidedBy, c.DecidedAt = &by, &now
	}
	c.step(now)
	return nil
}

// Approve, Reject and AskInfo are the registrar's three answers.
func (c *Correction) Approve(by uuid.UUID, note string, now time.Time) error {
	return c.decide(CorrectionApproved, by, note, false, now)
}
func (c *Correction) Reject(by uuid.UUID, note string, now time.Time) error {
	return c.decide(CorrectionRejected, by, note, true, now)
}
func (c *Correction) AskInfo(by uuid.UUID, note string, now time.Time) error {
	return c.decide(CorrectionNeedsInfo, by, note, true, now)
}

// Reply is the requester's answer to "needs info": a new value or proof, back to the registry.
func (c *Correction) Reply(newValue string, proof *uuid.UUID, now time.Time) error {
	if c.Status != CorrectionNeedsInfo {
		return ErrCorrectionState
	}
	if v := strings.TrimSpace(newValue); v != "" {
		c.NewValue = v
	}
	if proof != nil {
		c.ProofFileID = *proof
	}
	c.Status, c.Note = CorrectionSubmitted, ""
	c.step(now)
	return nil
}

// ---------- status changes (S-05, A-14) ----------

type RequestKind string

const (
	KindDefer     RequestKind = "defer"
	KindWithdraw  RequestKind = "withdraw"
	KindReturn    RequestKind = "return"
	KindSuspend   RequestKind = "suspend"
	KindReinstate RequestKind = "reinstate"
	KindExclude   RequestKind = "exclude"
	KindTransfer  RequestKind = "transfer"
)

// requestMoves: the status a kind starts from, and the status it ends in.
var requestMoves = map[RequestKind][2]Status{
	KindDefer:     {StatusActive, StatusDeferred},
	KindWithdraw:  {StatusActive, StatusWithdrawn},
	KindReturn:    {StatusDeferred, StatusActive},
	KindSuspend:   {StatusActive, StatusSuspended},
	KindReinstate: {StatusSuspended, StatusActive},
	KindExclude:   {StatusSuspended, StatusWithdrawn},
	KindTransfer:  {StatusActive, StatusActive},
}

// SelfService is what a student may ask for themselves (S-05).
func (k RequestKind) SelfService() bool {
	return k == KindDefer || k == KindWithdraw || k == KindReturn
}

type RequestStatus string

const (
	RequestSubmitted RequestStatus = "submitted"
	RequestReturned  RequestStatus = "returned"
	RequestApproved  RequestStatus = "approved"
	RequestRejected  RequestStatus = "rejected"
	RequestRecorded  RequestStatus = "recorded"
	RequestCancelled RequestStatus = "cancelled"
)

type StatusRequest struct {
	ID             uuid.UUID
	StudentID      uuid.UUID
	Kind           RequestKind
	Reason         string
	EffectiveOn    time.Time
	UntilOn        *time.Time
	EvidenceFileID *uuid.UUID
	ToProgrammeID  *uuid.UUID
	ToCurriculumID *uuid.UUID
	ToLevel        *int
	Status         RequestStatus
	RequestedBy    uuid.UUID
	DecidedBy      *uuid.UUID
	DecidedAt      *time.Time
	DecisionNote   string
	RecordedBy     *uuid.UUID
	RecordedAt     *time.Time
	Version        int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// NewStatusRequest checks a request against the student's status now.
func NewStatusRequest(id uuid.UUID, st Student, r StatusRequest, by uuid.UUID, now time.Time) (StatusRequest, error) {
	move, ok := requestMoves[r.Kind]
	if !ok {
		return r, invalid("kind", "defer, withdraw, return, suspend, reinstate, exclude or transfer")
	}
	if st.Status != move[0] {
		return r, ErrInvalidTransition
	}
	r.ID, r.StudentID, r.Reason, r.Status, r.RequestedBy = id, st.ID, strings.TrimSpace(r.Reason), RequestSubmitted, by
	r.Version, r.CreatedAt, r.UpdatedAt = 1, now, now
	if err := r.checkFields(); err != nil {
		return r, err
	}
	if r.Kind == KindTransfer && r.ToProgrammeID == nil {
		return r, invalid("toProgrammeId", "required for a transfer")
	}
	if r.Kind != KindTransfer && (r.ToProgrammeID != nil || r.ToCurriculumID != nil || r.ToLevel != nil) {
		return r, invalid("toProgrammeId", "only for a transfer")
	}
	return r, nil
}

func (r StatusRequest) checkFields() error {
	switch {
	case r.Reason == "" || len(r.Reason) > 500:
		return invalid("reason", "1-500 characters")
	case r.EffectiveOn.IsZero():
		return invalid("effectiveOn", "a date")
	case r.UntilOn != nil && !r.UntilOn.After(r.EffectiveOn):
		return invalid("untilOn", "after effectiveOn")
	case r.UntilOn != nil && r.Kind != KindDefer && r.Kind != KindSuspend:
		return invalid("untilOn", "only for a deferral or suspension")
	case r.Kind == KindDefer && r.UntilOn == nil:
		return invalid("untilOn", "required for a deferral: the return date")
	}
	return nil
}

func (r *StatusRequest) step(now time.Time) { r.Version, r.UpdatedAt = r.Version+1, now }

func (r *StatusRequest) decide(to RequestStatus, by uuid.UUID, note string, noteNeeded bool, now time.Time) error {
	if r.Status != RequestSubmitted {
		return ErrRequestState
	}
	if r.RequestedBy == by {
		return ErrOwnRequest
	}
	note = strings.TrimSpace(note)
	if (noteNeeded && note == "") || len(note) > 500 {
		return invalid("note", "required, at most 500 characters")
	}
	r.Status, r.DecisionNote, r.DecidedBy, r.DecidedAt = to, note, &by, &now
	r.step(now)
	return nil
}

// Approve, Refuse and SendBack are the Vice-Dean's answers. The requester never decides.
func (r *StatusRequest) Approve(by uuid.UUID, note string, now time.Time) error {
	return r.decide(RequestApproved, by, note, false, now)
}
func (r *StatusRequest) Refuse(by uuid.UUID, note string, now time.Time) error {
	return r.decide(RequestRejected, by, note, true, now)
}
func (r *StatusRequest) SendBack(by uuid.UUID, note string, now time.Time) error {
	return r.decide(RequestReturned, by, note, true, now)
}

// Resubmit is the requester's fix after a return.
func (r *StatusRequest) Resubmit(reason *string, effective, until *time.Time, evidence *uuid.UUID, now time.Time) error {
	if r.Status != RequestReturned {
		return ErrRequestState
	}
	next := *r
	if reason != nil {
		next.Reason = strings.TrimSpace(*reason)
	}
	if effective != nil {
		next.EffectiveOn = *effective
	}
	if until != nil {
		next.UntilOn = until
	}
	if evidence != nil {
		next.EvidenceFileID = evidence
	}
	if err := next.checkFields(); err != nil {
		return err
	}
	next.Status, next.DecidedBy, next.DecidedAt, next.DecisionNote = RequestSubmitted, nil, nil, ""
	next.step(now)
	*r = next
	return nil
}

// Cancel takes back a request before it is approved.
func (r *StatusRequest) Cancel(now time.Time) error {
	if r.Status != RequestSubmitted && r.Status != RequestReturned {
		return ErrRequestState
	}
	r.Status = RequestCancelled
	r.step(now)
	return nil
}

// Record is the registrar's last step: the request is done; the caller changes the student.
func (r *StatusRequest) Record(by uuid.UUID, now time.Time) error {
	if r.Status != RequestApproved {
		return ErrRequestState
	}
	r.Status, r.RecordedBy, r.RecordedAt = RequestRecorded, &by, &now
	r.step(now)
	return nil
}
