package dash

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/i18n"
	"unisys/web"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func view(locale string) web.View {
	return web.NewView(httptestRequest(i18n.WithLocale(context.Background(), locale)), "web.home.title")
}

// the seeded 2026/27 calendar (cmd/devtool/seed.go), with the Faculty of Science's longer CA entry
var (
	science = uuid.New()
	s1, s2  = uuid.New(), uuid.New()
	year    = calendar.Year{Code: "2026/27", StartsOn: d(2026, 9, 1), EndsOn: d(2027, 8, 31), Status: calendar.YearPublished,
		Semesters: []calendar.Semester{{ID: s1, Number: 1, NameEN: "First semester", StartsOn: d(2026, 9, 1), EndsOn: d(2027, 1, 31)},
			{ID: s2, Number: 2, NameEN: "Second semester", StartsOn: d(2027, 2, 1), EndsOn: d(2027, 7, 31)}},
		Windows: []calendar.Window{
			{SemesterID: s1, Type: calendar.WindowCourseRegistration, StartsOn: d(2026, 9, 1), EndsOn: d(2026, 9, 30)},
			{SemesterID: s1, Type: calendar.WindowCAEntry, StartsOn: d(2026, 11, 2), EndsOn: d(2026, 11, 30)},
			{SemesterID: s1, Type: calendar.WindowCAEntry, FacultyID: &science, StartsOn: d(2026, 11, 2), EndsOn: d(2026, 12, 7)},
			{SemesterID: s1, Type: calendar.WindowExamPeriod, StartsOn: d(2027, 1, 4), EndsOn: d(2027, 1, 22)},
			{SemesterID: s1, Type: calendar.WindowMarksDeadline, StartsOn: d(2027, 1, 29), EndsOn: d(2027, 1, 29)},
		}}
)

func TestTermOn(t *testing.T) {
	tm := TermOn([]calendar.Year{{Status: calendar.YearDraft, StartsOn: d(2026, 9, 1), EndsOn: d(2027, 8, 31)}, year}, d(2026, 11, 19))
	if tm.Year == nil || tm.Year.Code != "2026/27" || tm.Semester == nil || tm.Semester.Number != 1 || tm.Week != 12 {
		t.Fatalf("%+v", tm)
	}
	if tm := TermOn([]calendar.Year{year}, d(2027, 8, 10)); tm.Year == nil || tm.Semester != nil {
		t.Fatalf("between semesters: %+v", tm)
	}
	if tm := TermOn([]calendar.Year{year}, d(2028, 1, 1)); tm.Year != nil {
		t.Fatalf("no year: %+v", tm)
	}
}

func TestUpcomingFollowsTheFacultysOverride(t *testing.T) {
	inst := Upcoming(year, d(2026, 11, 19), nil, 14)
	if len(inst) != 1 || inst[0].Window != calendar.WindowCAEntry || !inst[0].Closes || !inst[0].On.Equal(d(2026, 11, 30)) {
		t.Fatalf("institution: %+v", inst)
	}
	if fs := Upcoming(year, d(2026, 11, 19), &science, 14); len(fs) != 0 {
		t.Fatalf("science closes on 7 Dec, after the fortnight: %+v", fs)
	}
	if fs := Upcoming(year, d(2026, 11, 25), &science, 14); len(fs) != 1 || !fs[0].On.Equal(d(2026, 12, 7)) {
		t.Fatalf("science: %+v", fs)
	}
	// a one-day window only closes; a semester start is an event of its own
	evs := Upcoming(year, d(2027, 1, 25), nil, 14)
	if len(evs) != 2 || evs[0].Window != calendar.WindowMarksDeadline || !evs[0].Closes || evs[1].Number != 2 {
		t.Fatalf("%+v", evs)
	}
}

func TestText(t *testing.T) {
	en, fr := view("en"), view("fr")
	if got := LongDate(en, d(2027, 1, 26)); got != "Tuesday 26 January 2027" {
		t.Error(got)
	}
	if got := LongDate(fr, d(2027, 1, 26)); got != "mardi 26 janvier 2027" {
		t.Error(got)
	}
	if got := ShortDate(en, d(2026, 10, 31)); got != "Sat 31 Oct" {
		t.Error(got)
	}
	if got := Range(en, d(2027, 1, 4), d(2027, 1, 15)); got != "4–15 Jan 2027" {
		t.Error(got)
	}
	if got := Range(en, d(2026, 9, 14), d(2026, 12, 18)); got != "14 Sep – 18 Dec 2026" {
		t.Error(got)
	}
	if got := Number(en, 11902); got != "11,902" {
		t.Error(got)
	}
	if got := Number(fr, 1234567); got != "1 234 567" {
		t.Error(got)
	}
	if got := (Event{Window: calendar.WindowCAEntry, Closes: true}).Label(en); got != "CA entry closes" {
		t.Error(got)
	}
	if got := (Event{Number: 2}).Label(fr); got != "Début du semestre 2" {
		t.Error(got)
	}
	if got := When(en, d(2026, 11, 19), d(2026, 11, 20)); got != "Tomorrow" {
		t.Error(got)
	}
	if GreetingKey(time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)) != "web.home.greeting.morning" ||
		GreetingKey(time.Date(2026, 1, 1, 19, 0, 0, 0, time.UTC)) != "web.home.greeting.evening" {
		t.Error("greeting")
	}
	if Initials("Samuel  Tanyi Bih") != "ST" {
		t.Error("initials")
	}
}

type fakeCalendar struct{ full calendar.Year }

func (f fakeCalendar) ListYears(context.Context, *calendar.YearStatus) ([]calendar.Year, error) {
	h := f.full
	h.Semesters, h.Windows = nil, nil // the list has headers only
	return []calendar.Year{h}, nil
}
func (f fakeCalendar) GetYear(context.Context, uuid.UUID) (calendar.Year, error) { return f.full, nil }

func TestCurrentTermLoadsTheWholeYear(t *testing.T) {
	tm := CurrentTerm(context.Background(), fakeCalendar{year}, d(2026, 11, 19))
	if tm.Semester == nil || tm.Week != 12 || len(tm.Year.Windows) != 5 {
		t.Fatalf("%+v", tm)
	}
}
