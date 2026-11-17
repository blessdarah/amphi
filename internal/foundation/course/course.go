// Package course is M03, the course bank: one list of every course the institution
// teaches, owned by departments and reused by any programme (PRD Wave 0, State
// Machines §2.4, BR-FND-012 to 015). Pure rules live in this file.
package course

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusActive  Status = "active"
	StatusRetired Status = "retired"
	StatusDeleted Status = "deleted" // kept so the code is never reused
)

type Language string

const (
	LanguageEN        Language = "en"
	LanguageFR        Language = "fr"
	LanguageBilingual Language = "bilingual"
)

type Hours struct{ Lecture, Tutorial, Practical int }

// Weighting is the default CA / exam split in percent. Offerings may override it later.
type Weighting struct{ CA, Exam int }

type Course struct {
	ID               uuid.UUID
	DepartmentID     uuid.UUID
	Code             string
	TitleEN, TitleFR string
	Credits          int
	Hours            Hours
	Weighting        Weighting
	Language         Language
	Description      string
	LearningOutcomes []string
	Status           Status
	Version          int
	CreatedAt        time.Time
	UpdatedAt        time.Time
	RetiredAt        *time.Time
}

// Title is the course title in the given locale.
func (c Course) Title(locale string) string {
	if locale == "fr" {
		return c.TitleFR
	}
	return c.TitleEN
}

// ---------- errors ----------

var (
	ErrNotFound          = apperr.NotFound("course.not_found")
	ErrCodeTaken         = apperr.Conflict("course.code_taken")
	ErrUnknownDepartment = apperr.Invalid("course.unknown_department", nil)
	ErrNotActive         = apperr.Conflict("course.not_active")
	ErrInUse             = apperr.Conflict("course.in_use")
	ErrNeedsApproval     = apperr.Conflict("course.change_needs_approval")
	ErrStaleVersion      = apperr.Conflict(apperr.CodeConflict)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"course.not_found", "course.code_taken", "course.unknown_department",
	"course.not_active", "course.in_use", "course.change_needs_approval", "course.invalid_code"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// ---------- rules ----------

// codePattern is the default course code pattern, e.g. CSC301 or ENG101A.
// TODO(M30): read the institution's own pattern from its settings.
var codePattern = regexp.MustCompile(`^[A-Z]{2,4}[0-9]{3}[A-Z]?$`)

// NormaliseCode turns "csc 301" or "CSC-301" into "CSC301".
func NormaliseCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	return strings.NewReplacer(" ", "", "-", "").Replace(code)
}

// New creates an active course. HODs create courses directly as active (State Machines §2.4).
func New(id, department uuid.UUID, code string, d Details, now time.Time) (Course, error) {
	c := Course{ID: id, DepartmentID: department, Code: NormaliseCode(code), Status: StatusActive,
		Version: 1, CreatedAt: now, UpdatedAt: now}
	if !codePattern.MatchString(c.Code) {
		return Course{}, apperr.Invalid("course.invalid_code", map[string]any{"code": c.Code})
	}
	d.applyTo(&c)
	return c, c.validate()
}

// Details are the fields set at creation and editable afterwards.
type Details struct {
	TitleEN, TitleFR string
	Credits          int
	Hours            Hours
	Weighting        Weighting
	Language         Language
	Description      string
	LearningOutcomes []string
}

func (d Details) applyTo(c *Course) {
	c.TitleEN, c.TitleFR = strings.TrimSpace(d.TitleEN), strings.TrimSpace(d.TitleFR)
	c.Credits, c.Hours, c.Weighting, c.Language = d.Credits, d.Hours, d.Weighting, d.Language
	c.Description = strings.TrimSpace(d.Description)
	c.LearningOutcomes = cleanOutcomes(d.LearningOutcomes)
}

// Changes is a partial edit: nil fields stay as they are.
type Changes struct {
	TitleEN, TitleFR *string
	Credits          *int
	Hours            *Hours
	Weighting        *Weighting
	Language         *Language
	Description      *string
	LearningOutcomes *[]string
}

