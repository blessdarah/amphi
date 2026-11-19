// Package orgunit is M01's organisational structure: institution → faculty or school →
// department (PRD Wave 0 §B, State Machines §2.3, BR-FND-001 to 003). Faculties, schools,
// departments and centres share one model and table.
// Pure rules live in this file.
package orgunit

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Type string

const (
	TypeFaculty    Type = "faculty"
	TypeSchool     Type = "school"
	TypeDepartment Type = "department"
	TypeCentre     Type = "centre"
)

type Status string

const (
	StatusProposed Status = "proposed" // new faculty or structural move, waiting for the VC
	StatusActive   Status = "active"
	StatusArchived Status = "archived" // kept for history; the code stays reserved
	StatusRefused  Status = "refused"  // the VC refused the proposal; the code can be proposed again
)

type Unit struct {
	ID         uuid.UUID
	Type       Type
	Code       string
	NameEN     string
	NameFR     string
	ParentID   *uuid.UUID
	Status     Status
	Version    int
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ArchivedAt *time.Time
	ProposedBy *uuid.UUID // user who proposed a faculty or school
	DecidedAt  *time.Time // when the VC approved or refused it
	Details
}

// Details are what a unit carries beyond its code and names (A-03, Paper P0-03).
type Details struct {
	Established *time.Time // the day it was founded (a date: midnight UTC); never in the future
	Colour      string     // one of Colours, or "" for none
}

// Colours are the design system's eight category colours a unit can carry on lists and the org chart.
var Colours = []string{"blue", "sun", "peach", "sage", "lilac", "teal", "rose", "stone"}

// Changes edit a unit. Nil fields are left as they are; an empty Colour, or an Established
// that is the zero time, clears it.
type Changes struct {
	NameEN, NameFR *string
	Established    *time.Time
	Colour         *string
}

// IsFaculty is true for the top-level units: faculties and schools.
func (u Unit) IsFaculty() bool { return u.Type == TypeFaculty || u.Type == TypeSchool }

// Name is the unit name in the given locale.
func (u Unit) Name(locale string) string {
	if locale == "fr" {
		return u.NameFR
	}
	return u.NameEN
}

// ---------- errors ----------

