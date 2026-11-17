package calendar

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// The academic calendar (PRD Wave 0 §C, Admin Flows A-05, State Machines §1.3 and §2.1,
// BR-FND-004 to 006). A Year holds its semesters, their windows and the year's closures;
// every change goes through the Year so its rules can see the whole calendar. Dates are
// civil dates (midnight UTC) in the institution's time zone, inclusive at both ends.

type YearStatus string

const (
	YearDraft     YearStatus = "draft"     // being prepared; only calendar managers see it
	YearPublished YearStatus = "published" // visible to all; modules use it
	YearClosed    YearStatus = "closed"    // the year is over; read-only
)

type WindowType string

// Window types (PRD M01 §C) and the module that asks about each.
const (
	WindowCourseRegistration WindowType = "course_registration" // M07
	WindowAddDrop            WindowType = "add_drop"            // M07
	WindowLectures           WindowType = "lectures"            // M09, M10
	WindowCAEntry            WindowType = "ca_entry"            // M13
	WindowExamPeriod         WindowType = "exam_period"         // M14
	WindowMarksDeadline      WindowType = "marks_deadline"      // M13
	WindowDeliberations      WindowType = "deliberations"       // M15
	WindowResultsPublication WindowType = "results_publication" // M15
	WindowResitPeriod        WindowType = "resit_period"        // M14
	WindowHallApplication    WindowType = "hall_application"    // M20
)

var WindowTypes = []WindowType{WindowCourseRegistration, WindowAddDrop, WindowLectures, WindowCAEntry, WindowExamPeriod,
	WindowMarksDeadline, WindowDeliberations, WindowResultsPublication, WindowResitPeriod, WindowHallApplication}

type ClosureKind string

const (
	ClosurePublicHoliday ClosureKind = "public_holiday"
	ClosureClosure       ClosureKind = "closure" // e.g. a strike or a university closure
)

type Year struct {
	ID          uuid.UUID
	Code        string // "2026/27"
	StartsOn    time.Time
	EndsOn      time.Time
	Status      YearStatus
	Version     int // one version for the whole calendar
	PublishedAt *time.Time
	ClosedAt    *time.Time
	CreatedAt   time.Time
	Semesters   []Semester
	Windows     []Window
	Closures    []Closure
}

type Semester struct {
	ID               uuid.UUID
	Number           int
	NameEN, NameFR   string
	StartsOn, EndsOn time.Time
}

type Window struct {
	ID               uuid.UUID
	SemesterID       uuid.UUID
	Type             WindowType
	FacultyID        *uuid.UUID // nil: the institution's window; set: a Dean's override (BR-FND-005)
	StartsOn, EndsOn time.Time
	OriginalEndsOn   *time.Time // the end before it was first extended while open
}

type Closure struct {
	ID               uuid.UUID
	Kind             ClosureKind
	NameEN, NameFR   string
	StartsOn, EndsOn time.Time
}

// WindowState is computed from the dates (State Machines §1.3).
type WindowState string

const (
	WindowScheduled WindowState = "scheduled"
	WindowOpen      WindowState = "open"
	WindowExtended  WindowState = "extended" // open, past its original end
	WindowClosed    WindowState = "closed"
)

// StateOn is the window's state on a day.
func (w Window) StateOn(today time.Time) WindowState {
	switch {
	case today.Before(w.StartsOn):
		return WindowScheduled
	case today.After(w.EndsOn):
		return WindowClosed
	case w.OriginalEndsOn != nil && today.After(*w.OriginalEndsOn):
		return WindowExtended
	}
	return WindowOpen
}

// Opened: the window has started (it may be closed since).
func (w Window) Opened(today time.Time) bool { return !today.Before(w.StartsOn) }

// ---------- errors ----------

