package registration

import (
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Offering is one group of a course in a semester (A-15): who teaches it, when, and for how
// many students. The course's department drafts it, the Dean approves it, and only approved
// offerings can be registered (BR-LIFE-005).
type Offering struct {
	ID            uuid.UUID
	SemesterID    uuid.UUID
	CourseID      uuid.UUID
	DepartmentID  uuid.UUID
	Group         string
	CourseCode    string
	TitleEN       string
	TitleFR       string
	Credits       int
	Capacity      *int // nil: no limit
	SeatsTaken    int
	Lecturers     []uuid.UUID // staff, by person id
	Slots         []Slot
	Status        OfferingStatus
	ReturnComment string
	SubmittedBy   *uuid.UUID
	SubmittedAt   *time.Time
	DecidedBy     *uuid.UUID
	DecidedAt     *time.Time
	Version       int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type OfferingStatus string

const (
	OfferingDraft     OfferingStatus = "draft"
	OfferingSubmitted OfferingStatus = "submitted" // with the Dean
	OfferingApproved  OfferingStatus = "approved"  // published: students can register
	OfferingReturned  OfferingStatus = "returned"  // sent back with a comment; editable again
	OfferingWithdrawn OfferingStatus = "withdrawn"
)

// Slot is a weekly class time. Minutes count from midnight. Timetabling (M09, A-16) will own
// these; until then the department enters them so registration can check clashes.
type Slot struct {
	Day   int // 1 = Monday … 7 = Sunday
	Start int
	End   int
}

func (s Slot) overlaps(o Slot) bool { return s.Day == o.Day && s.Start < o.End && o.Start < s.End }

// FormatClock writes minutes from midnight as "HH:MM".
func FormatClock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// ParseClock reads "HH:MM" into minutes from midnight.
func ParseClock(v string) (int, error) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		return 0, invalid("slots", "times are HH:MM")
	}
	return t.Hour()*60 + t.Minute(), nil
}

// CourseInfo is what an offering copies from the course bank.
type CourseInfo struct {
	ID               uuid.UUID
	DepartmentID     uuid.UUID
	Code             string
	TitleEN, TitleFR string
	Credits          int
	Active           bool
}

// OfferingInput is what the HOD types.
type OfferingInput struct {
	Group     string
	Capacity  *int
	Lecturers []uuid.UUID
	Slots     []Slot
}

var groupPattern = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)

const maxLecturers, maxSlots = 10, 14

