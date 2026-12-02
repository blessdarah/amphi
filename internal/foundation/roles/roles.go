// Package roles is M04's role assignments (Admin Flows A-02, ADR-001): a role is a
// position + a scope + dates. "Dean" means nothing until we say of which faculty, and
// every assignment has valid-from and (optionally) valid-to dates. The access package
// reads the same table to decide permissions; this package manages it. Pure rules here.
package roles

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Scope is the kind of thing a role is over (role_assignments.scope_type).
type Scope string

const (
	ScopeInstitution Scope = "institution"
	ScopeFaculty     Scope = "faculty"    // a faculty or school
	ScopeDepartment  Scope = "department" // a department
)

// Role is one entry of the catalogue (Roles and Access).
type Role struct {
	Key   string
	Scope Scope
	// Critical roles run the institution: their last current holder can't be revoked
	// (A-02 edge case, BR-ACCESS-011). Every role is granted by a system administrator.
	Critical bool
}

// Catalogue lists the roles that can be granted here, in the order the API lists them.
// Roles that come from records rather than appointment are not in it: student (enrolment,
// M06), adviser (adviser links), lecturer and session roles (teaching and exams, later).
// Positions with institution, faculty or department scope are all here (Roles and Access).
// Many give no permissions yet: the modules that check them (calendar, marks, HR, …) come
// later, but who holds which position is recorded from now on.
// TODO: roles over a level, course, offering, session, office, hall or clinic need those
// things to exist first (level and course coordinators, lecturers, invigilators, wardens…).
var Catalogue = []Role{
	// central administration
	{Key: "system_admin", Scope: ScopeInstitution, Critical: true},
	{Key: "vice_chancellor", Scope: ScopeInstitution, Critical: true},
	{Key: "dvc_teaching", Scope: ScopeInstitution},
	{Key: "dvc_research", Scope: ScopeInstitution},
	{Key: "dvc_internal_control", Scope: ScopeInstitution},
	{Key: "registrar", Scope: ScopeInstitution, Critical: true},
	{Key: "director_academic_affairs", Scope: ScopeInstitution},
	{Key: "director_student_affairs", Scope: ScopeInstitution},
	{Key: "bursar", Scope: ScopeInstitution, Critical: true},
	{Key: "director_hr", Scope: ScopeInstitution},
	{Key: "internal_auditor", Scope: ScopeInstitution},
	{Key: "cashier", Scope: ScopeInstitution},
	{Key: "admissions_officer", Scope: ScopeInstitution},
	{Key: "facilities_officer", Scope: ScopeInstitution},
	// faculty and school
	{Key: "dean", Scope: ScopeFaculty},
	{Key: "vice_dean_programmes", Scope: ScopeFaculty},
	{Key: "vice_dean_research", Scope: ScopeFaculty},
	{Key: "vice_dean_student_records", Scope: ScopeFaculty},
	{Key: "faculty_officer", Scope: ScopeFaculty},
	{Key: "faculty_exams_officer", Scope: ScopeFaculty},
	// department
	{Key: "hod", Scope: ScopeDepartment},
	{Key: "department_secretary", Scope: ScopeDepartment},
}

// Lookup finds a role in the catalogue.
func Lookup(key string) (Role, bool) {
	for _, r := range Catalogue {
		if r.Key == key {
			return r, true
		}
	}
	return Role{}, false
}

// State of an assignment at a moment.
type State string

const (
	StateScheduled State = "scheduled" // starts later
	StateActive    State = "active"
	StateExpired   State = "expired" // its end date passed (BR-ACCESS-004)
	StateRevoked   State = "revoked" // ended early by an administrator
)

type Assignment struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Role         string
	Scope        Scope
	ScopeID      *uuid.UUID // nil for institution scope
	ValidFrom    time.Time
	ValidTo      *time.Time // nil: until revoked
	Acting       bool       // standing in for someone; always has an end date
	Reason       string
	GrantedBy    uuid.UUID
	RevokedAt    *time.Time
	RevokedBy    *uuid.UUID
	RevokeReason string
	Version      int
	CreatedAt    time.Time
}

// StateAt is the assignment's state at now.
func (a Assignment) StateAt(now time.Time) State {
	switch {
	case a.RevokedAt != nil:
		return StateRevoked
	case a.ValidTo != nil && !a.ValidTo.After(now):
		return StateExpired
	case a.ValidFrom.After(now):
		return StateScheduled
	}
	return StateActive
}

// ---------- errors ----------

var (
	ErrNotFound     = apperr.NotFound("role.assignment_not_found")
	ErrUnknownRole  = apperr.Invalid("role.unknown_role", nil)
	ErrUnknownUser  = apperr.Invalid("role.unknown_user", nil)
	ErrWrongScope   = apperr.Invalid("role.wrong_scope", nil)
	ErrAlreadyHeld  = apperr.Conflict("role.already_held")
	ErrEnded        = apperr.Conflict("role.ended")
	ErrLastHolder   = apperr.Conflict("role.last_holder")
	ErrSelf         = &apperr.Error{Code: "role.self", Status: 403}
	ErrStaleVersion = apperr.Conflict(apperr.CodeConflict)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"role.assignment_not_found", "role.unknown_role", "role.unknown_user", "role.wrong_scope",
	"role.already_held", "role.ended", "role.last_holder", "role.self",
	"role.appointment_not_found", "role.not_head", "role.post_taken", "role.appointment_waiting",
	"role.appointment_decided", "role.own_appointment"}

