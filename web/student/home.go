package student

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/i18n"
	"unisys/web"
	"unisys/web/dash"
)

// Home (Student flows S02, Paper "S02-W01/W02 · Home" desktop and "S02-01…06" phone): the
// greeting and where we are in the semester, what to do (a hold, registration), today's classes,
// the next fee instalment, the semester's dates and announcements.
//
// Real data: the student record and programme (me, programme), fees and holds (fee, S-06), the
// calendar. Classes (M09 timetable), new results (M15) and announcements (M28) aren't built
// yet, so they show their empty state.

type homePage struct {
	Name      string // shown in the top bar
	Matricule string
	Initials  string
	Section   string // the frame's section that is on: "" Home, "courses", "fees", "requests"
	Year      string // "2026/27"
	Today     string // "Thu 19 Nov 2026 · Week 12"
	Greeting  string
	Summary   string
	Programme string // "BSC-CSC"
	ProgLine  string // "BSc Computer Science · Level 100"
	Holds     []holdView
	Register  *registerTask
	Fee       *feeView
	Dates     []dateRow
	DatesFor  string // "First semester dates"
	Unread    int    // the bell's badge
}

type holdView struct{ Title, Body, Action, Href string }

type registerTask struct {
	Closes   string
	DaysLeft string
	Days     int
}

type feeView struct {
	Lead    string // "Next fee instalment · in 18 days"
	Amount  string // "40,000 XAF by Sat 31 Oct"
	Paid    string // "Paid 50,000 of 150,000 XAF"
	Percent int
	Overdue bool
}

type dateRow struct {
	Label, Date string
	Soon        bool // the next one: in the accent colour
}

