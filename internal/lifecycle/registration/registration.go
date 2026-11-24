// Package registration is M07 Course registration (LLD M07 Course Registration): the semester's
// offerings (A-15), the registration window and its exceptions (A-17), and a student's
// registration and add/drop (S-10, S-11). Pure rules live in this file and offering.go.
package registration

import (
	"cmp"
	"slices"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

type Status string

const (
	StatusDraft      Status = "draft"
	StatusRegistered Status = "registered" // final on submit, no approval (BR-LIFE-005)
)

type LineKind string

const (
	LineRequired  LineKind = "required"   // a core course of the curriculum version (BR-FND-009)
	LineCarryOver LineKind = "carry_over" // failed earlier, not yet validated (BR-LIFE-003)
	LineElective  LineKind = "elective"
)

// Line is one offering on a registration. Required courses and carry-overs are locked: the
// student can switch their group but not remove them.
type Line struct {
	OfferingID uuid.UUID
	CourseID   uuid.UUID
	Credits    int
	Kind       LineKind
	Locked     bool
}

// CreditRange is the programme's semester limits, raised by an approved over-credit request.
type CreditRange struct{ Min, Max int }

type Registration struct {
	ID           uuid.UUID
	StudentID    uuid.UUID
	SemesterID   uuid.UUID
	ProgrammeID  uuid.UUID
	DepartmentID uuid.UUID
	FacultyID    uuid.UUID
	Level        int
	Status       Status
	Lines        []Line
	Credits      CreditRange
	Reference    string
	RegisteredAt *time.Time
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Catalogue is what this student may take this semester: the approved offerings of the courses
// in their curriculum version for their level and semester, and how each course counts.
type Catalogue struct {
	Offerings map[uuid.UUID]Offering
	Kinds     map[uuid.UUID]LineKind // course id → required or elective
}

// ForCourse lists the approved offerings of one course, by group.
func (c Catalogue) ForCourse(course uuid.UUID) []Offering {
	var out []Offering
	for _, o := range c.Offerings {
		if o.CourseID == course {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b Offering) int { return cmp.Compare(a.Group, b.Group) })
	return out
}

// Prefill adds the required courses that have an approved offering and aren't on the draft yet,
// each on its first group with a seat left. It runs when the draft opens and each time it is
// read, so a course approved after the draft opened still appears. Carry-overs need published
// results (M15), which don't exist yet. TODO(M15): carry-overs and prerequisites.
func (r *Registration) Prefill(cat Catalogue, now time.Time) bool {
	if r.Status != StatusDraft {
		return false
	}
	changed := false
	for course, kind := range cat.Kinds {
		if kind != LineRequired || r.lineFor(course) >= 0 {
			continue
		}
		for _, o := range cat.ForCourse(course) {
			if left := o.SeatsLeft(); left != nil && *left == 0 {
				continue
			}
			if r.clash(o, uuid.Nil, cat) != nil {
				continue
			}
			r.Lines = append(r.Lines, Line{OfferingID: o.ID, CourseID: course, Credits: o.Credits, Kind: LineRequired, Locked: true})
			changed = true
			break
		}
	}
	if changed {
		r.sortLines()
		r.UpdatedAt = now
	}
	return changed
}

// Add puts an offering on the draft. Another group of a course already on it replaces that
// group (a locked course stays locked).
func (r *Registration) Add(o Offering, cat Catalogue, now time.Time) error {
	if r.Status != StatusDraft {
		return ErrUseAddDrop
	}
	next, _, err := r.apply([]uuid.UUID{o.ID}, nil, cat)
	if err != nil {
		return err
	}
	r.Lines, r.UpdatedAt = next, now
	return nil
}

// Remove takes an elective off the draft.
func (r *Registration) Remove(offeringID uuid.UUID, cat Catalogue, now time.Time) error {
	if r.Status != StatusDraft {
		return ErrUseAddDrop
	}
	next, _, err := r.apply(nil, []uuid.UUID{offeringID}, cat)
	if err != nil {
		return err
	}
	r.Lines, r.UpdatedAt = next, now
	return nil
}

// Submit re-checks the whole set (offerings may have been withdrawn, a course may clash after a
// change of slots) and the credit range, then the registration is final.
func (r *Registration) Submit(cat Catalogue, reference string, now time.Time) error {
	if r.Status != StatusDraft {
		return ErrAlreadyRegistered
	}
	if err := r.check(r.Lines, cat); err != nil {
		return err
	}
	r.Status, r.Reference, r.RegisteredAt, r.UpdatedAt = StatusRegistered, reference, &now, now
	return nil
}

// Change is an add/drop change set, after it was applied.
type Change struct {
	Added, Dropped []uuid.UUID // offering ids
	CreditsAfter   int
}

// AddDrop changes a registered set during the add/drop window (S-11). The resulting set must
// pass every check, so a drop that leaves too few credits is refused with the add that would
// fix it allowed in the same change.
func (r *Registration) AddDrop(add, drop []uuid.UUID, cat Catalogue, now time.Time) (Change, error) {
	if r.Status != StatusRegistered {
		return Change{}, ErrNotRegistered
	}
	if len(add) == 0 && len(drop) == 0 {
		return Change{}, invalid("changes", "add or drop at least one course")
	}
	next, ch, err := r.apply(add, drop, cat)
	if err != nil {
		return Change{}, err
	}
	if err := r.check(next, cat); err != nil {
		return Change{}, err
	}
	r.Lines, r.UpdatedAt = next, now
	ch.CreditsAfter = r.Total()
	return ch, nil
}

// apply builds the set after dropping and adding offerings, checking each step: a dropped line
// must be on the set and unlocked (unless its course comes back in another group), an added
// offering must be open to this student, with no clash.
func (r *Registration) apply(add, drop []uuid.UUID, cat Catalogue) ([]Line, Change, error) {
	lines := slices.Clone(r.Lines)
	ch := Change{Added: []uuid.UUID{}, Dropped: []uuid.UUID{}}
	switched := map[uuid.UUID]bool{} // courses whose group changes
	for _, id := range add {
		if o, ok := cat.Offerings[id]; ok {
			switched[o.CourseID] = true
		}
	}
	for _, id := range drop {
		i := slices.IndexFunc(lines, func(l Line) bool { return l.OfferingID == id })
		if i < 0 {
			return nil, Change{}, ErrLineNotFound
		}
		if lines[i].Locked && !switched[lines[i].CourseID] {
			return nil, Change{}, apperr.Invalid("registration.line_locked", map[string]any{"course": r.code(lines[i], cat)})
		}
		ch.Dropped = append(ch.Dropped, id)
		lines = slices.Delete(lines, i, i+1)
	}
	for _, id := range add {
		o, ok := cat.Offerings[id]
		if !ok {
			return nil, Change{}, ErrOfferingNotOpen
		}
		if left := o.SeatsLeft(); left != nil && *left == 0 {
			return nil, Change{}, OfferingFull(o)
		}
		kind := cat.Kinds[o.CourseID]
		locked := kind == LineRequired || kind == LineCarryOver
		if i := slices.IndexFunc(lines, func(l Line) bool { return l.CourseID == o.CourseID }); i >= 0 {
			if lines[i].OfferingID == o.ID {
				return nil, Change{}, apperr.Invalid("registration.course_already_added", map[string]any{"course": o.CourseCode})
			}
			// another group of the same course: a switch, which keeps the line's kind
			if r.Status == StatusRegistered && !slices.Contains(ch.Dropped, lines[i].OfferingID) {
				return nil, Change{}, apperr.Invalid("registration.course_already_added", map[string]any{"course": o.CourseCode})
			}
			kind, locked = lines[i].Kind, lines[i].Locked
			if r.Status == StatusDraft {
				ch.Dropped = append(ch.Dropped, lines[i].OfferingID)
			}
			lines = slices.Delete(lines, i, i+1)
		}
		if c := clashIn(lines, o, cat); c != nil {
			return nil, Change{}, c
		}
		lines = append(lines, Line{OfferingID: o.ID, CourseID: o.CourseID, Credits: o.Credits, Kind: kind, Locked: locked})
		ch.Added = append(ch.Added, o.ID)
	}
	sortLines(lines)
	return lines, ch, nil
}

// check is the whole-set rule: every offering still open, no course twice, no clash, credits in
// range (BR-LIFE-004, BR-LIFE-005).
func (r *Registration) check(lines []Line, cat Catalogue) error {
	seen := map[uuid.UUID]bool{}
	for i, l := range lines {
		o, ok := cat.Offerings[l.OfferingID]
		if !ok {
			return apperr.Invalid("registration.offering_not_open", map[string]any{"course": r.code(l, cat)})
		}
		if seen[l.CourseID] {
			return apperr.Invalid("registration.course_already_added", map[string]any{"course": o.CourseCode})
		}
		seen[l.CourseID] = true
		if c := clashIn(lines[:i], o, cat); c != nil {
			return c
		}
	}
	total := 0
	for _, l := range lines {
		total += l.Credits
	}
	if total < r.Credits.Min || total > r.Credits.Max {
		return apperr.Invalid("registration.credits_out_of_range", map[string]any{"total": total, "min": r.Credits.Min, "max": r.Credits.Max})
	}
	return nil
}

// clash: the first line of lines whose offering's slots overlap o's.
func clashIn(lines []Line, o Offering, cat Catalogue) error {
	for _, l := range lines {
		other, ok := cat.Offerings[l.OfferingID]
		if !ok {
			continue
		}
		for _, s := range o.Slots {
			for _, t := range other.Slots {
				if s.overlaps(t) {
					return apperr.Invalid("registration.clash", map[string]any{"course": o.CourseCode, "with": other.CourseCode,
						"day": t.Day, "start": FormatClock(t.Start)})
				}
			}
		}
	}
	return nil
}

func (r *Registration) clash(o Offering, except uuid.UUID, cat Catalogue) error {
	lines := slices.DeleteFunc(slices.Clone(r.Lines), func(l Line) bool { return l.OfferingID == except })
	return clashIn(lines, o, cat)
}

// Total is the registration's credits.
func (r *Registration) Total() int {
	n := 0
	for _, l := range r.Lines {
		n += l.Credits
	}
	return n
}

// OfferingIDs lists the offerings on the registration.
func (r *Registration) OfferingIDs() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(r.Lines))
	for _, l := range r.Lines {
		out = append(out, l.OfferingID)
	}
	return out
}

func (r *Registration) lineFor(course uuid.UUID) int {
	return slices.IndexFunc(r.Lines, func(l Line) bool { return l.CourseID == course })
}

func (r *Registration) code(l Line, cat Catalogue) string {
	if o, ok := cat.Offerings[l.OfferingID]; ok {
		return o.CourseCode
	}
	return l.CourseID.String()
}

func (r *Registration) sortLines() { sortLines(r.Lines) }

func sortLines(lines []Line) {
	slices.SortFunc(lines, func(a, b Line) int { return compareIDs(a.OfferingID, b.OfferingID) })
}

func (r Registration) AuditView() any {
	return map[string]any{"id": r.ID, "studentId": r.StudentID, "semesterId": r.SemesterID, "status": r.Status,
		"offerings": r.OfferingIDs(), "credits": r.Total(), "creditMax": r.Credits.Max, "reference": r.Reference, "version": r.Version}
}

// LevelYear is a curriculum level (1, 2 …) from a student's level (100, 200 …).
func LevelYear(level int) int { return max(level/100, 1) }

// CurriculumSemester maps a calendar semester number to the curriculum's semester (1 or 2).
func CurriculumSemester(number int) int { return (number-1)%2 + 1 }
