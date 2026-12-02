// Package staff is M04's staff accounts (Admin Flows A-04, ADR-006): a staff member is a
// person with an account and a staff record. Accounts go invited → active → suspended →
// deactivated; a re-hire reactivates the old account, never a new one. Sign-in lives with
// the identity provider (IdentityProvider port): this package never sees a password.
// Pure rules here.
package staff

import (
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusInvited     Status = "invited"     // login created, invite sent, not signed in yet
	StatusActive      Status = "active"      // has signed in at least once (or was seeded active)
	StatusSuspended   Status = "suspended"   // can't sign in for now; roles are kept
	StatusDeactivated Status = "deactivated" // has left: can't sign in, every role ended
)

type Contract string

const (
	ContractPermanent Contract = "permanent"
	ContractPartTime  Contract = "part_time"
	ContractVisiting  Contract = "visiting"
)

// InviteLifetime is how long an invite link works (A-04: "expires 7 days").
// @TODO: This should be an env configuration
const InviteLifetime = 7 * 24 * time.Hour

type Member struct {
	UserID          uuid.UUID
	PersonID        uuid.UUID
	Subject         string // the identity provider's user id (users.oidc_subject)
	GivenNames      string
	FamilyName      string
	StaffNumber     string
	Contract        Contract
	Email           string
	Phone           string
	Locale          string // en, fr or "" (the institution's default)
	Status          Status
	InvitedAt       *time.Time
	InviteExpiresAt *time.Time
	ActivatedAt     *time.Time
	DeactivatedAt   *time.Time
	LastSignInAt    *time.Time // the latest web sign-in; nil when never
	Version         int
	CreatedAt       time.Time
}

// InviteExpired: invited, and the link has run out (A-04 "Invites pending" → resend).
func (m Member) InviteExpired(now time.Time) bool {
	return m.Status == StatusInvited && m.InviteExpiresAt != nil && !m.InviteExpiresAt.After(now)
}

// ---------- errors ----------

var (
	ErrNotFound          = apperr.NotFound("staff.not_found")
	ErrStaffNumberTaken  = apperr.Conflict("staff.staff_number_taken")
	ErrEmailTaken        = apperr.Conflict("staff.email_taken")
	ErrLoginTaken        = apperr.Conflict("staff.login_taken")
	ErrSelf              = &apperr.Error{Code: "staff.self", Status: 403}
	ErrStaleVersion      = apperr.Conflict(apperr.CodeConflict)
	ErrIdentityProvider  = &apperr.Error{Code: "staff.identity_provider_unavailable", Status: 502}
	ErrDeactivatedLocked = apperr.Conflict("staff.deactivated")
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"staff.not_found", "staff.staff_number_taken", "staff.email_taken", "staff.login_taken",
	"staff.self", "staff.identity_provider_unavailable", "staff.deactivated", "staff.wrong_status"}

func wrongStatus(have Status, need ...Status) error {
	return &apperr.Error{Code: "staff.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": need}}
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ---------- rules ----------