func (h *handlers) home(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	m, err := h.d.Me.Get(ctx)
	if err != nil {
		web.NotFound(w, r)
		return
	}
	if m.Student == nil { // staff have their own Home, applicants their portal (M05)
		to := "/home"
		if dash.OnlyApplicant(m) {
			to = "/apply"
		}
		if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
			w.Header().Set("HX-Redirect", to)
			return
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	v := web.NewView(r, "web.student.home.title")
	now := dash.Now(ctx, h.d.Clock)
	today := dash.Today(now)
	term := dash.CurrentTerm(ctx, h.d.Calendar, today)

	first := m.GivenNames
	if f := strings.Fields(first); len(f) > 0 {
		first = f[0]
	}
	p := homePage{Name: strings.TrimSpace(m.GivenNames + " " + m.FamilyName), Matricule: m.Student.Matricule,
		Initials: dash.Initials(m.GivenNames + " " + m.FamilyName)}
	p.Greeting = strings.ReplaceAll(v.T(dash.GreetingKey(now)), "{name}", first)
	p.Today = dash.ShortDate(v, today) + " " + strconv.Itoa(today.Year())
	if term.Year != nil {
		p.Year = term.Year.Code
	}
	if term.Semester != nil {
		p.Today += " · " + strings.ReplaceAll(v.T("web.student.home.week"), "{n}", strconv.Itoa(term.Week))
	}
	if pr, err := h.d.Programmes.Get(ctx, m.Student.ProgrammeID); err == nil {
		p.Programme = pr.Code
		name := pr.NameEN
		if v.Locale == "fr" && pr.NameFR != "" {
			name = pr.NameFR
		}
		p.ProgLine = name
	}
	if m.Student.Level > 0 {
		p.ProgLine = join(p.ProgLine, strings.ReplaceAll(v.T("web.student.home.level"), "{n}", strconv.Itoa(m.Student.Level)))
	}

	fv, err := h.d.Fees.GetMyFees(ctx)
	if err == nil {
		for _, hd := range fv.Holds {
			p.Holds = append(p.Holds, holdView{Title: i18n.T(v.Locale, "hold."+hd.Kind), Body: i18n.T(v.Locale, hd.Gate.Reason)})
		}
		p.Fee = feeFor(v, fv, today)
	}
	if h.d.Holds != nil { // M17: the holds in force, from the hold module (holds.go)
		var fvp *fee.FeesView
		if err == nil {
			fvp = &fv
		}
		if hs, err := h.d.Holds.Mine(ctx, false); err == nil {
			p.Holds = nil
			for _, a := range holdBanners(v, hs, fvp) {
				p.Holds = append(p.Holds, holdView(a))
			}
		}
	}

	var faculty *uuid.UUID
	if m.Student.FacultyID != uuid.Nil {
		faculty = &m.Student.FacultyID
	}
	if term.Year != nil {
		p.Register = registration(v, *term.Year, today, faculty)
		p.Dates, p.DatesFor = semesterDates(v, *term.Year, term.Semester, today, faculty)
	}
	p.Summary = summary(v, p)
	p.Unread = h.unread(ctx)
	web.Render(w, r, http.StatusOK, v, homeView(v, p))
}

// feeFor is the "next fee instalment" card, or nil when nothing is left to pay.
func feeFor(v web.View, fv fee.FeesView, today time.Time) *feeView {
	n := fv.NextInstalment
	if n == nil {
		return nil
	}
	f := &feeView{Overdue: n.Overdue}
	days := dash.DaysLeft(today, n.DueOn)
	switch {
	case n.Overdue:
		f.Lead = v.T("web.student.home.fee.overdue")
	case days == 0:
		f.Lead = v.T("web.student.home.fee.today")
	default:
		f.Lead = strings.ReplaceAll(v.T(plural(days, "web.student.home.fee.in_day", "web.student.home.fee.in_days")), "{n}", strconv.Itoa(days))
	}
	f.Amount = strings.NewReplacer("{amount}", dash.Number(v, int64(n.Amount)), "{date}", dash.ShortDate(v, n.DueOn)).
		Replace(v.T("web.student.home.fee.amount"))
	f.Paid = strings.NewReplacer("{paid}", dash.Number(v, int64(fv.Summary.Paid+fv.Summary.Waived)),
		"{total}", dash.Number(v, int64(fv.Summary.Total))).Replace(v.T("web.student.home.fee.paid"))
	if fv.Summary.Total > 0 {
		f.Percent = int(int64(fv.Summary.Paid+fv.Summary.Waived) * 100 / int64(fv.Summary.Total))
	}
	return f
}

// registration is the "Register your courses" task while the window is open.
func registration(v web.View, y calendar.Year, today time.Time, faculty *uuid.UUID) *registerTask {
	for _, w := range dash.Windows(y, faculty) {
		if w.Type != calendar.WindowCourseRegistration || w.StateOn(today) == calendar.WindowScheduled || w.StateOn(today) == calendar.WindowClosed {
			continue
		}
		days := dash.DaysLeft(today, w.EndsOn)
		return &registerTask{Closes: dash.ShortDate(v, w.EndsOn), Days: days,
			DaysLeft: v.T(plural(days, "web.student.home.register.day_left", "web.student.home.register.days_left"))}
	}
	return nil
}

// semesterDates are the dates of the semester under way (or the next one between semesters).
func semesterDates(v web.View, y calendar.Year, sem *calendar.Semester, today time.Time, faculty *uuid.UUID) ([]dateRow, string) {
	if sem == nil {
		for i := range y.Semesters {
			if y.Semesters[i].StartsOn.After(today) {
				sem = &y.Semesters[i]
				break
			}
		}
	}
	if sem == nil {
		return nil, ""
	}
	name := sem.NameEN
	if v.Locale == "fr" && sem.NameFR != "" {
		name = sem.NameFR
	}
	type span struct {
		label    string
		from, to time.Time
	}
	spans := []span{{v.T("web.student.home.dates.starts"), sem.StartsOn, sem.StartsOn}}
	for _, w := range dash.Windows(y, faculty) {
		if w.SemesterID == sem.ID {
			spans = append(spans, span{v.T("web.home.window." + string(w.Type)), w.StartsOn, w.EndsOn})
		}
	}
	spans = append(spans, span{v.T("web.student.home.dates.ends"), sem.EndsOn, sem.EndsOn})
	// in the order they finish: a window's date that matters is its last day
	slices.SortStableFunc(spans, func(a, b span) int { return a.to.Compare(b.to) })
	var rows []dateRow
	soonSet := false
	for _, sp := range spans {
		row := dateRow{Label: sp.label, Date: dash.ShortDate(v, sp.to)}
		if !sp.from.Equal(sp.to) {
			row.Date = dash.Range(v, sp.from, sp.to)
		}
		if !soonSet && !sp.to.Before(today) {
			row.Soon, soonSet = true, true
		}
		rows = append(rows, row)
	}
	return rows, strings.ReplaceAll(v.T("web.student.home.dates.title"), "{semester}", name)
}

// summary is the line under the greeting: the one thing that matters most today.
func summary(v web.View, p homePage) string {
	switch {
	case len(p.Holds) > 0:
		return v.T("web.student.home.summary.hold")
	case p.Register != nil:
		return strings.ReplaceAll(v.T("web.student.home.summary.register"), "{date}", p.Register.Closes)
	case p.Fee != nil && p.Fee.Overdue:
		return v.T("web.student.home.summary.fee_overdue")
	}
	return v.T("web.student.home.summary.calm")
}

// language saves the language chosen in the top bar (EN | FR) and comes back to the page.
func (h *handlers) language(w http.ResponseWriter, r *http.Request) {
	lang := r.FormValue("lang")
	if lang != "en" && lang != "fr" {
		lang = ""
	}
	_, _ = h.d.Me.SetLocale(r.Context(), lang)
	http.Redirect(w, r, web.SafePath(r.FormValue("next"), "/"), http.StatusSeeOther)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func join(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}