var (
	ErrYearNotFound     = apperr.NotFound("calendar.year_not_found")
	ErrCodeTaken        = apperr.Conflict("calendar.code_taken")
	ErrSemesterNotFound = apperr.NotFound("calendar.semester_not_found")
	ErrWindowNotFound   = apperr.NotFound("calendar.window_not_found")
	ErrClosureNotFound  = apperr.NotFound("calendar.closure_not_found")
	ErrStaleVersion     = apperr.Conflict(apperr.CodeConflict)
	ErrUnknownFaculty   = apperr.Invalid("calendar.unknown_faculty", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"calendar.no_current_year", "calendar.year_not_found", "calendar.code_taken",
	"calendar.semester_not_found", "calendar.window_not_found", "calendar.closure_not_found", "calendar.unknown_faculty",
	"calendar.wrong_status", "calendar.overlap", "calendar.outside", "calendar.window_exists", "calendar.window_opened",
	"calendar.reason_required", "calendar.year_not_over", "calendar.no_semesters"}

func wrongStatus(have YearStatus, need ...YearStatus) error {
	return &apperr.Error{Code: "calendar.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": need}}
}

func conflict(code string, params map[string]any) error {
	return &apperr.Error{Code: apperr.Code(code), Status: 409, Params: params}
}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// outside: a period that must sit inside another doesn't (BR-FND-004, 005).
func outside(what, container string) error {
	return &apperr.Error{Code: "calendar.outside", Status: 422, Params: map[string]any{"what": what, "mustBeInside": container}}
}

func day(t time.Time) string { return t.Format("2006-01-02") }

// ---------- years ----------

var codePattern = regexp.MustCompile(`^(\d{4})/(\d{2})$`)

// NewYear creates a draft year. The code is "YYYY/YY" with the second year following the first.
func NewYear(id uuid.UUID, code string, startsOn, endsOn time.Time, now time.Time) (Year, error) {
	y := Year{ID: id, Code: strings.TrimSpace(code), StartsOn: startsOn, EndsOn: endsOn, Status: YearDraft, Version: 1, CreatedAt: now}
	return y, y.checkHeader()
}

func (y Year) checkHeader() error {
	m := codePattern.FindStringSubmatch(y.Code)
	if m == nil {
		return invalid("code", "YYYY/YY, e.g. 2027/28")
	}
	first, _ := strconv.Atoi(m[1])
	second, _ := strconv.Atoi(m[2])
	if (first+1)%100 != second {
		return invalid("code", "the second year follows the first, e.g. 2027/28")
	}
	switch {
	case !y.EndsOn.After(y.StartsOn):
		return invalid("endsOn", "after startsOn")
	case y.EndsOn.Sub(y.StartsOn) > 550*24*time.Hour:
		return invalid("endsOn", "at most 18 months after startsOn")
	}
	return nil
}

// Copy makes next year's draft from this one (US-M01-11): same semesters, windows (Dean
// overrides included) and closures, every date shifted by the gap between the two start
// dates. Starting on the same day of the year (1 Sep → 1 Sep), the gap is whole years and each
// date keeps its day and month (A-05 "dates shifted by one year"), leap years or not. Otherwise
// it is the gap in days. Public holidays should be checked afterwards: they don't all move by
// a fixed gap.
func (y Year) Copy(id uuid.UUID, code string, startsOn time.Time, newID func() uuid.UUID, now time.Time) (Year, error) {
	mv := shiftBy(y.StartsOn, startsOn)
	c, err := NewYear(id, code, startsOn, mv(y.EndsOn), now)
	if err != nil {
		return Year{}, err
	}
	semIDs := map[uuid.UUID]uuid.UUID{}
	for _, s := range y.Semesters {
		n := s
		n.ID, n.StartsOn, n.EndsOn = newID(), mv(s.StartsOn), mv(s.EndsOn)
		semIDs[s.ID] = n.ID
		c.Semesters = append(c.Semesters, n)
	}
	for _, w := range y.Windows {
		n := w
		n.ID, n.SemesterID, n.StartsOn, n.EndsOn, n.OriginalEndsOn = newID(), semIDs[w.SemesterID], mv(w.StartsOn), mv(w.EndsOn), nil
		c.Windows = append(c.Windows, n)
	}
	for _, cl := range y.Closures {
		n := cl
		n.ID, n.StartsOn, n.EndsOn = newID(), mv(cl.StartsOn), mv(cl.EndsOn)
		c.Closures = append(c.Closures, n)
	}
	return c, nil
}