var (
	staffNumberPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/-]{1,19}$`)
	phonePattern       = regexp.MustCompile(`^\+?[0-9]{8,15}$`)
)

// Details are what an administrator types for a staff member.
type Details struct {
	GivenNames, FamilyName string
	StaffNumber            string
	Contract               Contract
	Email                  string
	Phone                  string
	Locale                 string
}

// New records a staff member being invited. The login (Subject) is created at the identity
// provider first; the invite link works for InviteLifetime.
// now is the server time
func New(userID, personID uuid.UUID, subject string, d Details, now time.Time) (Member, error) {
	expires := now.Add(InviteLifetime)
	m := Member{UserID: userID, PersonID: personID, Subject: subject, Status: StatusInvited,
		InvitedAt: &now, InviteExpiresAt: &expires, Version: 1, CreatedAt: now}
	if err := d.normalise().applyTo(&m); err != nil {
		return Member{}, err
	}
	return m, nil
}

// Check validates details without creating anything (done before the login is created).
func (d Details) Check() (Details, error) {
	d = d.normalise()
	var m Member
	return d, d.applyTo(&m)
}

// normalise cleans up the values by stripping spaces and removing
// unwanted strings and spaces.
func (d Details) normalise() Details {
	d.GivenNames, d.FamilyName = strings.TrimSpace(d.GivenNames), strings.TrimSpace(d.FamilyName)
	d.StaffNumber = strings.ToUpper(strings.TrimSpace(d.StaffNumber))
	d.Email = strings.ToLower(strings.TrimSpace(d.Email))
	d.Phone = strings.NewReplacer(" ", "", "-", "", ".", "").Replace(strings.TrimSpace(d.Phone))
	d.Locale = strings.ToLower(strings.TrimSpace(d.Locale))
	return d
}

func (d Details) applyTo(m *Member) error {
	switch {
	case d.GivenNames == "" || len(d.GivenNames) > 100:
		return invalid("givenNames", "1-100 characters")
	case d.FamilyName == "" || len(d.FamilyName) > 100:
		return invalid("familyName", "1-100 characters")
	case !staffNumberPattern.MatchString(d.StaffNumber):
		return invalid("staffNumber", "2-20 letters, digits, / or -")
	case d.Contract != ContractPermanent && d.Contract != ContractPartTime && d.Contract != ContractVisiting:
		return invalid("contract", "permanent, part_time or visiting")
	case !validEmail(d.Email):
		return invalid("email", "an email address; the invite is sent there")
	case d.Phone != "" && !phonePattern.MatchString(d.Phone):
		return invalid("phone", "8-15 digits, optionally starting with +")
	case d.Locale != "" && d.Locale != "en" && d.Locale != "fr":
		return invalid("locale", "en, fr or empty")
	}
	m.GivenNames, m.FamilyName, m.StaffNumber, m.Contract = d.GivenNames, d.FamilyName, d.StaffNumber, d.Contract
	m.Email, m.Phone, m.Locale = d.Email, d.Phone, d.Locale
	return nil
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

// Changes is a partial edit: nil fields stay as they are.
type Changes struct {
	GivenNames, FamilyName *string
	StaffNumber            *string
	Contract               *Contract
	Email                  *string
	Phone                  *string
	Locale                 *string
}

// Edit changes a staff member's details. A deactivated account is kept as it was when the
// person left (reactivate first).
func (m *Member) Edit(c Changes) error {
	if m.Status == StatusDeactivated {
		return ErrDeactivatedLocked
	}
	d := Details{GivenNames: m.GivenNames, FamilyName: m.FamilyName, StaffNumber: m.StaffNumber, Contract: m.Contract,
		Email: m.Email, Phone: m.Phone, Locale: m.Locale}
	set(&d.GivenNames, c.GivenNames)
	set(&d.FamilyName, c.FamilyName)
	set(&d.StaffNumber, c.StaffNumber)
	set(&d.Contract, c.Contract)
	set(&d.Email, c.Email)
	set(&d.Phone, c.Phone)
	set(&d.Locale, c.Locale)
	next := *m
	if err := d.normalise().applyTo(&next); err != nil {
		return err
	}
	next.Version++
	*m = next
	return nil
}

// LoginChanged reports whether an edit touched what the identity provider holds.
func (m Member) LoginChanged(before Member) bool {
	return m.Email != before.Email || m.GivenNames != before.GivenNames || m.FamilyName != before.FamilyName ||
		m.Locale != before.Locale
}

// ResendInvite gives an invited member a fresh link.
func (m *Member) ResendInvite(now time.Time) error {
	if m.Status != StatusInvited {
		return wrongStatus(m.Status, StatusInvited)
	}
	expires := now.Add(InviteLifetime)
	m.InviteExpiresAt, m.Version = &expires, m.Version+1
	return nil
}

// Suspend stops an active account from signing in for now. Roles are kept.
func (m *Member) Suspend(by uuid.UUID) error {
	if m.UserID == by {
		return ErrSelf
	}
	if m.Status != StatusActive {
		return wrongStatus(m.Status, StatusActive)
	}
	m.Status, m.Version = StatusSuspended, m.Version+1
	return nil
}

// Reactivate lets a suspended or deactivated account sign in again (a re-hire keeps its
// history, A-04). Roles ended at deactivation are not restored: grant them again.
func (m *Member) Reactivate(by uuid.UUID, now time.Time) error {
	if m.UserID == by {
		return ErrSelf
	}
	if m.Status != StatusSuspended && m.Status != StatusDeactivated {
		return wrongStatus(m.Status, StatusSuspended, StatusDeactivated)
	}
	m.Status, m.DeactivatedAt, m.Version = StatusActive, nil, m.Version+1
	if m.ActivatedAt == nil {
		m.ActivatedAt = &now
	}
	return nil
}

// Deactivate closes the account of someone who left. The caller ends their roles the same
// day, in the same transaction (A-02, A-04).
// TODO(A-04): hand over open items (unapproved marks sheets, pending approvals) first.
func (m *Member) Deactivate(by uuid.UUID, now time.Time) error {
	if m.UserID == by {
		return ErrSelf
	}
	if m.Status == StatusDeactivated {
		return wrongStatus(m.Status, StatusInvited, StatusActive, StatusSuspended)
	}
	m.Status, m.DeactivatedAt, m.InviteExpiresAt, m.Version = StatusDeactivated, &now, nil, m.Version+1
	return nil
}

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// ---------- events (outbox) ----------

const (
	EventInvited     = "foundation.StaffInvited.v1"
	EventUpdated     = "foundation.StaffUpdated.v1"
	EventSuspended   = "foundation.StaffSuspended.v1"
	EventReactivated = "foundation.StaffReactivated.v1"
	EventDeactivated = "foundation.StaffDeactivated.v1"
)

var EventTypes = []string{EventInvited, EventUpdated, EventSuspended, EventReactivated, EventDeactivated}

// Changed is published for every staff account change; Type says which.
type Changed struct {
	Type     string    `json:"-"`
	UserID   uuid.UUID `json:"userId"`
	PersonID uuid.UUID `json:"personId"`
	Status   Status    `json:"status"`
	Version  int       `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.UserID }

func changed(typ string, m Member) Changed {
	return Changed{Type: typ, UserID: m.UserID, PersonID: m.PersonID, Status: m.Status, Version: m.Version}
}