// Edit applies changes to an active course. Once the course is used by a curriculum,
// credits and weighting only change through an approved change from an academic
// year (BR-FND-013), so they are refused here.
func (c *Course) Edit(ch Changes, inUse bool, now time.Time) error {
	if c.Status != StatusActive {
		return ErrNotActive
	}
	changesCredits := ch.Credits != nil && *ch.Credits != c.Credits
	changesWeighting := ch.Weighting != nil && *ch.Weighting != c.Weighting
	if inUse && (changesCredits || changesWeighting) {
		return ErrNeedsApproval
	}
	d := Details{TitleEN: c.TitleEN, TitleFR: c.TitleFR, Credits: c.Credits, Hours: c.Hours,
		Weighting: c.Weighting, Language: c.Language, Description: c.Description, LearningOutcomes: c.LearningOutcomes}
	set(&d.TitleEN, ch.TitleEN)
	set(&d.TitleFR, ch.TitleFR)
	set(&d.Credits, ch.Credits)
	set(&d.Hours, ch.Hours)
	set(&d.Weighting, ch.Weighting)
	set(&d.Language, ch.Language)
	set(&d.Description, ch.Description)
	set(&d.LearningOutcomes, ch.LearningOutcomes)
	next := *c
	d.applyTo(&next)
	if err := next.validate(); err != nil {
		return err
	}
	next.Version, next.UpdatedAt = c.Version+1, now
	*c = next
	return nil
}

// Retire takes an active course out of use. It stays visible on old transcripts (US-M03-05).
func (c *Course) Retire(now time.Time) error {
	if c.Status != StatusActive {
		return ErrNotActive
	}
	c.Status, c.RetiredAt, c.Version, c.UpdatedAt = StatusRetired, &now, c.Version+1, now
	return nil
}

// Delete removes a course that was never used. A used course can only be retired (BR-FND-015).
func (c *Course) Delete(inUse bool, now time.Time) error {
	if c.Status != StatusActive {
		return ErrNotActive
	}
	if inUse {
		return ErrInUse
	}
	c.Status, c.Version, c.UpdatedAt = StatusDeleted, c.Version+1, now
	return nil
}

func (c Course) validate() error {
	switch {
	case c.TitleEN == "" || len(c.TitleEN) > 200:
		return invalid("titleEn", "1-200 characters")
	case c.TitleFR == "" || len(c.TitleFR) > 200:
		return invalid("titleFr", "1-200 characters")
	case c.Credits < 1 || c.Credits > 30:
		return invalid("credits", "between 1 and 30")
	case !hoursOK(c.Hours.Lecture) || !hoursOK(c.Hours.Tutorial) || !hoursOK(c.Hours.Practical):
		return invalid("hours", "each between 0 and 500")
	case c.Weighting.CA < 0 || c.Weighting.Exam < 0 || c.Weighting.CA+c.Weighting.Exam != 100:
		return invalid("weighting", "ca + exam = 100")
	case c.Language != LanguageEN && c.Language != LanguageFR && c.Language != LanguageBilingual:
		return invalid("language", "en, fr or bilingual")
	case len(c.Description) > 4000:
		return invalid("description", "at most 4000 characters")
	case len(c.LearningOutcomes) > 20:
		return invalid("learningOutcomes", "at most 20")
	}
	for _, o := range c.LearningOutcomes {
		if len(o) > 300 {
			return invalid("learningOutcomes", "each at most 300 characters")
		}
	}
	return nil
}

func hoursOK(h int) bool { return h >= 0 && h <= 500 }

func cleanOutcomes(in []string) []string {
	out := make([]string, 0, len(in))
	for _, o := range in {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// ---------- events (outbox) ----------

const (
	EventCreated = "foundation.CourseCreated.v1"
	EventUpdated = "foundation.CourseUpdated.v1"
	EventRetired = "foundation.CourseRetired.v1"
	EventDeleted = "foundation.CourseDeleted.v1"
)

var EventTypes = []string{EventCreated, EventUpdated, EventRetired, EventDeleted}

// Changed is published for every course change; Type says which.
type Changed struct {
	Type         string    `json:"-"`
	CourseID     uuid.UUID `json:"courseId"`
	DepartmentID uuid.UUID `json:"departmentId"`
	Code         string    `json:"code"`
	Credits      int       `json:"credits"`
	Status       Status    `json:"status"`
	Version      int       `json:"version"`
}

func (e Changed) EventType() string      { return e.Type }
func (e Changed) AggregateID() uuid.UUID { return e.CourseID }

func changed(typ string, c Course) Changed {
	return Changed{Type: typ, CourseID: c.ID, DepartmentID: c.DepartmentID, Code: c.Code,
		Credits: c.Credits, Status: c.Status, Version: c.Version}
}