var (
	ErrNotFound       = apperr.NotFound("orgunit.not_found")
	ErrCodeTaken      = apperr.Conflict("orgunit.code_taken")
	ErrUnknownFaculty = apperr.Invalid("orgunit.unknown_faculty", nil)
	ErrNotActive      = apperr.Conflict("orgunit.not_active")
	ErrNotProposed    = apperr.Conflict("orgunit.not_proposed")
	ErrOwnProposal    = &apperr.Error{Code: "orgunit.own_proposal", Status: 403}
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
	// ErrMoveLive: once the school is live, a department moves only from an academic year,
	// approved, so past students and results keep their faculty (BR-FND-003, not built).
	ErrMoveLive    = apperr.Conflict("orgunit.move_live")
	ErrSameFaculty = apperr.Invalid("orgunit.same_faculty", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"orgunit.not_found", "orgunit.code_taken", "orgunit.unknown_faculty",
	"orgunit.not_active", "orgunit.in_use", "orgunit.invalid_code", "orgunit.not_proposed", "orgunit.own_proposal",
	"orgunit.move_live", "orgunit.same_faculty", "orgunit.has_students"}

// Usage is what still depends on a unit when it is archived.
type Usage struct {
	ActiveCourses     int // courses the department owns
	OpenProgrammes    int // programmes the department owns that aren't retired
	ActiveDepartments int // departments under the faculty or school
	CurrentStudents   int // students of the faculty who haven't left (active, deferred or suspended)
}

// inUse is BR-FND-002: a unit with active programmes or courses can't be archived. A faculty
// with active departments is refused too, since its departments' courses sit under it.
func inUse(n Usage) error {
	return &apperr.Error{Code: "orgunit.in_use", Status: 409,
		Params: map[string]any{"activeCourses": n.ActiveCourses, "openProgrammes": n.OpenProgrammes,
			"activeDepartments": n.ActiveDepartments, "currentStudents": n.CurrentStudents}}
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ---------- rules ----------

// codePattern: 2 to 8 letters or digits, starting with a letter, e.g. SC, CSC, MATH.
var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,7}$`)

// NormaliseCode turns " csc " into "CSC".
func NormaliseCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// NewDepartment creates an active department. A department under an existing faculty
// needs no approval (State Machines §2.3); the caller checks the faculty is active.
func NewDepartment(id, faculty uuid.UUID, code, nameEN, nameFR string, now time.Time) (Unit, error) {
	u := Unit{ID: id, Type: TypeDepartment, Code: NormaliseCode(code), ParentID: &faculty,
		Status: StatusActive, Version: 1, CreatedAt: now, UpdatedAt: now}
	if !codePattern.MatchString(u.Code) {
		return Unit{}, apperr.Invalid("orgunit.invalid_code", map[string]any{"code": u.Code})
	}
	u.NameEN, u.NameFR = strings.TrimSpace(nameEN), strings.TrimSpace(nameFR)
	return u, u.validate()
}

// NewFaculty proposes a faculty or school. It becomes active once the VC approves it
// (State Machines §2.3). Faculties and schools sit directly under the institution.
func NewFaculty(id uuid.UUID, typ Type, code, nameEN, nameFR string, proposer uuid.UUID, now time.Time) (Unit, error) {
	if typ != TypeFaculty && typ != TypeSchool {
		return Unit{}, invalid("type", "faculty or school")
	}
	u := Unit{ID: id, Type: typ, Code: NormaliseCode(code), Status: StatusProposed, ProposedBy: &proposer,
		Version: 1, CreatedAt: now, UpdatedAt: now}
	if !codePattern.MatchString(u.Code) {
		return Unit{}, apperr.Invalid("orgunit.invalid_code", map[string]any{"code": u.Code})
	}
	u.NameEN, u.NameFR = strings.TrimSpace(nameEN), strings.TrimSpace(nameFR)
	return u, u.validate()
}

// EstablishedFaculty records a faculty or school that already exists, active straight
// away. Only for an institution being set up: its structure was approved long ago, so
// there is nothing for the VC to decide (see Service.CreateFaculty).
func EstablishedFaculty(id uuid.UUID, typ Type, code, nameEN, nameFR string, now time.Time) (Unit, error) {
	u, err := NewFaculty(id, typ, code, nameEN, nameFR, uuid.Nil, now)
	if err != nil {
		return Unit{}, err
	}
	u.Status, u.ProposedBy = StatusActive, nil
	return u, nil
}

// Approve makes a proposed unit active. Whoever proposed it can't approve it
// (separation of duties, as in BR-ACCESS-001 and 003).
func (u *Unit) Approve(by uuid.UUID, now time.Time) error {
	if err := u.decidable(by); err != nil {
		return err
	}
	u.Status, u.DecidedAt, u.Version, u.UpdatedAt = StatusActive, &now, u.Version+1, now
	return nil
}

// Refuse closes a proposal. The reason is required: it goes to the audit log and the proposer.
func (u *Unit) Refuse(by uuid.UUID, reason string, now time.Time) error {
	if err := u.decidable(by); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return invalid("reason", "required when refusing")
	}
	u.Status, u.DecidedAt, u.Version, u.UpdatedAt = StatusRefused, &now, u.Version+1, now
	return nil
}

func (u Unit) decidable(by uuid.UUID) error {
	if u.Status != StatusProposed {
		return ErrNotProposed
	}
	if u.ProposedBy != nil && *u.ProposedBy == by {
		return ErrOwnProposal
	}
	return nil
}

// SetDetails gives a new unit its founding date and colour.
func (u *Unit) SetDetails(d Details, now time.Time) error {
	next := *u
	next.Details = Details{Established: day(d.Established), Colour: strings.TrimSpace(d.Colour)}
	if err := next.validateDetails(now); err != nil {
		return err
	}
	*u = next
	return nil
}

// Edit changes the names, founding date or colour of an active or proposed unit.
// Documents issued before a rename keep the old name.
func (u *Unit) Edit(ch Changes, now time.Time) error {
	if u.Status != StatusActive && u.Status != StatusProposed {
		return ErrNotActive
	}
	next := *u
	if ch.NameEN != nil {
		next.NameEN = strings.TrimSpace(*ch.NameEN)
	}
	if ch.NameFR != nil {
		next.NameFR = strings.TrimSpace(*ch.NameFR)
	}
	if ch.Established != nil {
		next.Established = nil
		if !ch.Established.IsZero() {
			next.Established = day(ch.Established)
		}
	}
	if ch.Colour != nil {
		next.Colour = strings.TrimSpace(*ch.Colour)
	}
	if err := next.validate(); err != nil {
		return err
	}
	if err := next.validateDetails(now); err != nil {
		return err
	}
	next.Version, next.UpdatedAt = u.Version+1, now
	*u = next
	return nil
}

// MoveTo puts an active department under another faculty or school, straight away. Only while
// the school is onboarding (the caller checks): nothing has happened under the old faculty
// yet, so there is no history to keep. Once live, a move is dated and approved (BR-FND-003).
// students counts the students on the department's programmes: their faculty is fixed on
// their record, so a department with students doesn't move.
func (u *Unit) MoveTo(faculty Unit, students int, now time.Time) error {
	switch {
	case u.Type != TypeDepartment || u.Status != StatusActive:
		return ErrNotActive
	case !faculty.IsFaculty() || faculty.Status != StatusActive:
		return ErrUnknownFaculty
	case u.ParentID != nil && *u.ParentID == faculty.ID:
		return ErrSameFaculty
	case students > 0:
		return &apperr.Error{Code: "orgunit.has_students", Status: 409, Params: map[string]any{"students": students}}
	}
	u.ParentID, u.Version, u.UpdatedAt = &faculty.ID, u.Version+1, now
	return nil
}

// Archive takes an active unit out of use. Refused while anything active depends on it (BR-FND-002).
func (u *Unit) Archive(n Usage, now time.Time) error {
	if u.Status != StatusActive {
		return ErrNotActive
	}
	if n.ActiveCourses > 0 || n.OpenProgrammes > 0 || n.ActiveDepartments > 0 || n.CurrentStudents > 0 {
		return inUse(n)
	}
	u.Status, u.ArchivedAt, u.Version, u.UpdatedAt = StatusArchived, &now, u.Version+1, now
	return nil
}

func (u Unit) validate() error {
	switch {
	case u.NameEN == "" || len(u.NameEN) > 200:
		return invalid("nameEn", "1-200 characters")
	case u.NameFR == "" || len(u.NameFR) > 200:
		return invalid("nameFr", "1-200 characters")
	}
	return nil
}

func (u Unit) validateDetails(now time.Time) error {
	if u.Established != nil && u.Established.After(now) {
		return invalid("established", "not in the future")
	}
	if u.Colour != "" && !slices.Contains(Colours, u.Colour) {
		return invalid("colour", strings.Join(Colours, ", "))
	}
	return nil
}

// day keeps only the date (UTC midnight).
func day(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return &d
}

// ---------- events (outbox) ----------

const (
	EventCreated  = "foundation.OrgUnitCreated.v1"
	EventRenamed  = "foundation.OrgUnitRenamed.v1"
	EventArchived = "foundation.OrgUnitArchived.v1"
	EventApproved = "foundation.OrgUnitApproved.v1"
	EventRefused  = "foundation.OrgUnitRefused.v1"
	EventEdited   = "foundation.OrgUnitEdited.v1" // founding date or colour
	EventMoved    = "foundation.OrgUnitMoved.v1"
)

var EventTypes = []string{EventCreated, EventRenamed, EventArchived, EventApproved, EventRefused, EventEdited, EventMoved}

// Changed is published for every unit change; Type says which.
type Changed struct {
	Type     string     `json:"-"`
	UnitID   uuid.UUID  `json:"unitId"`
	UnitType Type       `json:"unitType"`
	Code     string     `json:"code"`
	ParentID *uuid.UUID `json:"parentId,omitempty"`
	Status   Status     `json:"status"`
	Version  int        `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.UnitID }

func changed(typ string, u Unit) Changed {
	return Changed{
		Type:     typ,
		UnitID:   u.ID,
		UnitType: u.Type,
		Code:     u.Code,
		ParentID: u.ParentID,
		Status:   u.Status,
		Version:  u.Version,
	}
}
