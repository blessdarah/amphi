// Package institution is M01 part A, the institution profile: the school's own record
// (a tenant) and its one-way step from setting up to live ("Setup once, settings forever").
// While a school is onboarding its structure is loaded as it already exists (faculties are
// created active); once it is live, structural changes need approval. Pure rules live in
// this file.
package institution

import (
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Status is the tenant's status (tenants.status).
type Status string

const (
	StatusOnboarding Status = "onboarding"
	StatusActive     Status = "active"
	StatusSuspended  Status = "suspended"
	StatusOffboarded Status = "offboarded"
)

// Profile is the current school's record. tenants is a global table, so it is read through
// a function that only ever returns the caller's own tenant (migration 00009).
//
// Names, default language and time zone live on tenants; the rest is the institution_profiles
// row (migration 00011), which doesn't exist until the first save: ProfileID is zero and
// Version 0 until then.
type Profile struct {
	ID        uuid.UUID // the tenant
	Slug      string
	NameEN    string
	NameFR    string
	Kind      string // university or affiliated_institute
	Status    Status
	Locale    string
	TimeZone  string
	CreatedAt time.Time

	ProfileID       uuid.UUID // outbox aggregate of profile edits
	ShortNameEN     string
	ShortNameFR     string
	Acronym         string
	Contact         Contact
	BrandColour     string // #rrggbb or ""
	Currency        string // XAF
	MatriculeFormat string // "" until set, e.g. {YY}{FAC}{SEQ:4}
	Motto           string // optional, on transcripts and the portal
	Country         string // ISO 3166-1 alpha-2, e.g. CM
	Region          string // e.g. North-West
	Version         int    // send back when editing; 0 = never edited
	UpdatedAt       *time.Time
}

// Name is the institution name in the given locale.
func (p Profile) Name(locale string) string {
	if locale == "fr" {
		return p.NameFR
	}
	return p.NameEN
}

// Check is one item of the go-live checklist.
type Check struct {
	Name string
	OK   bool
}

// Readiness check names, in the order they are shown. Add new ones here and in Service.checks.
const (
	CheckActiveFaculty         = "active_faculty"          // at least one active faculty or school
	CheckActiveDepartment      = "active_department"       // at least one active department
	CheckAcademicYearPublished = "academic_year_published" // a published academic calendar (M01 C)
	CheckAcademicRules         = "academic_rules"          // university-wide academic rules approved (A-08): the grade scale and the rest
	// TODO(M01): fee_structure and the other set-up steps as they land.
)

// Ready is true when every check passed.
func Ready(checks []Check) bool { return len(failed(checks)) == 0 }

func failed(checks []Check) []string {
	out := []string{}
	for _, c := range checks {
		if !c.OK {
			out = append(out, c.Name)
		}
	}
	return out
}

// ---------- errors ----------

var ErrNotOnboarding = apperr.Conflict("institution.not_onboarding")

// notReady carries the names of the failed checks in params.failed.
func notReady(failed []string) error {
	return &apperr.Error{Code: "institution.not_ready", Status: 409, Params: map[string]any{"failed": failed}}
}

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"institution.not_onboarding", "institution.not_ready",
	"institution.no_logo", "institution.logo_too_large", "institution.logo_type",
	"institution.matricule_format_locked", "institution.matricule_format_invalid"}

// ---------- rules ----------

// GoLive is the one-way step onboarding → active. It is refused unless the school is still
// onboarding (a live, suspended or offboarded school can't go live again) and every
// readiness check passed. The returned profile is the school after the change.
func (p Profile) GoLive(checks []Check) (Profile, error) {
	if p.Status != StatusOnboarding {
		return Profile{}, ErrNotOnboarding
	}
	if f := failed(checks); len(f) > 0 {
		return Profile{}, notReady(f)
	}
	p.Status = StatusActive
	return p, nil
}

// ---------- events (outbox) ----------

const (
	EventWentLive       = "foundation.InstitutionWentLive.v1"
	EventProfileUpdated = "foundation.InstitutionProfileUpdated.v1"
)

var EventTypes = []string{EventWentLive, EventProfileUpdated}

// WentLive is published once, when the school goes live.
type WentLive struct {
	TenantID uuid.UUID `json:"tenantId"`
	Slug     string    `json:"slug"`
	At       time.Time `json:"at"`
}

func (e WentLive) EventType() string      { return EventWentLive }
func (e WentLive) AggregateID() uuid.UUID { return e.TenantID }

// ProfileUpdated is published on every saved profile edit, with the fields that changed
// (e.g. document templates re-render when names or contact details change).
type ProfileUpdated struct {
	TenantID  uuid.UUID `json:"tenantId"`
	ProfileID uuid.UUID `json:"profileId"`
	Version   int       `json:"version"`
	Changed   []string  `json:"changed"`
}

func (e ProfileUpdated) EventType() string      { return EventProfileUpdated }
func (e ProfileUpdated) AggregateID() uuid.UUID { return e.ProfileID }
