// Package orgunit is M01's organisational structure: institution → faculty or school →
// department (PRD Wave 0 §B, State Machines §2.3, BR-FND-001 to 003). Departments are
// built first; faculties, schools and centres share the same model and table.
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
}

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
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"orgunit.not_found", "orgunit.code_taken", "orgunit.unknown_faculty",
	"orgunit.not_active", "orgunit.in_use", "orgunit.invalid_code"}

// inUse is BR-FND-002: a unit with active programmes or courses can't be archived.
func inUse(activeCourses int) error {
	return &apperr.Error{Code: "orgunit.in_use", Status: 409, Params: map[string]any{"activeCourses": activeCourses}}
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

// Rename changes the names of an active unit. Documents issued before keep the old name.
func (u *Unit) Rename(nameEN, nameFR *string, now time.Time) error {
	if u.Status != StatusActive {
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

// Archive takes an active unit out of use. Refused while it has active courses (BR-FND-002).
// TODO(M02): also refuse while it runs active programmes.
func (u *Unit) Archive(activeCourses int, now time.Time) error {
	if u.Status != StatusActive {
		return ErrNotActive
	}
	if activeCourses > 0 {
		return inUse(activeCourses)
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
)

var EventTypes = []string{EventCreated, EventRenamed, EventArchived}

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