// EditHeader changes the code or dates of a draft year. Its semesters and closures must
// still fit inside.
func (y *Year) EditHeader(code *string, startsOn, endsOn *time.Time) error {
	if y.Status != YearDraft {
		return wrongStatus(y.Status, YearDraft)
	}
	next := *y
	if code != nil {
		next.Code = strings.TrimSpace(*code)
	}
	if startsOn != nil {
		next.StartsOn = *startsOn
	}
	if endsOn != nil {
		next.EndsOn = *endsOn
	}
	if err := next.checkHeader(); err != nil {
		return err
	}
	for _, s := range next.Semesters {
		if s.StartsOn.Before(next.StartsOn) || s.EndsOn.After(next.EndsOn) {
			return outside("semester "+strconv.Itoa(s.Number), "year")
		}
	}
	for _, c := range next.Closures {
		if c.StartsOn.Before(next.StartsOn) || c.EndsOn.After(next.EndsOn) {
			return outside("closure "+c.NameEN, "year")
		}
	}
	next.Version++
	*y = next
	return nil
}

// Publish makes a draft year visible to everyone; modules start using it (A-05).
func (y *Year) Publish(now time.Time) error {
	if y.Status != YearDraft {
		return wrongStatus(y.Status, YearDraft)
	}
	if len(y.Semesters) == 0 {
		return conflict("calendar.no_semesters", nil)
	}
	y.Status, y.PublishedAt, y.Version = YearPublished, &now, y.Version+1
	return nil
}

// Close ends a published year once its last day has passed; it becomes read-only.
func (y *Year) Close(today, now time.Time) error {
	if y.Status != YearPublished {
		return wrongStatus(y.Status, YearPublished)
	}
	if !today.After(y.EndsOn) {
		return conflict("calendar.year_not_over", map[string]any{"endsOn": day(y.EndsOn)})
	}
	y.Status, y.ClosedAt, y.Version = YearClosed, &now, y.Version+1
	return nil
}

// shiftBy moves dates by the gap from one start date to another: whole years when both fall on
// the same day and month, whole days otherwise (a Duration would overflow past ~292 years).
func shiftBy(from, to time.Time) func(time.Time) time.Time {
	if from.Month() == to.Month() && from.Day() == to.Day() {
		years := to.Year() - from.Year()
		return func(t time.Time) time.Time {
			n := t.AddDate(years, 0, 0)
			if t.Month() == time.February && t.Day() == 29 && n.Month() == time.March { // no 29 Feb that year
				n = n.AddDate(0, 0, -1)
			}
			return n
		}
	}
	days := int((to.Unix() - from.Unix()) / 86400)
	return func(t time.Time) time.Time { return t.AddDate(0, 0, days) }
}

// CanDelete: only a draft, which nothing uses yet.
func (y Year) CanDelete() error {
	if y.Status != YearDraft {
		return wrongStatus(y.Status, YearDraft)
	}
	return nil
}

// ---------- semesters (draft years only) ----------

// SemesterInput is what a calendar manager types for a semester.
type SemesterInput struct {
	Number           int
	NameEN, NameFR   string
	StartsOn, EndsOn time.Time
}

// AddSemester adds a semester inside the year that overlaps no other (BR-FND-004).
func (y *Year) AddSemester(id uuid.UUID, in SemesterInput) (Semester, error) {
	if y.Status != YearDraft {
		return Semester{}, wrongStatus(y.Status, YearDraft)
	}
	s := Semester{ID: id}
	if err := y.fitSemester(&s, in); err != nil {
		return Semester{}, err
	}
	y.Semesters = append(y.Semesters, s)
	slices.SortFunc(y.Semesters, func(a, b Semester) int { return a.Number - b.Number })
	y.Version++
	return s, nil
}

