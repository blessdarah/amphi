package fee

import (
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

// Scholarship schemes and awards (LLD M17 §10.1, Paper P2-11). The Bursar drafts a scheme and
// submits it; the Vice-Chancellor approves it (active) or returns it (draft, with a reason);
// whoever submitted it can't approve it. A Dean nominates students of their faculty for an
// active scheme; the Bursar approves some or all, or rejects them. An approved award is a
// discount line on the student's invoice for the year (now, or when it is issued). A Dean asks
// to revoke one, with a reason; the Bursar revokes it (or revokes directly) and the discount
// is given back as a reversal line.

type SchemeType string

const (
	SchemePercent SchemeType = "percent" // Value: basis points of the covered items
	SchemeFixed   SchemeType = "fixed"   // Value: whole XAF, at most the covered items
	SchemeFull    SchemeType = "full"    // all the covered items
)

type SchemeStatus string

const (
	SchemeDraft    SchemeStatus = "draft"
	SchemePending  SchemeStatus = "pending" // waiting for the Vice-Chancellor
	SchemeActive   SchemeStatus = "active"
	SchemeArchived SchemeStatus = "archived"
)

var SchemeStatuses = []SchemeStatus{SchemeDraft, SchemePending, SchemeActive, SchemeArchived}

type Renewal string

const (
	RenewalNone       Renewal = "none"
	RenewalYearly     Renewal = "yearly"
	RenewalYearlyCGPA Renewal = "yearly_cgpa" // each year while the CGPA condition holds (checked after results)
)

var (
	ErrSchemeNotFound  = apperr.NotFound("scholarship.scheme_not_found")
	ErrSchemeExists    = apperr.Conflict("scholarship.code_exists")
	ErrSchemeStatus    = apperr.Conflict("scholarship.wrong_status")
	ErrSchemeSameUser  = apperr.Conflict("scholarship.same_user")
	ErrSchemeStale     = apperr.Conflict(apperr.CodeConflict)
	ErrAwardNotFound   = apperr.NotFound("scholarship.award_not_found")
	ErrAwardStatus     = apperr.Conflict("scholarship.award_wrong_status")
	ErrAwardSameUser   = apperr.Conflict("scholarship.same_user")
	ErrAwardExists     = apperr.Conflict("scholarship.already_nominated")
	ErrNotInFaculty    = apperr.Conflict("scholarship.not_in_faculty")
	ErrSchemeNotActive = apperr.Conflict("scholarship.scheme_not_active")
)

// ScholarshipErrorCodes are the i18n keys these rules can return (checked at start-up).
var ScholarshipErrorCodes = []string{"scholarship.scheme_not_found", "scholarship.code_exists", "scholarship.wrong_status",
	"scholarship.same_user", "scholarship.award_not_found", "scholarship.award_wrong_status", "scholarship.already_nominated",
	"scholarship.not_in_faculty", "scholarship.scheme_not_active", "scholarship.not_eligible", "waiver.not_found", "waiver.same_user", "waiver.exceeds_balance",
	"waiver.decided", "fee.invoice_exists", "fee.no_structure", "fee.structure_not_published"}

var schemeCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{1,19}$`)

// Eligibility: every condition given must hold. MinCGPA (hundredths) is stored but checked only
// after results (M15), so Matches ignores it.
type Eligibility struct {
	MinLevel, MaxLevel *int
	Faculties          []uuid.UUID
	Programmes         []uuid.UUID
	Categories         []string
	Sex                string // "", female, male
	MinCGPA            *int
}

// StudentProfile is fee's view of a student, for eligibility, nominations and lists.
type StudentProfile struct {
	ID          uuid.UUID
	Matricule   string
	Name        string
	ProgrammeID uuid.UUID
	FacultyID   uuid.UUID
	Level       int
	Category    string
	Sex         string
	Active      bool
}

func (e Eligibility) Matches(p StudentProfile) bool {
	return (e.MinLevel == nil || p.Level >= *e.MinLevel) && (e.MaxLevel == nil || p.Level <= *e.MaxLevel) &&
		(len(e.Faculties) == 0 || slices.Contains(e.Faculties, p.FacultyID)) &&
		(len(e.Programmes) == 0 || slices.Contains(e.Programmes, p.ProgrammeID)) &&
		(len(e.Categories) == 0 || slices.Contains(e.Categories, p.Category)) &&
		(e.Sex == "" || e.Sex == p.Sex)
}

type Scheme struct {
	ID           uuid.UUID
	Code         string
	Name         string
	Type         SchemeType
	Value        int64
	Items        []string // fee items covered; "penalty" covers late penalties
	Eligibility  Eligibility
	Renewal      Renewal
	BudgetCap    money.XAF // per academic year; 0: no cap
	FundedBy     string    // "": the university; else the sponsor
	Status       SchemeStatus
	ReturnReason string
	CreatedBy    uuid.UUID
	SubmittedBy  *uuid.UUID
	SubmittedAt  *time.Time
	ApprovedBy   *uuid.UUID
	ApprovedAt   *time.Time
	ArchivedAt   *time.Time
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// SchemeInput is what the Bursar fills in.
type SchemeInput struct {
	Code        string
	Name        string
	Type        SchemeType
	Value       int64
	Items       []string
	Eligibility Eligibility
	Renewal     Renewal
	BudgetCap   money.XAF
	FundedBy    string
}

func invalidScheme(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func (in SchemeInput) check() (SchemeInput, error) {
	var ok bool
	if !schemeCode.MatchString(in.Code) {
		return in, invalidScheme("code", "2 to 20 capital letters, digits or -")
	}
	if in.Name, ok = text(in.Name, 120); !ok || len([]rune(in.Name)) < 2 {
		return in, invalidScheme("name", "2 to 120 characters")
	}
	switch in.Type {
	case SchemePercent:
		if in.Value <= 0 || in.Value > fullPercent {
			return in, invalidScheme("value", "more than 0, at most 100 %")
		}
	case SchemeFixed:
		if in.Value <= 0 || in.Value > maxPenaltyAmount {
			return in, invalidScheme("value", "more than 0")
		}
	case SchemeFull:
		in.Value = 0
	default:
		return in, invalidScheme("type", "percent, fixed or full")
	}
	if len(in.Items) == 0 {
		return in, invalidScheme("items", "at least one fee item")
	}
	items := []string{}
	for _, it := range in.Items {
		if it != itemPenalty && !slices.Contains(ItemCodes, it) {
			return in, invalidScheme("items", "fee items or penalty")
		}
		if !slices.Contains(items, it) {
			items = append(items, it)
		}
	}
	in.Items = items
	e := in.Eligibility
	for _, l := range []*int{e.MinLevel, e.MaxLevel} {
		if l != nil && (*l < 100 || *l > maxLevels*100 || *l%100 != 0) {
			return in, invalidScheme("eligibility.level", "100, 200 … 900")
		}
	}
	if e.MinLevel != nil && e.MaxLevel != nil && *e.MinLevel > *e.MaxLevel {
		return in, invalidScheme("eligibility.level", "minimum at most maximum")
	}
	if e.Sex != "" && e.Sex != "female" && e.Sex != "male" {
		return in, invalidScheme("eligibility.sex", "female or male")
	}
	if e.MinCGPA != nil && (*e.MinCGPA < 0 || *e.MinCGPA > 400) {
		return in, invalidScheme("eligibility.minCgpa", "0.00 to 4.00")
	}
	for _, c := range e.Categories {
		if !categoryPattern.MatchString(c) {
			return in, invalidScheme("eligibility.categories", "student categories")
		}
	}
	if e.Faculties == nil {
		e.Faculties = []uuid.UUID{}
	}
	if e.Programmes == nil {
		e.Programmes = []uuid.UUID{}
	}
	if e.Categories == nil {
		e.Categories = []string{}
	}
	in.Eligibility = e
	switch in.Renewal {
	case "":
		in.Renewal = RenewalNone
	case RenewalNone, RenewalYearly, RenewalYearlyCGPA:
	default:
		return in, invalidScheme("renewal", "none, yearly or yearly_cgpa")
	}
	if in.BudgetCap < 0 {
		return in, invalidScheme("budgetCap", "0 or more")
	}
	if in.FundedBy != "" {
		if in.FundedBy, ok = text(in.FundedBy, 120); !ok {
			return in, invalidScheme("fundedBy", "at most 120 characters")
		}
	}
	return in, nil
}

// NewScheme starts a draft.
func NewScheme(id uuid.UUID, in SchemeInput, by uuid.UUID, now time.Time) (Scheme, error) {
	in, err := in.check()
	if err != nil {
		return Scheme{}, err
	}
	s := Scheme{ID: id, Status: SchemeDraft, CreatedBy: by, Version: 1, CreatedAt: now, UpdatedAt: now}
	s.set(in)
	return s, nil
}

func (s *Scheme) set(in SchemeInput) {
	s.Code, s.Name, s.Type, s.Value, s.Items = in.Code, in.Name, in.Type, in.Value, in.Items
	s.Eligibility, s.Renewal, s.BudgetCap, s.FundedBy = in.Eligibility, in.Renewal, in.BudgetCap, in.FundedBy
}

// Edit changes a draft.
func (s *Scheme) Edit(in SchemeInput, now time.Time) error {
	if s.Status != SchemeDraft {
		return ErrSchemeStatus
	}
	in, err := in.check()
	if err != nil {
		return err
	}
	s.set(in)
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// Submit sends a draft to the Vice-Chancellor.
func (s *Scheme) Submit(by uuid.UUID, now time.Time) error {
	if s.Status != SchemeDraft {
		return ErrSchemeStatus
	}
	s.Status, s.SubmittedBy, s.SubmittedAt, s.ReturnReason = SchemePending, &by, &now, ""
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// Approve makes a pending scheme active. The submitter can't approve it.
func (s *Scheme) Approve(by uuid.UUID, now time.Time) error {
	if s.Status != SchemePending {
		return ErrSchemeStatus
	}
	if s.SubmittedBy != nil && *s.SubmittedBy == by {
		return ErrSchemeSameUser
	}
	s.Status, s.ApprovedBy, s.ApprovedAt = SchemeActive, &by, &now
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// Return sends a pending scheme back to draft with a reason.
func (s *Scheme) Return(reason string, by uuid.UUID, now time.Time) error {
	if s.Status != SchemePending {
		return ErrSchemeStatus
	}
	if s.SubmittedBy != nil && *s.SubmittedBy == by {
		return ErrSchemeSameUser
	}
	r, ok := text(reason, 500)
	if !ok {
		return invalidScheme("reason", "1 to 500 characters")
	}
	s.Status, s.ReturnReason, s.SubmittedBy, s.SubmittedAt = SchemeDraft, r, nil, nil
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// Archive retires a draft or active scheme: no new nominations. Awards already given stay.
func (s *Scheme) Archive(now time.Time) error {
	if s.Status != SchemeDraft && s.Status != SchemeActive {
		return ErrSchemeStatus
	}
	s.Status, s.ArchivedAt = SchemeArchived, &now
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// Discount is what the scheme takes off a student whose covered items come to base.
func (s Scheme) Discount(base money.XAF) money.XAF {
	if base <= 0 {
		return 0
	}
	switch s.Type {
	case SchemePercent:
		return money.XAF(int64(base) * s.Value / fullPercent)
	case SchemeFixed:
		return min(money.XAF(s.Value), base)
	case SchemeFull:
		return base
	}
	return 0
}

// StructureBase is what the scheme's items come to on a structure (an estimate before the
// invoice exists).
func (s Scheme) StructureBase(st Structure) money.XAF {
	var t money.XAF
	for _, it := range st.Items {
		if slices.Contains(s.Items, it.Code) {
			t = t.Add(it.Amount)
		}
	}
	return t
}

// ---------- awards ----------

type AwardStatus string

const (
	AwardNominated AwardStatus = "nominated"
	AwardApproved  AwardStatus = "approved"
	AwardRejected  AwardStatus = "rejected"
	AwardRevoked   AwardStatus = "revoked"
)

var AwardStatuses = []AwardStatus{AwardNominated, AwardApproved, AwardRejected, AwardRevoked}

// Nomination is a Dean's batch for one scheme, year and faculty.
type Nomination struct {
	ID          uuid.UUID
	SchemeID    uuid.UUID
	YearID      uuid.UUID
	FacultyID   uuid.UUID
	Note        string
	NominatedBy uuid.UUID
	NominatedAt time.Time
}

type Award struct {
	ID                uuid.UUID
	SchemeID          uuid.UUID
	NominationID      uuid.UUID
	YearID            uuid.UUID
	StudentID         uuid.UUID
	Amount            money.XAF // the discount: estimated at nomination, as applied once on an invoice
	OverBudget        bool      // the nomination went past the scheme's budget (allowed, flagged)
	Status            AwardStatus
	NominatedBy       uuid.UUID
	DecidedBy         *uuid.UUID
	DecidedAt         *time.Time
	RejectReason      string
	RevokeRequestedBy *uuid.UUID
	RevokeRequestedAt *time.Time
	RevokeReason      string
	RevokedBy         *uuid.UUID
	RevokedAt         *time.Time
	InvoiceID         *uuid.UUID // the invoice its discount is on
	Version           int
	CreatedAt         time.Time
}

// Approve accepts a nomination. The Dean who nominated can't approve it.
func (a *Award) Approve(by uuid.UUID, now time.Time) error {
	if a.Status != AwardNominated {
		return ErrAwardStatus
	}
	if by == a.NominatedBy {
		return ErrAwardSameUser
	}
	a.Status, a.DecidedBy, a.DecidedAt, a.Version = AwardApproved, &by, &now, a.Version+1
	return nil
}

// Reject turns a nomination down (the reason may be empty: "not selected").
func (a *Award) Reject(reason string, by uuid.UUID, now time.Time) error {
	if a.Status != AwardNominated {
		return ErrAwardStatus
	}
	if by == a.NominatedBy {
		return ErrAwardSameUser
	}
	r, _ := text(reason, 500)
	a.Status, a.DecidedBy, a.DecidedAt, a.RejectReason, a.Version = AwardRejected, &by, &now, r, a.Version+1
	return nil
}

// RequestRevoke is a Dean asking the Bursar to revoke an approved award.
func (a *Award) RequestRevoke(reason string, by uuid.UUID, now time.Time) error {
	if a.Status != AwardApproved || a.RevokeRequestedBy != nil {
		return ErrAwardStatus
	}
	r, ok := text(reason, 500)
	if !ok {
		return invalidScheme("reason", "1 to 500 characters")
	}
	a.RevokeRequestedBy, a.RevokeRequestedAt, a.RevokeReason, a.Version = &by, &now, r, a.Version+1
	return nil
}

// Revoke ends an approved award; the caller reverses its discount. Without a Dean's request the
// Bursar gives the reason.
func (a *Award) Revoke(reason string, by uuid.UUID, now time.Time) error {
	if a.Status != AwardApproved {
		return ErrAwardStatus
	}
	if r, ok := text(reason, 500); ok {
		a.RevokeReason = r
	} else if a.RevokeRequestedBy == nil {
		return invalidScheme("reason", "1 to 500 characters")
	}
	a.Status, a.RevokedBy, a.RevokedAt, a.Version = AwardRevoked, &by, &now, a.Version+1
	return nil
}