// NameKeys are the i18n keys of the role names (role.name.<key>), checked at start-up.
func NameKeys() []string {
	out := make([]string, 0, len(Catalogue))
	for _, r := range Catalogue {
		out = append(out, "role.name."+r.Key)
	}
	return out
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// backdateSlack lets a form submitted a few minutes after it was opened start "now".
const backdateSlack = 5 * time.Minute

// ---------- rules ----------

// New grants role over scopeID to a user. validFrom defaults to now and can't be in the
// past (the history must stay true); validTo is optional unless the role is acting.
// The caller checks the user exists, the scope is the right kind of unit, and access.
func New(id, user, grantedBy uuid.UUID, role Role, scopeID *uuid.UUID, validFrom *time.Time, validTo *time.Time,
	acting bool, reason string, now time.Time) (Assignment, error) {
	if user == grantedBy {
		return Assignment{}, ErrSelf
	}
	a := Assignment{ID: id, UserID: user, Role: role.Key, Scope: role.Scope, ValidFrom: now, ValidTo: validTo,
		Acting: acting, Reason: strings.TrimSpace(reason), GrantedBy: grantedBy, Version: 1, CreatedAt: now}
	if role.Scope == ScopeInstitution {
		if scopeID != nil {
			return Assignment{}, invalid("scopeId", "none for an institution-wide role")
		}
	} else if scopeID == nil {
		return Assignment{}, invalid("scopeId", "required: the "+string(role.Scope)+" the role is over")
	}
	a.ScopeID = scopeID
	if validFrom != nil {
		if validFrom.Before(now.Add(-backdateSlack)) {
			return Assignment{}, invalid("validFrom", "today or later")
		}
		a.ValidFrom = *validFrom
	}
	if err := a.checkEnd(now); err != nil {
		return Assignment{}, err
	}
	if len(a.Reason) > 500 {
		return Assignment{}, invalid("reason", "at most 500 characters")
	}
	return a, nil
}

// ChangeEnd moves the end date of a current (scheduled or active) assignment: extend an
// acting period, end a term at a known date, or (for a non-acting role) remove the end.
func (a *Assignment) ChangeEnd(validTo *time.Time, by uuid.UUID, now time.Time) error {
	if err := a.changeable(by, now); err != nil {
		return err
	}
	next := *a
	next.ValidTo = validTo
	if err := next.checkEnd(now); err != nil {
		return err
	}
	next.Version++
	*a = next
	return nil
}

// Revoke ends a current assignment now. The row stays, with who ended it and why.
func (a *Assignment) Revoke(by uuid.UUID, reason string, now time.Time) error {
	if err := a.changeable(by, now); err != nil {
		return err
	}
	if len(strings.TrimSpace(reason)) > 500 {
		return invalid("reason", "at most 500 characters")
	}
	a.ValidTo, a.RevokedAt, a.RevokedBy, a.RevokeReason = &now, &now, &by, strings.TrimSpace(reason)
	a.Version++
	return nil
}

// changeable: only current assignments change, and never by their own holder.
func (a Assignment) changeable(by uuid.UUID, now time.Time) error {
	if a.UserID == by {
		return ErrSelf
	}
	if s := a.StateAt(now); s == StateRevoked || s == StateExpired {
		return ErrEnded
	}
	return nil
}

func (a Assignment) checkEnd(now time.Time) error {
	switch {
	case a.Acting && a.ValidTo == nil:
		return invalid("validTo", "required for an acting role")
	case a.ValidTo != nil && !a.ValidTo.After(a.ValidFrom):
		return invalid("validTo", "after validFrom")
	case a.ValidTo != nil && !a.ValidTo.After(now):
		return invalid("validTo", "in the future (use revoke to end it now)")
	}
	return nil
}

// ---------- events (outbox) ----------

const (
	EventAssigned = "foundation.RoleAssigned.v1"
	EventChanged  = "foundation.RoleAssignmentChanged.v1"
	EventRevoked  = "foundation.RoleRevoked.v1"
)

var EventTypes = []string{EventAssigned, EventChanged, EventRevoked, EventAppointmentProposed, EventAppointmentDecided}

// Changed is published for every assignment change (notify the person, refresh caches).
type Changed struct {
	Type         string     `json:"-"`
	AssignmentID uuid.UUID  `json:"assignmentId"`
	UserID       uuid.UUID  `json:"userId"`
	Role         string     `json:"role"`
	Scope        Scope      `json:"scope"`
	ScopeID      *uuid.UUID `json:"scopeId,omitempty"`
	ValidFrom    time.Time  `json:"validFrom"`
	ValidTo      *time.Time `json:"validTo,omitempty"`
	Acting       bool       `json:"acting"`
	Version      int        `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.AssignmentID }

func changed(typ string, a Assignment) Changed {
	return Changed{Type: typ, AssignmentID: a.ID, UserID: a.UserID, Role: a.Role, Scope: a.Scope, ScopeID: a.ScopeID,
		ValidFrom: a.ValidFrom, ValidTo: a.ValidTo, Acting: a.Acting, Version: a.Version}
}
