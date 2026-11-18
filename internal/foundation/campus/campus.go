// Package campus is M01's campuses (A-01 step 2, PRD Wave 0 §B): a separate list from the
// org tree, with a town and a time zone each. A unit can be on one or more campuses. Pure
// rules live in this file.
package campus

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusActive   Status = "active"
	StatusArchived Status = "archived" // kept for history; the code stays reserved
)

type Campus struct {
	ID         uuid.UUID
	Code       string
	NameEN     string
	NameFR     string
	Town       string
	TimeZone   string // IANA, e.g. Africa/Douala
	Status     Status
	Version    int
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ArchivedAt *time.Time
	IsMain     bool // the main campus: its address prints on official documents (one per school)
	Units      int  // units on this campus (read only)
}

// Name is the campus name in the given locale.
func (c Campus) Name(locale string) string {
	if locale == "fr" {
		return c.NameFR
	}
	return c.NameEN
}

// ---------- errors ----------

var (
	ErrNotFound     = apperr.NotFound("campus.not_found")
	ErrCodeTaken    = apperr.Conflict("campus.code_taken")
	ErrStaleVersion = apperr.Conflict(apperr.CodeConflict)
	ErrUnknownUnit  = apperr.NotFound("campus.unknown_unit")
	// ErrIsMain: the main campus can't be archived; make another one main first.
	ErrIsMain = apperr.Conflict("campus.is_main")
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"campus.not_found", "campus.code_taken", "campus.invalid_code", "campus.invalid_time_zone",
	"campus.wrong_status", "campus.in_use", "campus.unknown_unit", "campus.not_active", "campus.is_main"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ---------- rules ----------

// codePattern: 2 to 10 letters or digits, starting with a letter, e.g. MAIN, BAMBILI, BUEA2.
var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)

// Input is what an administrator types for a campus.
type Input struct {
	NameEN, NameFR, Town, TimeZone string
}

// New creates an active campus. An empty time zone takes the institution's.
func New(id uuid.UUID, code string, in Input, institutionTZ string, now time.Time) (Campus, error) {
	c := Campus{ID: id, Code: strings.ToUpper(strings.TrimSpace(code)), Status: StatusActive, Version: 1,
		CreatedAt: now, UpdatedAt: now}
	if !codePattern.MatchString(c.Code) {
		return Campus{}, apperr.Invalid("campus.invalid_code", map[string]any{"code": c.Code})
	}
	if strings.TrimSpace(in.TimeZone) == "" {
		in.TimeZone = institutionTZ
	}
	return c, c.set(in)
}

// Edit changes names, town or time zone (nil keeps the value). Archived campuses are read-only.
// It reports whether anything changed.
func (c *Campus) Edit(nameEN, nameFR, town, tz *string) (bool, error) {
	if c.Status != StatusActive {
		return false, wrongStatus(c.Status)
	}
	in := Input{NameEN: c.NameEN, NameFR: c.NameFR, Town: c.Town, TimeZone: c.TimeZone}
	for _, f := range []struct {
		dst *string
		src *string
	}{{&in.NameEN, nameEN}, {&in.NameFR, nameFR}, {&in.Town, town}, {&in.TimeZone, tz}} {
		if f.src != nil {
			*f.dst = *f.src
		}
	}
	before := *c
	if err := c.set(in); err != nil {
		*c = before
		return false, err
	}
	if c.NameEN == before.NameEN && c.NameFR == before.NameFR && c.Town == before.Town && c.TimeZone == before.TimeZone {
		return false, nil
	}
	c.Version++
	return true, nil
}

// Archive takes a campus out of use. Refused while units are on it: move them first (the same
// idea as BR-FND-002 for units).
func (c *Campus) Archive(now time.Time) error {
	if c.Status != StatusActive {
		return wrongStatus(c.Status)
	}
	if c.IsMain {
		return ErrIsMain
	}
	if c.Units > 0 {
		return &apperr.Error{Code: "campus.in_use", Status: 409, Params: map[string]any{"units": c.Units}}
	}
	c.Status, c.ArchivedAt, c.Version = StatusArchived, &now, c.Version+1
	return nil
}

// CanBeMain: only an active campus can be the main one.
func (c Campus) CanBeMain() error {
	if c.Status != StatusActive {
		return wrongStatus(c.Status)
	}
	return nil
}

// Reactivate brings an archived campus back.
func (c *Campus) Reactivate() error {
	if c.Status != StatusArchived {
		return wrongStatus(c.Status)
	}
	c.Status, c.ArchivedAt, c.Version = StatusActive, nil, c.Version+1
	return nil
}

func (c *Campus) set(in Input) error {
	c.NameEN, c.NameFR = strings.TrimSpace(in.NameEN), strings.TrimSpace(in.NameFR)
	c.Town, c.TimeZone = strings.TrimSpace(in.Town), strings.TrimSpace(in.TimeZone)
	switch {
	case c.NameEN == "" || len(c.NameEN) > 200:
		return invalid("nameEn", "1 to 200 characters")
	case c.NameFR == "" || len(c.NameFR) > 200:
		return invalid("nameFr", "1 to 200 characters")
	case c.Town == "" || len(c.Town) > 100:
		return invalid("town", "1 to 100 characters")
	}
	if _, err := time.LoadLocation(c.TimeZone); err != nil || c.TimeZone == "" || c.TimeZone == "Local" {
		return apperr.Invalid("campus.invalid_time_zone", map[string]any{"timeZone": c.TimeZone})
	}
	return nil
}

func wrongStatus(have Status) error {
	return &apperr.Error{Code: "campus.wrong_status", Status: 409, Params: map[string]any{"status": have}}
}

// CheckForUnit: a unit's campuses must all be active (archived ones can't take new units, but a
// unit already on one keeps it until it is changed). current is what the unit is on now.
func CheckForUnit(chosen []Campus, current []uuid.UUID) error {
	for _, c := range chosen {
		if c.Status != StatusActive && !contains(current, c.ID) {
			return &apperr.Error{Code: "campus.not_active", Status: 409, Params: map[string]any{"campus": c.Code}}
		}
	}
	return nil
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// ---------- events ----------

const (
	EventCreated     = "foundation.CampusCreated.v1"
	EventChanged     = "foundation.CampusChanged.v1"
	EventArchived    = "foundation.CampusArchived.v1"
	EventReactivated = "foundation.CampusReactivated.v1"
)

var EventTypes = []string{EventCreated, EventChanged, EventArchived, EventReactivated}

type Event struct {
	Type     string    `json:"-"`
	CampusID uuid.UUID `json:"campusId"`
	Code     string    `json:"code"`
	Status   Status    `json:"status"`
	TimeZone string    `json:"timeZone"`
	Version  int       `json:"version"`
}

func (e Event) EventType() string      { return e.Type }
func (e Event) AggregateID() uuid.UUID { return e.CampusID }