// NewOffering drafts an offering of an active course.
func NewOffering(id, semesterID uuid.UUID, c CourseInfo, in OfferingInput, now time.Time) (Offering, error) {
	if !c.Active {
		return Offering{}, ErrCourseNotActive
	}
	if !groupPattern.MatchString(in.Group) {
		return Offering{}, invalid("group", "1 to 8 capital letters or digits")
	}
	o := Offering{ID: id, SemesterID: semesterID, CourseID: c.ID, DepartmentID: c.DepartmentID, Group: in.Group,
		CourseCode: c.Code, TitleEN: c.TitleEN, TitleFR: c.TitleFR, Credits: c.Credits, Status: OfferingDraft,
		Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := o.setPlan(in); err != nil {
		return Offering{}, err
	}
	return o, nil
}

func (o *Offering) setPlan(in OfferingInput) error {
	if in.Capacity != nil && (*in.Capacity < 1 || *in.Capacity > 5000) {
		return invalid("capacity", "1 to 5000, or empty for no limit")
	}
	if len(in.Lecturers) > maxLecturers {
		return invalid("lecturers", fmt.Sprintf("at most %d", maxLecturers))
	}
	if len(in.Slots) > maxSlots {
		return invalid("slots", fmt.Sprintf("at most %d", maxSlots))
	}
	for i, s := range in.Slots {
		if s.Day < 1 || s.Day > 7 || s.Start < 0 || s.End > 24*60 || s.End <= s.Start {
			return invalid("slots", "a day from 1 to 7 and a start before the end")
		}
		for _, t := range in.Slots[:i] {
			if s.overlaps(t) {
				return invalid("slots", "two slots of one offering overlap")
			}
		}
	}
	lecturers := slices.Clone(in.Lecturers)
	slices.SortFunc(lecturers, func(a, b uuid.UUID) int { return compareIDs(a, b) })
	lecturers = slices.Compact(lecturers)
	slots := slices.Clone(in.Slots)
	slices.SortFunc(slots, func(a, b Slot) int { return a.Day*10000 + a.Start - (b.Day*10000 + b.Start) })
	o.Capacity, o.Lecturers, o.Slots = in.Capacity, lecturers, slots
	return nil
}

// Edit changes the plan. A draft or returned offering takes any change. Once approved, students
// may be registered on it: only the lecturers and the capacity can change (never below the seats
// taken), and anything else is a new offering (A-15: later changes go back to the Dean).
func (o *Offering) Edit(in OfferingInput, now time.Time) error {
	switch o.Status {
	case OfferingDraft, OfferingReturned:
		if in.Group != o.Group {
			if !groupPattern.MatchString(in.Group) {
				return invalid("group", "1 to 8 capital letters or digits")
			}
			o.Group = in.Group
		}
	case OfferingApproved:
		if in.Group != o.Group || !slices.Equal(in.Slots, o.Slots) {
			return ErrOfferingPublished
		}
		if in.Capacity != nil && *in.Capacity < o.SeatsTaken {
			return apperr.Invalid("offering.capacity_below_taken", map[string]any{"taken": o.SeatsTaken})
		}
	default:
		return wrongOfferingStatus(o.Status)
	}
	if err := o.setPlan(in); err != nil {
		return err
	}
	o.UpdatedAt = now
	return nil
}

// Submit sends a draft or returned offering to the Dean. Every offering needs a lecturer
// (A-15: "13 of 14 ready").
func (o *Offering) Submit(by uuid.UUID, now time.Time) error {
	if o.Status != OfferingDraft && o.Status != OfferingReturned {
		return wrongOfferingStatus(o.Status)
	}
	if len(o.Lecturers) == 0 {
		return apperr.Invalid("offering.no_lecturer", map[string]any{"course": o.CourseCode, "group": o.Group})
	}
	o.Status, o.SubmittedBy, o.SubmittedAt, o.ReturnComment, o.UpdatedAt = OfferingSubmitted, &by, &now, "", now
	return nil
}

// Decide is the Dean's answer: approve publishes it, return sends it back with a comment.
func (o *Offering) Decide(approve bool, by uuid.UUID, comment string, now time.Time) error {
	if o.Status != OfferingSubmitted {
		return wrongOfferingStatus(o.Status)
	}
	if approve {
		o.Status = OfferingApproved
	} else {
		if comment == "" {
			return invalid("comment", "required when returning")
		}
		o.Status, o.ReturnComment = OfferingReturned, comment
	}
	o.DecidedBy, o.DecidedAt, o.UpdatedAt = &by, &now, now
	return nil
}

// Withdraw takes an approved offering out of registration. Students already registered on it
// keep it, so it is refused until they have dropped it.
func (o *Offering) Withdraw(now time.Time) error {
	if o.Status != OfferingApproved {
		return wrongOfferingStatus(o.Status)
	}
	if o.SeatsTaken > 0 {
		return apperr.Conflict("offering.has_students")
	}
	o.Status, o.UpdatedAt = OfferingWithdrawn, now
	return nil
}

// Deletable: drafts and returned offerings go away for good; nobody could register on them.
func (o Offering) Deletable() bool { return o.Status == OfferingDraft || o.Status == OfferingReturned }

// SeatsLeft is nil when there's no limit.
func (o Offering) SeatsLeft() *int {
	if o.Capacity == nil {
		return nil
	}
	n := max(*o.Capacity-o.SeatsTaken, 0)
	return &n
}

// Title is the course title in a locale.
func (o Offering) Title(locale string) string {
	if locale == "fr" {
		return o.TitleFR
	}
	return o.TitleEN
}

func (o Offering) AuditView() any {
	return map[string]any{"id": o.ID, "semesterId": o.SemesterID, "course": o.CourseCode, "group": o.Group,
		"capacity": o.Capacity, "lecturers": o.Lecturers, "slots": o.Slots, "status": o.Status, "version": o.Version}
}

func compareIDs(a, b uuid.UUID) int {
	for i := range a {
		if a[i] != b[i] {
			return int(a[i]) - int(b[i])
		}
	}
	return 0
}