// UpdateSemester changes a semester of a draft year. Its windows must still fit inside.
func (y *Year) UpdateSemester(id uuid.UUID, in SemesterInput) (Semester, error) {
	if y.Status != YearDraft {
		return Semester{}, wrongStatus(y.Status, YearDraft)
	}
	i := slices.IndexFunc(y.Semesters, func(s Semester) bool { return s.ID == id })
	if i < 0 {
		return Semester{}, ErrSemesterNotFound
	}
	s := y.Semesters[i]
	if err := y.fitSemester(&s, in); err != nil {
		return Semester{}, err
	}
	for _, w := range y.Windows {
		if w.SemesterID == id && (w.StartsOn.Before(s.StartsOn) || w.EndsOn.After(s.EndsOn)) {
			return Semester{}, outside("window "+string(w.Type), "semester "+strconv.Itoa(s.Number))
		}
	}
	y.Semesters[i] = s
	y.Version++
	return s, nil
}

// RemoveSemester removes a semester of a draft year, with its windows.
func (y *Year) RemoveSemester(id uuid.UUID) error {
	if y.Status != YearDraft {
		return wrongStatus(y.Status, YearDraft)
	}
	i := slices.IndexFunc(y.Semesters, func(s Semester) bool { return s.ID == id })
	if i < 0 {
		return ErrSemesterNotFound
	}
	y.Semesters = slices.Delete(y.Semesters, i, i+1)
	y.Windows = slices.DeleteFunc(y.Windows, func(w Window) bool { return w.SemesterID == id })
	y.Version++
	return nil
}

func (y Year) fitSemester(s *Semester, in SemesterInput) error {
	s.Number, s.NameEN, s.NameFR = in.Number, strings.TrimSpace(in.NameEN), strings.TrimSpace(in.NameFR)
	s.StartsOn, s.EndsOn = in.StartsOn, in.EndsOn
	switch {
	case s.Number < 1 || s.Number > 6:
		return invalid("number", "between 1 and 6")
	case s.NameEN == "" || len(s.NameEN) > 100:
		return invalid("nameEn", "1-100 characters")
	case s.NameFR == "" || len(s.NameFR) > 100:
		return invalid("nameFr", "1-100 characters")
	case s.EndsOn.Before(s.StartsOn):
		return invalid("endsOn", "on or after startsOn")
	case s.StartsOn.Before(y.StartsOn) || s.EndsOn.After(y.EndsOn):
		return outside("semester "+strconv.Itoa(s.Number), "year")
	}
	for _, o := range y.Semesters {
		if o.ID == s.ID {
			continue
		}
		if o.Number == s.Number {
			return conflict("calendar.overlap", map[string]any{"number": s.Number, "with": "semester " + strconv.Itoa(o.Number)})
		}
		if !s.StartsOn.After(o.EndsOn) && !o.StartsOn.After(s.EndsOn) {
			return conflict("calendar.overlap", map[string]any{"with": "semester " + strconv.Itoa(o.Number),
				"from": day(o.StartsOn), "to": day(o.EndsOn)})
		}
	}
	return nil
}

// ---------- windows ----------

// WindowInput is what a calendar manager or Dean types for a window.
type WindowInput struct {
	SemesterID       uuid.UUID
	Type             WindowType
	FacultyID        *uuid.UUID
	StartsOn, EndsOn time.Time
}

// AddWindow adds a window inside its semester (BR-FND-005): the institution's, or a Dean's
// override for one faculty. One of each per type and semester. Not in a closed year.
func (y *Year) AddWindow(id uuid.UUID, in WindowInput) (Window, error) {
	if y.Status == YearClosed {
		return Window{}, wrongStatus(y.Status, YearDraft, YearPublished)
	}
	if !slices.Contains(WindowTypes, in.Type) {
		return Window{}, invalid("type", "a window type")
	}
	s, ok := y.semester(in.SemesterID)
	if !ok {
		return Window{}, ErrSemesterNotFound
	}
	w := Window{ID: id, SemesterID: in.SemesterID, Type: in.Type, FacultyID: in.FacultyID, StartsOn: in.StartsOn, EndsOn: in.EndsOn}
	if err := fits(w, s); err != nil {
		return Window{}, err
	}
	for _, o := range y.Windows {
		if o.SemesterID == w.SemesterID && o.Type == w.Type && sameFaculty(o.FacultyID, w.FacultyID) {
			return Window{}, conflict("calendar.window_exists", map[string]any{"type": w.Type, "windowId": o.ID})
		}
	}
	y.Windows = append(y.Windows, w)
	y.Version++
	return w, nil
}

