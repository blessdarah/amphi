package registration

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"unisys/internal/gate"
	"unisys/internal/platform/apperr"
)

// Period is a window's dates as one faculty sees it (a Dean's override replaces the
// institution's window, BR-FND-005). Civil dates, inclusive.
type Period struct{ StartsOn, EndsOn time.Time }

func (p *Period) openOn(day time.Time) bool {
	return p != nil && !day.Before(p.StartsOn) && !day.After(p.EndsOn)
}

// Semester is a semester of the current year with its registration and add/drop windows.
type Semester struct {
	ID           uuid.UUID
	YearID       uuid.UUID
	YearCode     string // "2026/27"
	Number       int
	NameEN       string
	NameFR       string
	StartsOn     time.Time
	EndsOn       time.Time
	Registration *Period
	AddDrop      *Period
}

// Name is the semester name in a locale.
func (s Semester) Name(locale string) string {
	if locale == "fr" {
		return s.NameFR
	}
	return s.NameEN
}

// Phase is where a semester's registration stands on a day.
type Phase string

const (
	PhaseNotYet       Phase = "not_yet"      // the registration window hasn't opened
	PhaseRegistration Phase = "registration" // the registration window is open
	PhaseBetween      Phase = "between"      // registration closed, add/drop not yet open
	PhaseAddDrop      Phase = "add_drop"     // the add/drop window is open
	PhaseClosed       Phase = "closed"       // both windows are over
)

// PhaseOn: the registration window comes first, then add/drop.
func (s Semester) PhaseOn(day time.Time) Phase {
	switch {
	case s.Registration.openOn(day):
		return PhaseRegistration
	case s.AddDrop.openOn(day):
		return PhaseAddDrop
	case s.Registration != nil && day.Before(s.Registration.StartsOn):
		return PhaseNotYet
	case s.AddDrop != nil && day.Before(s.AddDrop.StartsOn):
		return PhaseBetween
	}
	return PhaseClosed
}

// PickSemester is the semester a student registers for today: one whose registration or
// add/drop window is open; otherwise the next one to open; otherwise the latest that has
// opened. A semester with no registration window at all is never picked.
func PickSemester(sems []Semester, day time.Time) (Semester, bool) {
	list := slices.DeleteFunc(slices.Clone(sems), func(s Semester) bool { return s.Registration == nil })
	if len(list) == 0 {
		return Semester{}, false
	}
	slices.SortFunc(list, func(a, b Semester) int { return a.Registration.StartsOn.Compare(b.Registration.StartsOn) })
	for _, s := range list {
		if p := s.PhaseOn(day); p == PhaseRegistration || p == PhaseAddDrop {
			return s, true
		}
	}
	for _, s := range list {
		if day.Before(s.Registration.StartsOn) {
			return s, true
		}
	}
	return list[len(list)-1], true
}

// windowGate answers window.closed for registration.submit (the registration window, or an
// approved late registration) and adddrop.change (the add/drop window).
type windowGate struct {
	calendar Calendar
	students Students
	store    Store
}

// NewWindowGate is the window.closed gate provider (ADR-008); it goes first in both lists.
func NewWindowGate(c Calendar, s Students, st Store) gate.Provider { return windowGate{c, s, st} }

func (windowGate) Code() gate.Code { return gate.WindowClosed }

func (g windowGate) Check(ctx context.Context, studentID uuid.UUID, a gate.StudentAction) (*apperr.Gate, error) {
	st, err := g.students.Basic(ctx, studentID)
	if err != nil {
		return nil, err
	}
	sems, err := g.calendar.Semesters(ctx, st.FacultyID)
	if err != nil {
		return nil, err
	}
	today := g.calendar.Today(ctx)
	sem, ok := PickSemester(sems, today)
	if !ok {
		return closedGate(nil), nil
	}
	switch a {
	case gate.AddDropChange:
		if sem.AddDrop.openOn(today) {
			return nil, nil
		}
		if sem.AddDrop != nil && today.Before(sem.AddDrop.StartsOn) {
			return closedGate(&sem.AddDrop.StartsOn), nil
		}
		return closedGate(nil), nil
	default:
		if sem.Registration.openOn(today) {
			return nil, nil
		}
		late, err := g.store.LateUntil(ctx, studentID, sem.ID)
		if err != nil {
			return nil, err
		}
		if late != nil && !today.After(*late) {
			return nil, nil
		}
		if today.Before(sem.Registration.StartsOn) {
			return closedGate(&sem.Registration.StartsOn), nil
		}
		out := closedGate(nil)
		out.Clear = &apperr.ClearAction{Type: "request_late_registration"}
		return out, nil
	}
}

func closedGate(opens *time.Time) *apperr.Gate {
	return &apperr.Gate{Code: string(gate.WindowClosed), Reason: "gate." + string(gate.WindowClosed), OpensAt: opens}
}
