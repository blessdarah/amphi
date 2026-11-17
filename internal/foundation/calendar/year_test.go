package calendar

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

func dt(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
func ptr[T any](v T) *T                       { return &v }

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}

// draft is 2026/27 with one semester and an institution CA-entry window from 2 to 30 November.
func draft(t *testing.T) (Year, uuid.UUID, uuid.UUID) {
	t.Helper()
	y, err := NewYear(uuid.New(), "2026/27", dt(2026, 9, 1), dt(2027, 7, 31), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s, err := y.AddSemester(uuid.New(), SemesterInput{Number: 1, NameEN: "S1", NameFR: "S1", StartsOn: dt(2026, 9, 1), EndsOn: dt(2027, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	w, err := y.AddWindow(uuid.New(), WindowInput{SemesterID: s.ID, Type: WindowCAEntry, StartsOn: dt(2026, 11, 2), EndsOn: dt(2026, 11, 30)})
	if err != nil {
		t.Fatal(err)
	}
	return y, s.ID, w.ID
}

func TestNewYearRules(t *testing.T) {
	for _, c := range []struct {
		code       string
		start, end time.Time
		ok         bool
	}{
		{"2026/27", dt(2026, 9, 1), dt(2027, 7, 31), true},
		{"2099/00", dt(2099, 9, 1), dt(2100, 7, 31), true}, // the century rolls over
		{"2026/28", dt(2026, 9, 1), dt(2027, 7, 31), false},
		{"26/27", dt(2026, 9, 1), dt(2027, 7, 31), false},
		{"2026/27", dt(2026, 9, 1), dt(2026, 9, 1), false}, // ends after it starts
		{"2026/27", dt(2026, 9, 1), dt(2028, 6, 1), false}, // at most 18 months
	} {
		if _, err := NewYear(uuid.New(), c.code, c.start, c.end, time.Now()); (err == nil) != c.ok {
			t.Errorf("%s %v–%v: %v", c.code, day(c.start), day(c.end), err)
		}
	}
}

func TestSemestersFitAndDontOverlap(t *testing.T) {
	y, _, _ := draft(t)
	add := func(n int, from, to time.Time) error {
		_, err := y.AddSemester(uuid.New(), SemesterInput{Number: n, NameEN: "S", NameFR: "S", StartsOn: from, EndsOn: to})
		return err
	}
	if got := code(add(2, dt(2027, 1, 31), dt(2027, 7, 31))); got != "calendar.overlap" {
		t.Errorf("sharing a day: %q", got)
	}
	if got := code(add(1, dt(2027, 2, 1), dt(2027, 7, 31))); got != "calendar.overlap" {
		t.Errorf("same number: %q", got)
	}
	if got := code(add(2, dt(2027, 2, 1), dt(2027, 8, 1))); got != "calendar.outside" {
		t.Errorf("past the year: %q", got)
	}
	if err := add(2, dt(2027, 2, 1), dt(2027, 7, 31)); err != nil {
		t.Errorf("semester 2: %v", err)
	}
}

func TestWindowsFitTheirSemesterOncePerTypeAndFaculty(t *testing.T) {
	y, s, _ := draft(t)
	fac := uuid.New()
	add := func(f *uuid.UUID, from, to time.Time) error {
		_, err := y.AddWindow(uuid.New(), WindowInput{SemesterID: s, Type: WindowCAEntry, FacultyID: f, StartsOn: from, EndsOn: to})
		return err
	}
	if got := code(add(nil, dt(2026, 11, 2), dt(2026, 11, 3))); got != "calendar.window_exists" {
		t.Errorf("second institution window: %q", got)
	}
	if err := add(&fac, dt(2026, 11, 2), dt(2026, 12, 7)); err != nil {
		t.Errorf("faculty override: %v", err)
	}
	if got := code(add(&fac, dt(2026, 11, 2), dt(2026, 12, 7))); got != "calendar.window_exists" {
		t.Errorf("second override: %q", got)
	}
	other := uuid.New()
	if got := code(add(&other, dt(2026, 11, 2), dt(2027, 2, 1))); got != "calendar.outside" {
		t.Errorf("past the semester: %q", got)
	}
}

func TestChangingAnOpenWindow(t *testing.T) {
	y, _, w := draft(t)
	if err := y.Publish(time.Now()); err != nil {
		t.Fatal(err)
	}
	today := dt(2026, 11, 17)
	change := func(start, end *time.Time, reason string) error {
		_, _, err := y.ChangeWindow(w, start, end, reason, today)
		return err
	}
	if got := code(change(nil, ptr(dt(2026, 12, 4)), " ")); got != "calendar.reason_required" {
		t.Errorf("no reason: %q", got)
	}
	if got := code(change(ptr(dt(2026, 11, 9)), nil, "late start")); got != "calendar.window_opened" {
		t.Errorf("move the start: %q", got)
	}
	if err := change(nil, ptr(dt(2026, 11, 16)), "close early"); err == nil {
		t.Error("end before today accepted")
	}
	v := y.Version
	if err := change(nil, ptr(dt(2026, 12, 4)), "network outage"); err != nil {
		t.Fatal(err)
	}
	got, _ := y.Window(w)
	if !got.EndsOn.Equal(dt(2026, 12, 4)) || got.OriginalEndsOn == nil || !got.OriginalEndsOn.Equal(dt(2026, 11, 30)) || y.Version != v+1 {
		t.Fatalf("extended: %+v (version %d)", got, y.Version)
	}
	// A second extension keeps the first original end.
	if err := change(nil, ptr(dt(2026, 12, 11)), "again"); err != nil {
		t.Fatal(err)
	}
	if got, _ := y.Window(w); !got.OriginalEndsOn.Equal(dt(2026, 11, 30)) {
		t.Fatalf("original end moved: %v", got.OriginalEndsOn)
	}
	if _, err := y.RemoveWindow(w, today); code(err) != "calendar.window_opened" {
		t.Errorf("remove an open window: %v", err)
	}
}

func TestWindowState(t *testing.T) {
	w := Window{StartsOn: dt(2026, 11, 2), EndsOn: dt(2026, 12, 4), OriginalEndsOn: ptr(dt(2026, 11, 30))}
	for day, want := range map[time.Time]WindowState{
		dt(2026, 11, 1): WindowScheduled, dt(2026, 11, 2): WindowOpen, dt(2026, 11, 30): WindowOpen,
		dt(2026, 12, 1): WindowExtended, dt(2026, 12, 4): WindowExtended, dt(2026, 12, 5): WindowClosed,
	} {
		if got := w.StateOn(day); got != want {
			t.Errorf("%s: %s, want %s", day.Format(time.DateOnly), got, want)
		}
	}
}

func TestYearLifecycle(t *testing.T) {
	y, err := NewYear(uuid.New(), "2026/27", dt(2026, 9, 1), dt(2027, 7, 31), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if code(y.Publish(time.Now())) != "calendar.no_semesters" {
		t.Error("published without semesters")
	}
	y, s, _ := draft(t)
	if err := y.Publish(time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := y.AddSemester(uuid.New(), SemesterInput{Number: 2, NameEN: "S", NameFR: "S", StartsOn: dt(2027, 2, 1), EndsOn: dt(2027, 7, 31)}); code(err) != "calendar.wrong_status" {
		t.Errorf("semester after publish: %v", err)
	}
	if err := y.RemoveSemester(s); code(err) != "calendar.wrong_status" {
		t.Errorf("remove semester after publish: %v", err)
	}
	if code(y.CanDelete()) != "calendar.wrong_status" {
		t.Error("published year deletable")
	}
	if code(y.Close(dt(2027, 7, 31), time.Now())) != "calendar.year_not_over" {
		t.Error("closed on its last day")
	}
	if err := y.Close(dt(2027, 8, 1), time.Now()); err != nil || y.Status != YearClosed {
		t.Fatalf("close: %v", err)
	}
	if _, err := y.AddWindow(uuid.New(), WindowInput{SemesterID: s, Type: WindowExamPeriod, StartsOn: dt(2027, 1, 4), EndsOn: dt(2027, 1, 22)}); code(err) != "calendar.wrong_status" {
		t.Errorf("window in a closed year: %v", err)
	}
}

func TestShiftBy(t *testing.T) {
	// Same day of the year: by years, so 31 July stays 31 July whatever the leap years between.
	mv := shiftBy(dt(2026, 9, 1), dt(2155, 9, 1))
	if got := mv(dt(2027, 7, 31)); !got.Equal(dt(2156, 7, 31)) {
		t.Errorf("by years: %v", got)
	}
	if got := shiftBy(dt(2027, 9, 1), dt(2028, 9, 1))(dt(2028, 2, 29)); !got.Equal(dt(2029, 2, 28)) {
		t.Errorf("29 Feb: %v", got)
	}
	// Another day: by days.
	if got := shiftBy(dt(2026, 9, 1), dt(2027, 9, 6))(dt(2027, 7, 31)); !got.Equal(dt(2028, 8, 4)) {
		t.Errorf("by days: %v", got)
	}
}

func TestCopyShiftsEveryDate(t *testing.T) {
	y, _, _ := draft(t)
	fac := uuid.New()
	if _, err := y.AddWindow(uuid.New(), WindowInput{SemesterID: y.Semesters[0].ID, Type: WindowCAEntry, FacultyID: &fac,
		StartsOn: dt(2026, 11, 2), EndsOn: dt(2026, 12, 7)}); err != nil {
		t.Fatal(err)
	}
	if _, err := y.AddClosure(uuid.New(), ClosureInput{Kind: ClosurePublicHoliday, NameEN: "N", NameFR: "N", StartsOn: dt(2027, 5, 20), EndsOn: dt(2027, 5, 20)}); err != nil {
		t.Fatal(err)
	}
	y.Status = YearClosed // the source's status doesn't matter
	for _, c := range []struct {
		code  string
		start time.Time
		days  int
	}{{"2027/28", dt(2027, 9, 6), 370}, {"2532/33", dt(2532, 9, 1), 0}} {
		n, err := y.Copy(uuid.New(), c.code, c.start, uuid.New, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", c.code, err)
		}
		shift := int(c.start.Sub(y.StartsOn).Hours() / 24)
		if c.days != 0 && shift != c.days {
			t.Fatalf("shift %d", shift)
		}
		if n.Status != YearDraft || n.Version != 1 || !n.StartsOn.Equal(c.start) || len(n.Windows) != 2 || len(n.Closures) != 1 {
			t.Fatalf("%s: %+v", c.code, n)
		}
		if n.Semesters[0].ID == y.Semesters[0].ID || n.Windows[0].SemesterID != n.Semesters[0].ID {
			t.Fatalf("%s: windows not moved to the new semesters", c.code)
		}
		if d := n.EndsOn.Sub(n.StartsOn); d != y.EndsOn.Sub(y.StartsOn) && c.days != 0 {
			t.Fatalf("%s: length changed", c.code)
		}
		if n.Windows[1].FacultyID == nil || *n.Windows[1].FacultyID != fac {
			t.Fatalf("%s: override lost", c.code)
		}
	}
}
