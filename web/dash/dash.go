// Package dash holds what the home dashboards of every area share (Paper P6-22 staff Home,
// S02 student Home): where we are in the academic calendar, the deadlines coming up, and
// dates in the page's language. Pure functions over what the services return; no data access.
package dash

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/clock"
	"unisys/internal/tenancy"
	"unisys/web"
)

// Now is the time in the school's time zone (Douala when it has none).
func Now(ctx context.Context, c clock.Clock) time.Time {
	loc := clock.Douala
	if t, ok := tenancy.From(ctx); ok && t.TimeZone != nil {
		loc = t.TimeZone
	}
	return c.Now().In(loc)
}

// Today is Now's civil date as midnight UTC, the way the calendar stores dates.
func Today(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// GreetingKey is the catalogue key of "Good morning/afternoon/evening, {name}" for the hour.
func GreetingKey(now time.Time) string {
	switch h := now.Hour(); {
	case h < 12:
		return "web.home.greeting.morning"
	case h < 18:
		return "web.home.greeting.afternoon"
	}
	return "web.home.greeting.evening"
}

// Term is where today falls in the calendar: the published year that contains it, the
// semester (nil between semesters) and the teaching week of that semester (1 = its first).
type Term struct {
	Year     *calendar.Year
	Semester *calendar.Semester
	Week     int
}

// Calendar is what CurrentTerm reads: calendar.Service.
type Calendar interface {
	ListYears(ctx context.Context, status *calendar.YearStatus) ([]calendar.Year, error)
	GetYear(ctx context.Context, id uuid.UUID) (calendar.Year, error)
}

// CurrentTerm is TermOn for the school's calendar. ListYears gives the years' headers only, so
// the year found is loaded whole (semesters, windows) before placing today in it.
func CurrentTerm(ctx context.Context, cal Calendar, today time.Time) Term {
	years, err := cal.ListYears(ctx, nil)
	if err != nil {
		return Term{}
	}
	t := TermOn(years, today)
	if t.Year == nil {
		return t
	}
	full, err := cal.GetYear(ctx, t.Year.ID)
	if err != nil {
		return t
	}
	return TermOn([]calendar.Year{full}, today)
}

// TermOn finds the year (published or closed: drafts are only for calendar managers) and
// semester containing today.
func TermOn(years []calendar.Year, today time.Time) Term {
	var t Term
	for i := range years {
		y := &years[i]
		if y.Status == calendar.YearDraft || today.Before(y.StartsOn) || today.After(y.EndsOn) {
			continue
		}
		t.Year = y
		for j := range y.Semesters {
			s := &y.Semesters[j]
			if !today.Before(s.StartsOn) && !today.After(s.EndsOn) {
				t.Semester = s
				t.Week = int(today.Sub(s.StartsOn).Hours()/24)/7 + 1
			}
		}
		break
	}
	return t
}

// Windows are the year's windows as one faculty sees them: a Dean's override replaces the
// institution's window of the same type in the same semester (BR-FND-005). faculty nil: the
// institution's own windows.
func Windows(y calendar.Year, faculty *uuid.UUID) []calendar.Window {
	type key struct {
		sem uuid.UUID
		typ calendar.WindowType
	}
	overridden := map[key]bool{}
	if faculty != nil {
		for _, w := range y.Windows {
			if w.FacultyID != nil && *w.FacultyID == *faculty {
				overridden[key{w.SemesterID, w.Type}] = true
			}
		}
	}
	var out []calendar.Window
	for _, w := range y.Windows {
		switch {
		case w.FacultyID == nil && !overridden[key{w.SemesterID, w.Type}]:
		case w.FacultyID != nil && faculty != nil && *w.FacultyID == *faculty:
		default:
			continue
		}
		out = append(out, w)
	}
	return out
}

// Event is a date in the calendar: a window opening or closing, or a semester starting.
type Event struct {
	On     time.Time
	Window calendar.WindowType // "" for a semester start
	Closes bool                // the window's last day (a one-day window only "closes")
	Number int                 // the semester, for a semester start
}

// Upcoming lists the events from today to today+days, in date order. A window open today
// shows its closing day; one that opened before today and closes later shows nothing else.
func Upcoming(y calendar.Year, today time.Time, faculty *uuid.UUID, days int) []Event {
	until := today.AddDate(0, 0, days)
	in := func(d time.Time) bool { return !d.Before(today) && !d.After(until) }
	var out []Event
	for _, w := range Windows(y, faculty) {
		if !w.StartsOn.Equal(w.EndsOn) && in(w.StartsOn) {
			out = append(out, Event{On: w.StartsOn, Window: w.Type})
		}
		if in(w.EndsOn) {
			out = append(out, Event{On: w.EndsOn, Window: w.Type, Closes: true})
		}
	}
	for _, s := range y.Semesters {
		if in(s.StartsOn) {
			out = append(out, Event{On: s.StartsOn, Number: s.Number})
		}
	}
	slices.SortStableFunc(out, func(a, b Event) int { return a.On.Compare(b.On) })
	return out
}

// Label is the event's title: "CA entry closes", "Semester 2 starts".
func (e Event) Label(v web.View) string {
	if e.Window == "" {
		return strings.ReplaceAll(v.T("web.home.event.semester_starts"), "{n}", strconv.Itoa(e.Number))
	}
	verb := v.T("web.home.event.opens")
	if e.Closes {
		verb = v.T("web.home.event.closes")
	}
	return strings.NewReplacer("{window}", v.T("web.home.window."+string(e.Window)), "{verb}", verb).
		Replace(v.T("web.home.event.window"))
}

// When is how far off a date is: "Today", "Tomorrow", else the weekday ("Fri").
func When(v web.View, today, d time.Time) string {
	switch int(d.Sub(today).Hours() / 24) {
	case 0:
		return v.T("web.home.today")
	case 1:
		return v.T("web.home.tomorrow")
	}
	return Weekday(v, d, true)
}

// DaysLeft is whole days from today to d (0 on the day itself, negative once past).
func DaysLeft(today, d time.Time) int { return int(d.Sub(today).Hours() / 24) }

// Weekday is the day's name: "Tuesday", or "Tue" short.
func Weekday(v web.View, d time.Time, short bool) string {
	key := "web.home.weekdays"
	if short {
		key = "web.home.weekdays_short"
	}
	return pick(v.T(key), int(d.Weekday()))
}

// Month is the month's name: "January", or "Jan" short.
func Month(v web.View, d time.Time, short bool) string {
	key := "web.home.months"
	if short {
		key = "web.months_short"
	}
	return pick(v.T(key), int(d.Month())-1)
}

// LongDate is "Tuesday 26 January 2027" ("mardi 26 janvier 2027").
func LongDate(v web.View, d time.Time) string {
	return strings.NewReplacer("{weekday}", Weekday(v, d, false), "{day}", strconv.Itoa(d.Day()),
		"{month}", Month(v, d, false), "{year}", strconv.Itoa(d.Year())).Replace(v.T("web.home.long_date"))
}

// ShortDate is "Sat 31 Oct".
func ShortDate(v web.View, d time.Time) string {
	return Weekday(v, d, true) + " " + strconv.Itoa(d.Day()) + " " + Month(v, d, true)
}

// Range is "4–15 Jan 2027", "14 Sep – 18 Dec 2026" across months, "28 Dec 2026 – 8 Jan 2027" across years.
func Range(v web.View, from, to time.Time) string {
	if from.Year() == to.Year() && from.Month() == to.Month() {
		return strconv.Itoa(from.Day()) + "–" + strconv.Itoa(to.Day()) + " " + Month(v, to, true) + " " + strconv.Itoa(to.Year())
	}
	start := strconv.Itoa(from.Day()) + " " + Month(v, from, true)
	if from.Year() != to.Year() {
		start += " " + strconv.Itoa(from.Year())
	}
	return start + " – " + strconv.Itoa(to.Day()) + " " + Month(v, to, true) + " " + strconv.Itoa(to.Year())
}

// Number groups thousands: 11902 → "11,902" (English), "11 902" (French).
func Number(v web.View, n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	sep := ","
	if v.Locale == "fr" {
		sep = " "
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// Initials of a name, at most two: "Samuel Tanyi" → "ST".
func Initials(name string) string {
	var out []rune
	for _, f := range strings.Fields(name) {
		out = append(out, []rune(strings.ToUpper(f))[0])
		if len(out) == 2 {
			break
		}
	}
	return string(out)
}

func pick(list string, i int) string {
	parts := strings.Split(list, ",")
	if i < 0 || i >= len(parts) {
		return ""
	}
	return strings.TrimSpace(parts[i])
}
