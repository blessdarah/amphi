// Package setup is the set-up wizard's own state (A-01, Paper P0-01): how far the first
// administrator got, the academic year the school is being set up for, and who is editing.
// What the steps set (profile, campuses, modules) belongs to those packages; this one only
// remembers the journey. Pure rules live in this file.
package setup

import (
	"regexp"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Steps of the wizard, in order. Finished is past the last step.
const (
	StepWelcome  = 1
	StepIdentity = 2
	StepCampuses = 3
	StepIDs      = 4
	StepModules  = 5
	StepReview   = 6
	Finished     = 7
)

// EditLock is how long one person holds the wizard without saving.
const EditLock = 15 * time.Minute

// Progress is the wizard's state. A zero Progress (Version 0) means it hasn't started.
type Progress struct {
	Reached       int    // the furthest step opened; every step before it was saved
	FirstYear     string // e.g. 2026/2027, chosen in step 4
	EditorID      *uuid.UUID
	EditorName    string
	EditorUntil   *time.Time
	FinishedAt    *time.Time
	Version       int
	UpdatedAt     *time.Time
	UpdatedBy     *uuid.UUID
	UpdatedByName string
}

// Started is true once anything was saved.
func (p Progress) Started() bool { return p.Version > 0 }

// Done is true when step has been saved (or set-up finished).
func (p Progress) Done(step int) bool { return step < p.Reached }

var (
	ErrStaleVersion = apperr.Conflict(apperr.CodeConflict)
	ErrFinished     = apperr.Conflict("setup.finished")
	yearPattern     = regexp.MustCompile(`^([0-9]{4})/([0-9]{4})$`)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"setup.locked", "setup.finished", "setup.invalid_year"}

// Locked: someone else has the wizard open.
func Locked(name string, until time.Time) error {
	return &apperr.Error{Code: "setup.locked", Status: 409, Params: map[string]any{"editor": name, "until": until}}
}

// Claim gives user the edit lock for EditLock, or says who has it. Holding it already, or an
// expired lock, is fine. A finished wizard is still open for review but can't be claimed.
func (p Progress) Claim(user uuid.UUID, now time.Time) (Progress, error) {
	if p.FinishedAt != nil {
		return p, ErrFinished
	}
	if p.EditorID != nil && *p.EditorID != user && p.EditorUntil != nil && now.Before(*p.EditorUntil) {
		return p, Locked(p.EditorName, *p.EditorUntil)
	}
	n := p
	until := now.Add(EditLock)
	n.EditorID, n.EditorUntil = &user, &until
	if n.Reached == 0 {
		n.Reached = StepWelcome
	}
	return n, nil
}

// Saved records that step was saved by user: the wizard has reached the next one.
func (p Progress) Saved(user uuid.UUID, step int, now time.Time) (Progress, error) {
	n, err := p.Claim(user, now)
	if err != nil {
		return p, err
	}
	if step+1 > n.Reached {
		n.Reached = step + 1
	}
	return n, nil
}

// SetFirstYear sets the academic year the school starts on: "2026/2027", consecutive years.
func (p Progress) SetFirstYear(y string) (Progress, error) {
	m := yearPattern.FindStringSubmatch(y)
	if m == nil || atoi(m[2]) != atoi(m[1])+1 {
		return p, apperr.Invalid("setup.invalid_year", map[string]any{"year": y})
	}
	p.FirstYear = y
	return p, nil
}

// Finish closes the wizard; the lock goes.
func (p Progress) Finish(now time.Time) Progress {
	p.Reached, p.FinishedAt, p.EditorID, p.EditorUntil = Finished, &now, nil, nil
	return p
}

// Release gives the lock back (Save and exit).
func (p Progress) Release(user uuid.UUID) Progress {
	if p.EditorID != nil && *p.EditorID == user {
		p.EditorID, p.EditorUntil = nil, nil
	}
	return p
}

// YearChoices are the academic years offered in step 4: the one running now and the next,
// for a year starting in September.
func YearChoices(today time.Time) []string {
	y := today.Year()
	if today.Month() < time.September {
		y--
	}
	return []string{year(y), year(y + 1)}
}

func year(y int) string { return itoa(y) + "/" + itoa(y+1) }

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