// ChangeWindow moves a window's dates. Before it opens, freely (inside the semester). Once
// it has opened (BR-FND-006): its start is fixed, a reason is required, and the end can't be
// set before today; extending past the original end records that end. The caller audits the
// change with the reason and notifies the people affected.
func (y *Year) ChangeWindow(id uuid.UUID, startsOn, endsOn *time.Time, reason string, today time.Time) (before, after Window, err error) {
	if y.Status == YearClosed {
		return Window{}, Window{}, wrongStatus(y.Status, YearDraft, YearPublished)
	}
	i := slices.IndexFunc(y.Windows, func(w Window) bool { return w.ID == id })
	if i < 0 {
		return Window{}, Window{}, ErrWindowNotFound
	}
	before = y.Windows[i]
	after = before
	if startsOn != nil {
		after.StartsOn = *startsOn
	}
	if endsOn != nil {
		after.EndsOn = *endsOn
	}
	if y.Status == YearPublished && before.Opened(today) {
		switch {
		case !after.StartsOn.Equal(before.StartsOn):
			return Window{}, Window{}, conflict("calendar.window_opened", map[string]any{"opened": day(before.StartsOn)})
		case strings.TrimSpace(reason) == "":
			return Window{}, Window{}, conflict("calendar.reason_required", nil)
		case after.EndsOn.Before(today):
			return Window{}, Window{}, invalid("endsOn", "today or later for a window that has opened")
		}
		if after.EndsOn.After(before.EndsOn) && before.OriginalEndsOn == nil {
			orig := before.EndsOn
			after.OriginalEndsOn = &orig
		}
	}
	s, _ := y.semester(after.SemesterID)
	if err := fits(after, s); err != nil {
		return Window{}, Window{}, err
	}
	y.Windows[i] = after
	y.Version++
	return before, after, nil
}

// RemoveWindow removes a window that hasn't opened yet (any window of a draft year).
func (y *Year) RemoveWindow(id uuid.UUID, today time.Time) (Window, error) {
	if y.Status == YearClosed {
		return Window{}, wrongStatus(y.Status, YearDraft, YearPublished)
	}
	i := slices.IndexFunc(y.Windows, func(w Window) bool { return w.ID == id })
	if i < 0 {
		return Window{}, ErrWindowNotFound
	}
	w := y.Windows[i]
	if y.Status == YearPublished && w.Opened(today) {
		return Window{}, conflict("calendar.window_opened", map[string]any{"opened": day(w.StartsOn)})
	}
	y.Windows = slices.Delete(y.Windows, i, i+1)
	y.Version++
	return w, nil
}

// Window finds a window of the year.
func (y Year) Window(id uuid.UUID) (Window, bool) {
	i := slices.IndexFunc(y.Windows, func(w Window) bool { return w.ID == id })
	if i < 0 {
		return Window{}, false
	}
	return y.Windows[i], true
}

func (y Year) semester(id uuid.UUID) (Semester, bool) {
	i := slices.IndexFunc(y.Semesters, func(s Semester) bool { return s.ID == id })
	if i < 0 {
		return Semester{}, false
	}
	return y.Semesters[i], true
}

func fits(w Window, s Semester) error {
	switch {
	case w.EndsOn.Before(w.StartsOn):
		return invalid("endsOn", "on or after startsOn")
	case w.StartsOn.Before(s.StartsOn) || w.EndsOn.After(s.EndsOn):
		return outside("window "+string(w.Type), fmt.Sprintf("semester %d (%s to %s)", s.Number, day(s.StartsOn), day(s.EndsOn)))
	}
	return nil
}

