package rules

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Status is where a change is in its life (Paper P1-08 rules history): the registrar drafts it,
// submits it to the Vice-Chancellor, who approves or rejects it. Withdrawing a pending change
// makes it a draft again. In force, superseded and scheduled aren't stored: see Phase.
type Status string

const (
	StatusDraft    Status = "draft"
	StatusPending  Status = "pending" // waiting for the Vice-Chancellor
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

// Phase is what an approved version means today, from its academic year.
type Phase string

const (
	PhaseScheduled  Phase = "scheduled"  // approved for a later year
	PhaseInForce    Phase = "in_force"   // the newest one whose year has started
	PhaseSuperseded Phase = "superseded" // a newer one is in force
)

// Origin is how a draft started.
type Origin string

const (
	OriginBlank    Origin = "blank"
	OriginDefaults Origin = "defaults" // LMD defaults (Paper P1-08 "Use LMD defaults")
	OriginCopy     Origin = "copy"     // another version of the same scope
)

// Version is one change to the rules of a scope: the whole university, or one faculty.
type Version struct {
	ID         uuid.UUID
	FacultyID  *uuid.UUID // nil: university-wide
	Number     int        // set on approval: v4; an override: the university version it sits on
	Minor      int        // set on approval: 0, or .1, .2 … for an override
	FromYear   int        // academic year it applies from: 2027 = 2027/28
	Status     Status
	Rules      Rules
	Origin     Origin
	CopiedFrom *uuid.UUID
	Reason     string // why, given on submit
	ProposedBy *uuid.UUID
	ProposedAt *time.Time
	DecidedBy  *uuid.UUID // nil once decided: approved at once while onboarding
	DecidedAt  *time.Time
	Comment    string // the Vice-Chancellor's
	Version    int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Label is how people name an approved version: "v4", or "v4.1" for an override. "" before approval.
func (v Version) Label() string {
	if v.Status != StatusApproved {
		return ""
	}
	l := "v" + strconv.Itoa(v.Number)
	if v.Minor > 0 {
		l += "." + strconv.Itoa(v.Minor)
	}
	return l
}

// Onboarding: approved at once while the institution was being set up (no decider).
func (v Version) Onboarding() bool { return v.Status == StatusApproved && v.DecidedBy == nil }

// SameScope: both versions belong to the university, or to the same faculty.
func (v Version) SameScope(f *uuid.UUID) bool {
	if v.FacultyID == nil || f == nil {
		return v.FacultyID == nil && f == nil
	}
	return *v.FacultyID == *f
}

// ---------- errors ----------

var (
	ErrNotFound          = apperr.NotFound("rules.not_found")
	ErrStaleVersion      = apperr.Conflict(apperr.CodeConflict)
	ErrLocked            = apperr.Conflict("rules.locked")              // only a draft changes
	ErrOpenChange        = apperr.Conflict("rules.open_change")         // this scope already has a draft or a pending change
	ErrYearTaken         = apperr.Conflict("rules.year_taken")          // an approved version of this scope starts that year
	ErrNoUniversityRules = apperr.Conflict("rules.no_university_rules") // an override needs university rules in force that year
	ErrOwnProposal       = &apperr.Error{Code: "rules.own_proposal", Status: 403}
	ErrUnknownFaculty    = apperr.Invalid("rules.unknown_faculty", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"rules.not_found", "rules.locked", "rules.open_change", "rules.year_taken",
	"rules.no_university_rules", "rules.own_proposal", "rules.unknown_faculty", "rules.wrong_status",
	"rules.checks_failed", "rules.year_started", "rules.copy_scope"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have Status, need ...Status) error {
	return &apperr.Error{Code: "rules.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": need}}
}

// ErrYearStarted: a change applies from a year that hasn't started (A-08 edge case: a
// mid-year change is refused; published results never change). first is the earliest year allowed.
func ErrYearStarted(first int) error {
	return &apperr.Error{Code: "rules.year_started", Status: 409, Params: map[string]any{"earliest": first}}
}

func checksFailed(ps []Problem) error {
	return &apperr.Error{Code: "rules.checks_failed", Status: 409, Params: map[string]any{"problems": ps}}
}

// ---------- lifecycle ----------

const (
	MinYear, MaxYear = 2000, 2100
	MaxReason        = 2000
	MaxComment       = 2000
)

// New starts a draft for a scope. rules are the defaults, a copy, or empty.
func New(id uuid.UUID, faculty *uuid.UUID, fromYear int, origin Origin, r Rules, copiedFrom *uuid.UUID, now time.Time) (Version, error) {
	v := Version{ID: id, FacultyID: faculty, Status: StatusDraft, Origin: origin, CopiedFrom: copiedFrom,
		Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := v.setYear(fromYear); err != nil {
		return Version{}, err
	}
	if err := v.setRules(r); err != nil {
		return Version{}, err
	}
	return v, nil
}

func (v *Version) setYear(y int) error {
	if y < MinYear || y > MaxYear {
		return invalid("fromYear", "a year between 2000 and 2100")
	}
	v.FromYear = y
	return nil
}

func (v *Version) setRules(r Rules) error {
	r.Normalise()
	if err := r.Validate(v.FacultyID != nil); err != nil {
		return err
	}
	v.Rules = r
	return nil
}

// Edit changes a draft's year.
func (v *Version) Edit(fromYear int, now time.Time) error {
	if v.Status != StatusDraft {
		return ErrLocked
	}
	if err := v.setYear(fromYear); err != nil {
		return err
	}
	v.Version, v.UpdatedAt = v.Version+1, now
	return nil
}

// SetRules replaces a draft's sections (the editor saves them all at once). Shape errors are
// refused; coverage and consistency are left to Check, so a half-done draft can be saved.
func (v *Version) SetRules(r Rules, now time.Time) error {
	if v.Status != StatusDraft {
		return ErrLocked
	}
	if err := v.setRules(r); err != nil {
		return err
	}
	v.Version, v.UpdatedAt = v.Version+1, now
	return nil
}

// Submit sends a draft to the Vice-Chancellor, once it has no problem left. The service has
// already checked the year. onboarding: the institution is still being set up, so it is
// approved at once as number.minor (BR-FND-016 applied to the rules).
func (v *Version) Submit(by uuid.UUID, reason string, problems []Problem, onboarding bool, number, minor int, now time.Time) error {
	if v.Status != StatusDraft {
		return wrongStatus(v.Status, StatusDraft)
	}
	if len(problems) > 0 {
		return checksFailed(problems)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" && !onboarding {
		return invalid("reason", "required: the Vice-Chancellor sees it")
	}
	if len([]rune(reason)) > MaxReason {
		return invalid("reason", "at most 2000 characters")
	}
	v.Reason, v.ProposedBy, v.ProposedAt = reason, &by, &now
	v.Status = StatusPending
	if onboarding {
		v.approve(nil, "", number, minor, now)
	}
	v.Version, v.UpdatedAt = v.Version+1, now
	return nil
}

// Withdraw takes a pending change back to a draft, before the Vice-Chancellor decides.
func (v *Version) Withdraw(now time.Time) error {
	if v.Status != StatusPending {
		return wrongStatus(v.Status, StatusPending)
	}
	v.Status, v.ProposedBy, v.ProposedAt = StatusDraft, nil, nil
	v.Version, v.UpdatedAt = v.Version+1, now
	return nil
}

// Approve: the Vice-Chancellor approves a pending change, as number.minor. Nobody approves a
// change they proposed (BR-ACCESS-019).
func (v *Version) Approve(by uuid.UUID, comment string, number, minor int, now time.Time) error {
	if err := v.decidable(by, comment, false); err != nil {
		return err
	}
	v.approve(&by, strings.TrimSpace(comment), number, minor, now)
	v.Version, v.UpdatedAt = v.Version+1, now
	return nil
}

func (v *Version) approve(by *uuid.UUID, comment string, number, minor int, now time.Time) {
	v.Status, v.Number, v.Minor = StatusApproved, number, minor
	v.DecidedBy, v.DecidedAt, v.Comment = by, &now, comment
}

// Reject: the Vice-Chancellor refuses a pending change, saying why. It stays in the history.
func (v *Version) Reject(by uuid.UUID, comment string, now time.Time) error {
	if err := v.decidable(by, comment, true); err != nil {
		return err
	}
	v.Status, v.DecidedBy, v.DecidedAt, v.Comment = StatusRejected, &by, &now, strings.TrimSpace(comment)
	v.Version, v.UpdatedAt = v.Version+1, now
	return nil
}

func (v *Version) decidable(by uuid.UUID, comment string, needComment bool) error {
	if v.Status != StatusPending {
		return wrongStatus(v.Status, StatusPending)
	}
	if v.ProposedBy != nil && *v.ProposedBy == by {
		return ErrOwnProposal
	}
	c := strings.TrimSpace(comment)
	if needComment && c == "" {
		return invalid("comment", "required: say why it is rejected")
	}
	if len([]rune(c)) > MaxComment {
		return invalid("comment", "at most 2000 characters")
	}
	return nil
}

// CanDelete: only a draft is discarded; anything submitted stays in the history.
func (v Version) CanDelete() error {
	if v.Status != StatusDraft {
		return wrongStatus(v.Status, StatusDraft)
	}
	return nil
}

// ---------- years ----------

// EarliestYear is the first academic year a change of a scope may apply from. current is
// today's academic year; inForce: the scope already has approved rules for it. The first rules
// may apply this year (nothing has been graded under any); after that a change applies from
// next year (A-08: a mid-year change is refused).
func EarliestYear(current int, inForce bool) int {
	if inForce {
		return current + 1
	}
	return current
}

// PhaseOf works out the phase of an approved version: approvedYears are the from_years of every
// approved version of the same scope; current is today's academic year.
func PhaseOf(v Version, approvedYears []int, current int) Phase {
	if v.Status != StatusApproved {
		return ""
	}
	if v.FromYear > current {
		return PhaseScheduled
	}
	for _, y := range approvedYears {
		if y > v.FromYear && y <= current {
			return PhaseSuperseded
		}
	}
	return PhaseInForce
}
