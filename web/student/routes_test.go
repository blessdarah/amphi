package student

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/finance/fee"
	"unisys/internal/foundation/calendar"
	"unisys/internal/platform/i18n"
	"unisys/internal/tenancy"
	"unisys/web"
)

func get(t *testing.T, path, locale string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	ctx := tenancy.With(req.Context(), tenancy.Tenant{Slug: "uba", Locale: "en"})
	ctx = i18n.WithLocale(ctx, locale)
	rec := httptest.NewRecorder()
	web.Routes(web.Deps{Version: "test"}, Pages(Deps{})).ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func view(locale string) web.View {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx := tenancy.With(r.Context(), tenancy.Tenant{Slug: "uba", Locale: "en"})
	return web.NewView(r.WithContext(i18n.WithLocale(ctx, locale)), "web.student.home.title")
}

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

// "/" is everyone's Home, so it needs signing in (the student or staff Home is chosen after).
func TestHomeNeedsSignIn(t *testing.T) {
	rec := get(t, "/", "en")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/auth/login?next=%2F" {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Location"))
	}
}

func TestHomeRenders(t *testing.T) {
	render := func(v web.View, p homePage) string {
		var b strings.Builder
		if err := homeView(v, p).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	p := homePage{Name: "Melvis Achu", Matricule: "UBA26-CS-0418", Initials: "MA", Year: "2026/27", Today: "Thu 19 Nov 2026 · Week 12",
		Greeting: "Good morning, Melvis", Summary: "Nothing needs you today.", Programme: "BSC-CSC", ProgLine: "BSc Computer Science · Level 1",
		Holds:    []holdView{{Title: "Registration hold", Body: "An instalment that blocks registration is overdue"}},
		Register: &registerTask{Closes: "Wed 30 Sep", Days: 12, DaysLeft: "days left"},
		Fee:      &feeView{Lead: "Next fee instalment · in 18 days", Amount: "40,000 XAF by Sat 31 Oct", Paid: "Paid 50,000 of 150,000 XAF", Percent: 33},
		Dates:    []dateRow{{Label: "Exams", Date: "4–22 Jan 2027", Soon: true}}, DatesFor: "First semester dates"}
	got := render(view("en"), p)
	for _, want := range []string{"Good morning, Melvis", "UBA26-CS-0418", "BSC-CSC", "Registration hold", `role="alert"`, "Register your courses",
		">12<", "40,000 XAF by Sat 31 Oct", "c-figure__bar--35", "First semester dates", "x-sh__date--soon", "No classes to show yet",
		"Announcements", `action="/me/language"`, `value="fr"`, "x-st__tabs", `aria-current="page"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	got = render(view("fr"), homePage{Greeting: "Bonjour, Melvis"})
	for _, want := range []string{"Bonjour, Melvis", "Cours du jour", "Rien à payer", "Annonces", "Frais"} {
		if !strings.Contains(got, want) {
			t.Errorf("fr: missing %q", want)
		}
	}
}

func TestFeeCard(t *testing.T) {
	v := view("en")
	fv := fee.FeesView{Summary: fee.Summary{Total: 350000, Paid: 50000},
		NextInstalment: &fee.NextInstalment{Amount: 100000, DueOn: d(2026, 10, 15)}}
	f := feeFor(v, fv, d(2026, 9, 27))
	if f.Lead != "Next fee instalment · in 18 days" || f.Amount != "100,000 XAF by Thu 15 Oct" || f.Paid != "Paid 50,000 of 350,000 XAF" || f.Percent != 14 {
		t.Fatalf("%+v", f)
	}
	fv.NextInstalment.Overdue = true
	if f := feeFor(v, fv, d(2026, 11, 19)); f.Lead != "Fee instalment · overdue" || !f.Overdue {
		t.Fatalf("%+v", f)
	}
	if feeFor(v, fee.FeesView{}, d(2026, 11, 19)) != nil {
		t.Fatal("nothing left to pay")
	}
}

func TestCalendarParts(t *testing.T) {
	v := view("en")
	s1 := uuid.New()
	y := calendar.Year{Semesters: []calendar.Semester{{ID: s1, Number: 1, NameEN: "First semester", StartsOn: d(2026, 9, 1), EndsOn: d(2027, 1, 31)}},
		Windows: []calendar.Window{
			{SemesterID: s1, Type: calendar.WindowCourseRegistration, StartsOn: d(2026, 9, 1), EndsOn: d(2026, 9, 30)},
			{SemesterID: s1, Type: calendar.WindowExamPeriod, StartsOn: d(2027, 1, 4), EndsOn: d(2027, 1, 22)}}}
	if r := registration(v, y, d(2026, 9, 18), nil); r == nil || r.Days != 12 || r.Closes != "Wed 30 Sep" {
		t.Fatalf("%+v", r)
	}
	if registration(v, y, d(2026, 11, 19), nil) != nil {
		t.Fatal("closed")
	}
	rows, title := semesterDates(v, y, &y.Semesters[0], d(2026, 11, 19), nil)
	if title != "First semester dates" || len(rows) != 4 || rows[2].Label != "Exams" || rows[2].Date != "4–22 Jan 2027" || !rows[2].Soon || rows[1].Soon {
		t.Fatalf("%s %+v", title, rows)
	}
	if s := summary(v, homePage{Register: &registerTask{Closes: "Wed 30 Sep"}}); s != "Course registration is open until Wed 30 Sep." {
		t.Fatal(s)
	}
	if s := summary(v, homePage{Holds: []holdView{{}}, Register: &registerTask{}}); !strings.Contains(s, "hold") {
		t.Fatal(s)
	}
}
