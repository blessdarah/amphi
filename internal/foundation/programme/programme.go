// Package programme is M02's programmes: what can be studied, owned by a department
// (PRD Wave 0 §M02 "Programme"). Curriculum versions, which list the courses level by
// level, come later. Pure rules live in this file.
package programme

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusDraft   Status = "draft"   // being prepared by the department; can be deleted
	StatusActive  Status = "active"  // approved by the Dean, open for intake
	StatusClosed  Status = "closed"  // closed to new intake; current students carry on
	StatusRetired Status = "retired" // no students left; kept for history, code reserved
)

type Cycle string

// LMD cycles. TODO: configurable cycles (HND, BTS, professional Master) — PRD open question.
const (
	CycleLicence  Cycle = "licence"
	CycleMaster   Cycle = "master"
	CycleDoctorat Cycle = "doctorat"
)

type Mode string

const (
	ModeFullTime Mode = "full_time"
	ModePartTime Mode = "part_time"
	ModeEvening  Mode = "evening"
	ModeDistance Mode = "distance"
)

// Option is a specialisation, chosen from a given level.
type Option struct {
	Code           string
	NameEN, NameFR string
	FromLevel      int
}

type Programme struct {
	ID                 uuid.UUID
	DepartmentID       uuid.UUID   // owning department
	Contributors       []uuid.UUID // departments that supply courses
	Code               string
	NameEN, NameFR     string
	Cycle              Cycle
	QualEN, QualFR     string // qualification awarded, e.g. Bachelor of Science
	Levels             int
	TotalCredits       int
	Mode               Mode
	MinSemesterCredits *int // nil: the academic rules' default
	MaxSemesterCredits *int
	Options            []Option
	Status             Status
	Version            int
	CreatedAt          time.Time
	UpdatedAt          time.Time
	ActivatedAt        *time.Time
	ClosedAt           *time.Time
	RetiredAt          *time.Time
}

// Name is the programme name in the given locale.
func (p Programme) Name(locale string) string {
	if locale == "fr" {
		return p.NameFR
	}
	return p.NameEN
}

// ---------- errors ----------

var (
	ErrNotFound          = apperr.NotFound("programme.not_found")
	ErrCodeTaken         = apperr.Conflict("programme.code_taken")
	ErrUnknownDepartment = apperr.Invalid("programme.unknown_department", nil)
	ErrStructureLocked   = apperr.Conflict("programme.structure_locked")
	ErrStaleVersion      = apperr.Conflict(apperr.CodeConflict)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"programme.not_found", "programme.code_taken", "programme.unknown_department",
	"programme.invalid_code", "programme.structure_locked", "programme.wrong_status", "programme.has_students"}

// wrongStatus says the action needs another status; params say which.
func wrongStatus(have Status, need ...Status) error {
	return &apperr.Error{Code: "programme.wrong_status", Status: 409,
		Params: map[string]any{"status": have, "allowed": need}}
}

func hasStudents(n int) error {
	return &apperr.Error{Code: "programme.has_students", Status: 409, Params: map[string]any{"currentStudents": n}}
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ---------- rules ----------

// codePattern: letters and digits in up to four hyphenated parts, e.g. BSC-CSC, MSC-AI.
var codePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,9}(-[A-Z0-9]{1,10}){0,3}$`)
var optionCode = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,9}$`)

// NormaliseCode turns " bsc csc " into "BSC-CSC".
func NormaliseCode(code string) string {
	return strings.Join(strings.Fields(strings.ToUpper(strings.ReplaceAll(code, "_", "-"))), "-")
}

// Details are every field a department sets.
type Details struct {
	NameEN, NameFR     string
	Cycle              Cycle
	QualEN, QualFR     string
	Levels             int
	TotalCredits       int
	Mode               Mode
	MinSemesterCredits *int
	MaxSemesterCredits *int
	Options            []Option
	Contributors       []uuid.UUID
}

