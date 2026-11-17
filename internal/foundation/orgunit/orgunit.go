// Package orgunit is M01's organisational structure: institution → faculty or school →
// department (PRD Wave 0 §B, State Machines §2.3, BR-FND-001 to 003). Faculties, schools,
// departments and centres share one model and table.
// Pure rules live in this file.
package orgunit

import (
	"regexp"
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
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"orgunit.not_found", "orgunit.code_taken", "orgunit.unknown_faculty",
	"orgunit.not_active", "orgunit.in_use", "orgunit.invalid_code", "orgunit.not_proposed", "orgunit.own_proposal"}

// Usage is what still depends on a unit when it is archived.
type Usage struct {
	ActiveCourses     int // courses the department owns
	OpenProgrammes    int // programmes the department owns that aren't retired
	ActiveDepartments int // departments under the faculty or school
}

// inUse is BR-FND-002: a unit with active programmes or courses can't be archived. A faculty
// with active departments is refused too, since its departments' courses sit under it.
func inUse(n Usage) error {
	return &apperr.Error{Code: "orgunit.in_use", Status: 409,
		Params: map[string]any{"activeCourses": n.ActiveCourses, "openProgrammes": n.OpenProgrammes,
			"activeDepartments": n.ActiveDepartments}}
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

// Rename changes the names of an active or proposed unit. Documents issued before keep the old name.
func (u *Unit) Rename(nameEN, nameFR *string, now time.Time) error {
	if u.Status != StatusActive && u.Status != StatusProposed {
		return ErrNotActive
	}
	next := *u
	if nameEN != nil {
		next.NameEN = strings.TrimSpace(*nameEN)
	}
	if nameFR != nil {
		next.NameFR = strings.TrimSpace(*nameFR)
	}
	if err := next.validate(); err != nil {
		return err
	}
	next.Version, next.UpdatedAt = u.Version+1, now
	*u = next
	return nil
}

// Archive takes an active unit out of use. Refused while anything active depends on it (BR-FND-002).
func (u *Unit) Archive(n Usage, now time.Time) error {
	if u.Status != StatusActive {
		return ErrNotActive
	}
	if n.ActiveCourses > 0 || n.OpenProgrammes > 0 || n.ActiveDepartments > 0 {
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

// ---------- events (outbox) ----------

const (
	EventCreated  = "foundation.OrgUnitCreated.v1"
	EventRenamed  = "foundation.OrgUnitRenamed.v1"
	EventArchived = "foundation.OrgUnitArchived.v1"
	EventApproved = "foundation.OrgUnitApproved.v1"
	EventRefused  = "foundation.OrgUnitRefused.v1"
)

var EventTypes = []string{EventCreated, EventRenamed, EventArchived, EventApproved, EventRefused}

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