func sameFaculty(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// ---------- closures ----------

// ClosureInput is a public holiday or closure.
type ClosureInput struct {
	Kind             ClosureKind
	NameEN, NameFR   string
	StartsOn, EndsOn time.Time
}

// AddClosure records a holiday or closure inside the year (US-M01-16). Not in a closed year.
func (y *Year) AddClosure(id uuid.UUID, in ClosureInput) (Closure, error) {
	if y.Status == YearClosed {
		return Closure{}, wrongStatus(y.Status, YearDraft, YearPublished)
	}
	c := Closure{ID: id, Kind: in.Kind, NameEN: strings.TrimSpace(in.NameEN), NameFR: strings.TrimSpace(in.NameFR),
		StartsOn: in.StartsOn, EndsOn: in.EndsOn}
	switch {
	case c.Kind != ClosurePublicHoliday && c.Kind != ClosureClosure:
		return Closure{}, invalid("kind", "public_holiday or closure")
	case c.NameEN == "" || c.NameFR == "" || len(c.NameEN) > 100 || len(c.NameFR) > 100:
		return Closure{}, invalid("nameEn", "1-100 characters in both languages")
	case c.EndsOn.Before(c.StartsOn):
		return Closure{}, invalid("endsOn", "on or after startsOn")
	case c.StartsOn.Before(y.StartsOn) || c.EndsOn.After(y.EndsOn):
		return Closure{}, outside("closure "+c.NameEN, "year")
	}
	y.Closures = append(y.Closures, c)
	y.Version++
	return c, nil
}

// RemoveClosure removes a holiday or closure. Not in a closed year.
func (y *Year) RemoveClosure(id uuid.UUID) error {
	if y.Status == YearClosed {
		return wrongStatus(y.Status, YearDraft, YearPublished)
	}
	i := slices.IndexFunc(y.Closures, func(c Closure) bool { return c.ID == id })
	if i < 0 {
		return ErrClosureNotFound
	}
	y.Closures = slices.Delete(y.Closures, i, i+1)
	y.Version++
	return nil
}

// ---------- events (outbox) ----------

const (
	EventYearCreated   = "foundation.AcademicYearCreated.v1"
	EventYearChanged   = "foundation.AcademicYearChanged.v1"
	EventYearPublished = "foundation.AcademicYearPublished.v1" // notify all active users (PRD acceptance)
	EventYearClosed    = "foundation.AcademicYearClosed.v1"
	EventWindowChanged = "foundation.CalendarWindowChanged.v1" // after opening: notify affected users (BR-FND-006)
)

var EventTypes = []string{EventYearCreated, EventYearChanged, EventYearPublished, EventYearClosed, EventWindowChanged}

// YearEvent is published for year-level changes.
type YearEvent struct {
	Type    string     `json:"-"`
	YearID  uuid.UUID  `json:"yearId"`
	Code    string     `json:"code"`
	Status  YearStatus `json:"status"`
	Version int        `json:"version"`
}

func (e YearEvent) EventType() string      { return e.Type }
func (e YearEvent) AggregateID() uuid.UUID { return e.YearID }

// WindowChangedEvent is published when a window that has opened changes (BR-FND-006). The
// aggregate is the year, so it shares the year's sequence.
type WindowChangedEvent struct {
	YearID      uuid.UUID  `json:"yearId"`
	WindowID    uuid.UUID  `json:"windowId"`
	Type        WindowType `json:"type"`
	FacultyID   *uuid.UUID `json:"facultyId,omitempty"`
	OldEndsOn   string     `json:"oldEndsOn"`
	NewEndsOn   string     `json:"newEndsOn"`
	Reason      string     `json:"reason"`
	YearVersion int        `json:"yearVersion"`
}

func (e WindowChangedEvent) EventType() string      { return EventWindowChanged }
func (e WindowChangedEvent) AggregateID() uuid.UUID { return e.YearID }
