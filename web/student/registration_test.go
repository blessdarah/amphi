package student

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"unisys/internal/gate"
	m07 "unisys/internal/lifecycle/registration"
	"unisys/internal/platform/apperr"
	"unisys/web"
)

func html(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func contains(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func TestRegistrationNeedsSignIn(t *testing.T) {
	for _, path := range []string{"/courses/registration", "/courses/registration/review", "/courses/registration/change",
		"/courses/registration/requests"} {
		rec := get(t, path, "en")
		if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/auth/login?next=") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func draftPage(v web.View) regPage {
	p := regPage{Frame: homePage{Name: "Melvis Achu", Matricule: "UBA26-CS-0418", Section: "courses"},
		Title: v.T("web.student.registration.title"), Status: "draft", StatusLbl: "Draft · not submitted", RegID: "r1", Version: 3,
		Editable: true, Total: 6, Min: 12, Max: 18,
		Lines: []lineView{{OfferingID: "o1", Code: "CSC201", Title: "Data Structures", Group: "G1", Kind: "required", KindLbl: "Required",
			Credits: 6, Locked: true, Schedule: "Mon 08:00–10:00"}},
		Electives: []offerView{
			{ID: "o2", Code: "CSC211", Title: "Web", Group: "G1", Kind: "elective", KindLbl: "Elective", Credits: 5, Seats: "No limit",
				Error: "CSC211 clashes with CSC201 on Mon at 08:00. Pick another group or remove one."},
			{ID: "o3", Code: "CSC201", Title: "Data Structures", Group: "G2", Kind: "required", KindLbl: "Required", Credits: 6, Switch: true, Seats: "Full", Full: true}},
		Gates: []gateView{{Title: "A registration hold stops you submitting", Action: "Pay instalment", Href: "/fees"}}}
	p.meter(v)
	return p
}

func TestRegistrationRenders(t *testing.T) {
	v := view("en")
	p := draftPage(v)
	if p.Range != "below" || p.Meter != 35 || p.MinMark != 65 || p.Still != "Still needed: 6 credits" {
		t.Fatalf("meter %+v", p)
	}
	got := html(t, registrationView(v, p))
	contains(t, got, "Register your courses", `id="x-reg"`, `href="/fees"`, "Pay instalment", `role="alert"`,
		"CSC201", "Locked", `action="/courses/registration/lines"`,
		`name="version" value="3"`, `name="offering" value="o2"`, "clashes with CSC201 on Mon at 08:00", "Switch to G2",
		`hx-select="#x-reg"`, "x-reg__fill--below", "c-figure__bar--35", "Still needed: 6 credits", `href="/courses/registration/review"`,
		`href="/courses/registration" aria-current="page"`, `name="_csrf"`)
	// a required course has no Remove; a full group can't be picked
	if strings.Count(got, `action="/courses/registration/lines/remove"`) != 0 {
		t.Error("locked line has a Remove form")
	}
	if !strings.Contains(got, "disabled") {
		t.Error("full group not disabled")
	}

	got = html(t, registrationView(view("fr"), draftPage(view("fr"))))
	contains(t, got, "Inscrivez-vous à vos cours", "Crédits ce semestre", "Cours que vous pouvez ajouter", "Vérifier et valider")

	// registered: the reference, add/drop, the history
	r := regPage{Status: "registered", Reference: "REG-2026S1-000001", CanChange: true, Max: 18, Total: 12,
		Changes: []changeView{{When: "Tuesday 24 November 2026", Added: []string{"CSC221 G1"}, Dropped: []string{"CSC211 G1"}, Credits: "12 credits after"}}}
	got = html(t, registrationView(v, r))
	contains(t, got, "REG-2026S1-000001", `href="/courses/registration/change"`, "+ CSC221 G1", "− CSC211 G1")
	if strings.Contains(got, `action="/courses/registration/lines"`) {
		t.Error("registered page lets the draft change")
	}

	// no registration: the gate screen and the late-registration link
	got = html(t, registrationView(v, regPage{Gates: []gateView{{Title: "The registration window is closed", Body: "It closed on Wednesday 30 September 2026.",
		Action: "Ask to register late", Href: "/courses/registration/requests#late"}}}))
	contains(t, got, "The registration window is closed", "It closed on", `href="/courses/registration/requests#late"`, "Nothing to register now")
}

func TestReviewAndDone(t *testing.T) {
	v := view("en")
	p := draftPage(v)
	p.Key, p.CanSubmit = "key-123456", true
	got := html(t, reviewView(v, p))
	contains(t, got, "Final on submit", `action="/courses/registration/submit"`, `name="key" value="key-123456"`, `name="registration" value="r1"`,
		"Submit registration")
	p.CanSubmit = false
	if got := html(t, reviewView(v, p)); !strings.Contains(got, "Something blocks submitting") {
		t.Error("blocked submit not explained")
	}
	got = html(t, doneView(v, regPage{Title: "You're registered", Reference: "REG-2026S1-000412", Total: 12}))
	contains(t, got, "REG-2026S1-000412", `href="/courses/registration"`)
}

func TestAddDropScreens(t *testing.T) {
	v := view("en")
	p := regPage{Status: "registered", RegID: "r1", Version: 5, Total: 12, After: 11, CanChange: true, Key: "k-abcdefgh", Query: "add=o3&drop=o2",
		Lines:     []lineView{{OfferingID: "o1", Code: "CSC201", Locked: true}, {OfferingID: "o2", Code: "CSC211", Credits: 5, Drop: true}},
		Electives: []offerView{{ID: "o3", Code: "CSC221", Credits: 4, Add: true}}}
	got := html(t, addDropView(v, p))
	contains(t, got, `action="/courses/registration/change/review"`, `name="drop" value="o2"`, "checked", `name="add" value="o3"`, "Review changes")
	if strings.Contains(got, `name="drop" value="o1"`) {
		t.Error("a required course can be ticked to drop")
	}
	p.Adds, p.Drops = p.Electives, p.Lines[1:]
	p.Adds[0].Error = "CSC221 group G1 is full. Pick another group."
	got = html(t, changeReviewView(v, p))
	contains(t, got, "x-reg__added", "x-reg__dropped", "+4", "−5", "Credits: 12 now, 11 after the change", `action="/courses/registration/change"`,
		`name="key" value="k-abcdefgh"`, `type="hidden" name="add" value="o3"`, `type="hidden" name="drop" value="o2"`, "is full",
		`href="/courses/registration/change?add=o3&amp;drop=o2"`)
}

func TestRequestsPage(t *testing.T) {
	v := view("en")
	p := requestsPage{Notice: "Your late registration request is sent.", Kind: "over_credit", Credits: "99", ErrField: "credits",
		Error: "Enter a number of credits from 1 to 60.",
		Items: []requestView{{Kind: "Late registration", Status: "Approved", Tone: "success", Reason: "I was ill", Detail: "Late registration until Mon 30 Nov"}}}
	got := html(t, requestsView(v, p))
	contains(t, got, "Registration requests", `id="late"`, `id="over-credit"`, `name="kind" value="over_credit"`, `value="99"`,
		"Enter a number of credits from 1 to 60.", "I was ill", "Approved", "Late registration until Mon 30 Nov")
}

func TestErrMessages(t *testing.T) {
	v := view("en")
	msg, course := errMessage(v, apperr.Invalid("registration.clash", map[string]any{"course": "CSC211", "with": "CSC201", "day": 2, "start": "08:00"}))
	if course != "CSC211" || msg != "CSC211 clashes with CSC201 on Tue at 08:00. Pick another group or remove one." {
		t.Fatal(msg)
	}
	if msg, _ := errMessage(v, apperr.Invalid("registration.credits_out_of_range", map[string]any{"total": 22, "min": 6, "max": 18})); msg != "22 credits: you need between 6 and 18." {
		t.Fatal(msg)
	}
	if msg, _ := errMessage(view("fr"), apperr.Invalid("registration.offering_full", map[string]any{"course": "CSC201", "group": "G1"})); !strings.Contains(msg, "complet") {
		t.Fatal(msg)
	}
	if msg, _ := errMessage(v, apperr.Blocked([]apperr.Gate{{Code: string(gate.HoldRegistration)}})); msg != "A registration hold stops you submitting" {
		t.Fatal(msg)
	}
	// the error goes next to the course concerned
	p := regPage{Lines: []lineView{{OfferingID: "a", Code: "CSC201"}}, Adds: []offerView{{ID: "b", Code: "CSC221"}}}
	attach(v, &p, "", apperr.Invalid("registration.offering_full", map[string]any{"course": "CSC221", "group": "G1"}))
	if p.Adds[0].Error == "" || p.Error != "" {
		t.Fatalf("%+v", p)
	}
	attach(v, &p, "", apperr.Conflict("registration.stale_version"))
	if p.Error == "" {
		t.Fatal("stale not shown above the list")
	}
}

// Picking another group of a registered course drops the group the student has.
func TestChangeSetSwitchesGroups(t *testing.T) {
	course, other := uuid.New(), uuid.New()
	g1, g2, el := uuid.New(), uuid.New(), uuid.New()
	mv := m07.MyView{Lines: []m07.LineView{{Line: m07.Line{OfferingID: g1, CourseID: course}}}}
	snap := m07.Snapshot{Offerings: []m07.SnapshotOffering{{Offering: m07.Offering{ID: g2, CourseID: course}},
		{Offering: m07.Offering{ID: el, CourseID: other}}}}
	add, drop := changeSet(url.Values{"add": {g2.String(), el.String(), "nope"}}, mv, snap)
	if len(add) != 2 || len(drop) != 1 || drop[0] != g1 {
		t.Fatalf("add %v drop %v", add, drop)
	}
}