// New creates a programme. It starts as a draft for the Dean to approve, unless the
// institution is still being set up (established = true): its programmes already run.
func New(id, department uuid.UUID, code string, d Details, established bool, now time.Time) (Programme, error) {
	p := Programme{
		ID:           id,
		DepartmentID: department,
		Code:         NormaliseCode(code),
		Status:       StatusDraft,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if !codePattern.MatchString(p.Code) {
		return Programme{}, apperr.Invalid("programme.invalid_code", map[string]any{"code": p.Code})
	}
	d.applyTo(&p)
	if err := p.validate(); err != nil {
		return Programme{}, err
	}
	if established {
		p.Status, p.ActivatedAt = StatusActive, &now
	}
	return p, nil
}

func (d Details) applyTo(p *Programme) {
	p.NameEN, p.NameFR = strings.TrimSpace(d.NameEN), strings.TrimSpace(d.NameFR)
	p.QualEN, p.QualFR = strings.TrimSpace(d.QualEN), strings.TrimSpace(d.QualFR)
	p.Cycle, p.Levels, p.TotalCredits, p.Mode = d.Cycle, d.Levels, d.TotalCredits, d.Mode
	p.MinSemesterCredits, p.MaxSemesterCredits = d.MinSemesterCredits, d.MaxSemesterCredits
	p.Options = make([]Option, 0, len(d.Options))
	for _, o := range d.Options {
		p.Options = append(p.Options, Option{Code: strings.ToUpper(strings.TrimSpace(o.Code)),
			NameEN: strings.TrimSpace(o.NameEN), NameFR: strings.TrimSpace(o.NameFR), FromLevel: o.FromLevel})
	}
	p.Contributors = slices.Clone(d.Contributors)
	slices.SortFunc(p.Contributors, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	p.Contributors = slices.Compact(p.Contributors)
}

func (p Programme) details() Details {
	return Details{NameEN: p.NameEN, NameFR: p.NameFR, Cycle: p.Cycle, QualEN: p.QualEN, QualFR: p.QualFR,
		Levels: p.Levels, TotalCredits: p.TotalCredits, Mode: p.Mode, MinSemesterCredits: p.MinSemesterCredits,
		MaxSemesterCredits: p.MaxSemesterCredits, Options: slices.Clone(p.Options), Contributors: slices.Clone(p.Contributors)}
}

// Changes is a partial edit: nil fields stay as they are. Options and Contributors,
// when given, replace the whole list.
type Changes struct {
	NameEN, NameFR     *string
	QualEN, QualFR     *string
	Mode               *Mode
	Contributors       *[]uuid.UUID
	Cycle              *Cycle
	Levels             *int
	TotalCredits       *int
	MinSemesterCredits **int // set to a nil *int to go back to the default
	MaxSemesterCredits **int
	Options            *[]Option
}

// structural reports whether the change touches what curricula are built on: cycle,
// levels, credits, credit limits, options. Those are fixed once the programme is approved.
func (c Changes) structural(p Programme) bool {
	return (c.Cycle != nil && *c.Cycle != p.Cycle) || (c.Levels != nil && *c.Levels != p.Levels) ||
		(c.TotalCredits != nil && *c.TotalCredits != p.TotalCredits) ||
		(c.MinSemesterCredits != nil && !sameInt(*c.MinSemesterCredits, p.MinSemesterCredits)) ||
		(c.MaxSemesterCredits != nil && !sameInt(*c.MaxSemesterCredits, p.MaxSemesterCredits)) ||
		(c.Options != nil && !slices.Equal(*c.Options, p.Options))
}

// Edit changes a programme. Names, qualification, mode and contributing departments can
// change until it is retired; its structure only while it is a draft.
// TODO(M02 curricula): a structural change will need a new curriculum version.
func (p *Programme) Edit(c Changes, now time.Time) error {
	if p.Status == StatusRetired {
		return wrongStatus(p.Status, StatusDraft, StatusActive, StatusClosed)
	}
	if p.Status != StatusDraft && c.structural(*p) {
		return ErrStructureLocked
	}
	d := p.details()
	set(&d.NameEN, c.NameEN)
	set(&d.NameFR, c.NameFR)
	set(&d.QualEN, c.QualEN)
	set(&d.QualFR, c.QualFR)
	set(&d.Mode, c.Mode)
	set(&d.Contributors, c.Contributors)
	set(&d.Cycle, c.Cycle)
	set(&d.Levels, c.Levels)
	set(&d.TotalCredits, c.TotalCredits)
	set(&d.MinSemesterCredits, c.MinSemesterCredits)
	set(&d.MaxSemesterCredits, c.MaxSemesterCredits)
	set(&d.Options, c.Options)
	next := *p
	d.applyTo(&next)
	if err := next.validate(); err != nil {
		return err
	}
	next.Version, next.UpdatedAt = p.Version+1, now
	*p = next
	return nil
}

// Activate is the Dean's approval: a draft opens for intake, or a closed programme reopens.
func (p *Programme) Activate(now time.Time) error {
	if p.Status != StatusDraft && p.Status != StatusClosed {
		return wrongStatus(p.Status, StatusDraft, StatusClosed)
	}
	p.Status, p.ActivatedAt, p.ClosedAt = StatusActive, &now, nil
	p.Version, p.UpdatedAt = p.Version+1, now
	return nil
}

// Close stops new intake. Students already enrolled carry on (PRD edge case).
func (p *Programme) Close(now time.Time) error {
	if p.Status != StatusActive {
		return wrongStatus(p.Status, StatusActive)
	}
	p.Status, p.ClosedAt, p.Version, p.UpdatedAt = StatusClosed, &now, p.Version+1, now
	return nil
}

// Retire ends a programme once nobody is studying in it any more.
func (p *Programme) Retire(currentStudents int, now time.Time) error {
	if p.Status != StatusActive && p.Status != StatusClosed {
		return wrongStatus(p.Status, StatusActive, StatusClosed)
	}
	if currentStudents > 0 {
		return hasStudents(currentStudents)
	}
	p.Status, p.RetiredAt, p.Version, p.UpdatedAt = StatusRetired, &now, p.Version+1, now
	return nil
}

// CanDelete: only a draft that never went active, since nothing can point at it yet.
func (p Programme) CanDelete() error {
	if p.Status != StatusDraft {
		return wrongStatus(p.Status, StatusDraft)
	}
	return nil
}

func (p Programme) validate() error {
	switch {
	case p.NameEN == "" || len(p.NameEN) > 200:
		return invalid("nameEn", "1-200 characters")
	case p.NameFR == "" || len(p.NameFR) > 200:
		return invalid("nameFr", "1-200 characters")
	case p.QualEN == "" || len(p.QualEN) > 200:
		return invalid("qualificationEn", "1-200 characters")
	case p.QualFR == "" || len(p.QualFR) > 200:
		return invalid("qualificationFr", "1-200 characters")
	case p.Cycle != CycleLicence && p.Cycle != CycleMaster && p.Cycle != CycleDoctorat:
		return invalid("cycle", "licence, master or doctorat")
	case p.Mode != ModeFullTime && p.Mode != ModePartTime && p.Mode != ModeEvening && p.Mode != ModeDistance:
		return invalid("mode", "full_time, part_time, evening or distance")
	case p.Levels < 1 || p.Levels > 8:
		return invalid("levels", "between 1 and 8")
	case p.TotalCredits < 1 || p.TotalCredits > 600:
		return invalid("totalCredits", "between 1 and 600")
	case p.MinSemesterCredits != nil && (*p.MinSemesterCredits < 0 || *p.MinSemesterCredits > 60):
		return invalid("minSemesterCredits", "between 0 and 60")
	case p.MaxSemesterCredits != nil && (*p.MaxSemesterCredits < 1 || *p.MaxSemesterCredits > 60):
		return invalid("maxSemesterCredits", "between 1 and 60")
	case p.MinSemesterCredits != nil && p.MaxSemesterCredits != nil && *p.MinSemesterCredits > *p.MaxSemesterCredits:
		return invalid("minSemesterCredits", "at most maxSemesterCredits")
	case len(p.Options) > 20:
		return invalid("options", "at most 20")
	case len(p.Contributors) > 10:
		return invalid("contributingDepartmentIds", "at most 10")
	case slices.Contains(p.Contributors, p.DepartmentID):
		return invalid("contributingDepartmentIds", "the owning department isn't a contributor")
	}
	seen := map[string]bool{}
	for _, o := range p.Options {
		switch {
		case !optionCode.MatchString(o.Code):
			return invalid("options.code", "letters, digits or hyphens, starting with a letter, at most 10")
		case seen[o.Code]:
			return invalid("options.code", "unique within the programme")
		case o.NameEN == "" || o.NameFR == "" || len(o.NameEN) > 200 || len(o.NameFR) > 200:
			return invalid("options.name", "1-200 characters in both languages")
		case o.FromLevel < 1 || o.FromLevel > p.Levels:
			return invalid("options.fromLevel", "between 1 and the programme's levels")
		}
		seen[o.Code] = true
	}
	return nil
}

func sameInt(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// ---------- events (outbox) ----------

const (
	EventCreated   = "foundation.ProgrammeCreated.v1"
	EventUpdated   = "foundation.ProgrammeUpdated.v1"
	EventActivated = "foundation.ProgrammeActivated.v1"
	EventClosed    = "foundation.ProgrammeClosed.v1"
	EventRetired   = "foundation.ProgrammeRetired.v1"
	EventDeleted   = "foundation.ProgrammeDeleted.v1"
)

var EventTypes = []string{EventCreated, EventUpdated, EventActivated, EventClosed, EventRetired, EventDeleted}

// Changed is published for every programme change; Type says which.
type Changed struct {
	Type         string    `json:"-"`
	ProgrammeID  uuid.UUID `json:"programmeId"`
	DepartmentID uuid.UUID `json:"departmentId"`
	Code         string    `json:"code"`
	Status       Status    `json:"status"`
	Version      int       `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.ProgrammeID }

func changed(typ string, p Programme) Changed {
	return Changed{Type: typ, ProgrammeID: p.ID, DepartmentID: p.DepartmentID, Code: p.Code, Status: p.Status, Version: p.Version}
}
