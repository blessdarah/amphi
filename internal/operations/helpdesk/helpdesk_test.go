package helpdesk

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 12, 1, 9, 40, 0, 0, time.UTC)

func code(err error) string {
	if err == nil {
		return ""
	}
	return string(apperr.As(err).Code)
}

func known(k string) bool { return k == "registrar" || k == "faculty_officer" || k == "dean" }

func category(scope Scope) Category {
	c, err := NewCategory(CategoryInput{NameEN: "Registration", Office: OfficeRegistry, HandlerRole: "faculty_officer", HeadRole: "dean",
		Scope: scope, TargetDays: 3, ReopenDays: 7, Gate: "registration"}, known, now)
	if err != nil {
		panic(err)
	}
	c.ID = uuid.New()
	return c
}

func TestNewCategory(t *testing.T) {
	c := category(ScopeFaculty)
	if c.NameFR != "Registration" || !c.Active {
		t.Fatalf("got %+v", c)
	}
	for name, mod := range map[string]func(*CategoryInput){
		"name":   func(in *CategoryInput) { in.NameEN = "" },
		"office": func(in *CategoryInput) { in.Office = "kitchen" },
		"scope":  func(in *CategoryInput) { in.Scope = "hall" },
		"target": func(in *CategoryInput) { in.TargetDays = 0 },
		"reopen": func(in *CategoryInput) { in.ReopenDays = 31 },
		"gate":   func(in *CategoryInput) { in.Gate = "canteen" },
	} {
		in := CategoryInput{NameEN: "Letters", Office: OfficeRegistry, HandlerRole: "registrar", HeadRole: "registrar", Scope: ScopeInstitution,
			TargetDays: 5, ReopenDays: 7}
		mod(&in)
		if _, err := NewCategory(in, known, now); code(err) != string(apperr.CodeBadRequest) {
			t.Errorf("%s: want invalid, got %v", name, err)
		}
	}
	if _, err := NewCategory(CategoryInput{NameEN: "IT", Office: OfficeIT, HandlerRole: "it_desk", HeadRole: "registrar", Scope: ScopeInstitution,
		TargetDays: 2}, known, now); err != ErrUnknownRole {
		t.Fatalf("an unknown role: %v", err)
	}
}

func TestRoleOn(t *testing.T) {
	science, arts, cs := uuid.New(), uuid.New(), uuid.New()
	r := Request{FacultyID: science, DepartmentID: cs}
	officer := func(unit uuid.UUID) access.Assignment {
		return access.Assignment{Role: "faculty_officer", Scope: access.ScopeFaculty, ScopeID: &unit}
	}
	dean := access.Assignment{Role: "dean", Scope: access.ScopeFaculty, ScopeID: &science}
	registrar := access.Assignment{Role: "registrar", Scope: access.ScopeInstitution}

	fac := category(ScopeFaculty)
	if got := fac.RoleOn([]access.Assignment{officer(science)}, false, r); !got.Handles || got.Heads {
		t.Errorf("the student's faculty officer handles it: %+v", got)
	}
	if got := fac.RoleOn([]access.Assignment{officer(arts)}, false, r); got.Handles {
		t.Errorf("another faculty's officer doesn't: %+v", got)
	}
	if got := fac.RoleOn([]access.Assignment{dean}, false, r); got.Handles || !got.Heads {
		t.Errorf("the Dean heads it: %+v", got)
	}
	if got := fac.RoleOn([]access.Assignment{registrar}, false, r); got.Handles || got.Heads {
		t.Errorf("a role the category doesn't name sees nothing: %+v", got)
	}
	inst := category(ScopeInstitution)
	if got := inst.RoleOn([]access.Assignment{officer(science)}, false, r); got.Handles {
		t.Errorf("a faculty role doesn't reach a school-wide category: %+v", got)
	}
	dept := category(ScopeDepartment)
	hodCS := access.Assignment{Role: "faculty_officer", Scope: access.ScopeDepartment, ScopeID: &cs}
	if got := dept.RoleOn([]access.Assignment{hodCS}, false, r); !got.Handles {
		t.Errorf("a department role reaches its department's requests: %+v", got)
	}
	if got := dept.RoleOn(nil, true, r); !got.Handles || !got.Heads {
		t.Errorf("the superadmin stands for every role: %+v", got)
	}
}

func TestRequestFlow(t *testing.T) {
	c := category(ScopeFaculty)
	r, body, err := NewRequest(c, RaiseInput{CategoryID: c.ID, Subject: " I paid but registration says fee hold ", Body: "Paid on 28 Nov.",
		Context: map[string]string{"gate": "registration", "reason": "hold.registration", " ": "x"}}, now)
	if err != nil || body != "Paid on 28 Nov." || r.Status != StatusOpen || len(r.Context) != 2 {
		t.Fatalf("raise: %v %+v", err, r)
	}
	if want := now.Add(3 * Day); !r.TargetAt.Equal(want) {
		t.Fatalf("target: %s, want %s", r.TargetAt, want)
	}
	if _, _, err := NewRequest(c, RaiseInput{Subject: "x"}, now); err == nil {
		t.Fatal("a request needs a message")
	}
	staff := uuid.New()
	if err := r.PickUp(staff, now.Add(time.Hour)); err != nil || r.Status != StatusInProgress || *r.OwnerID != staff {
		t.Fatalf("pick up: %v %+v", err, r)
	}
	// asking pauses the clock: two days waiting move the target on by two days
	if err := r.Answer(staff, true, now.Add(2*time.Hour)); err != nil || r.Status != StatusWaiting || r.FirstReplyAt == nil {
		t.Fatalf("ask: %v %+v", err, r)
	}
	answered, err := r.StudentReply(now.Add(2*time.Hour + 2*Day))
	if err != nil || !answered || r.Status != StatusInProgress || r.PausedAt != nil {
		t.Fatalf("answer: %v %+v", err, r)
	}
	if want := now.Add(5 * Day); !r.TargetAt.Equal(want) {
		t.Fatalf("target after the pause: %s, want %s", r.TargetAt, want)
	}
	if r.Late(now.Add(4 * Day)) {
		t.Error("not late while the paused time is added back")
	}
	if !r.Late(now.Add(6 * Day)) {
		t.Error("late past the target")
	}
	resolved := now.Add(6 * Day)
	if err := r.Resolve(staff, resolved); err != nil || r.Status != StatusResolved {
		t.Fatalf("resolve: %v", err)
	}
	if r.Late(resolved.Add(Day)) {
		t.Error("a resolved request is never late")
	}
	if err := r.Reopen(c, resolved.Add(Day)); err != nil || r.Status != StatusInProgress {
		t.Fatalf("reopen within the period: %v", err)
	}
	_ = r.Resolve(staff, resolved)
	after := resolved.Add(7 * Day)
	if r.StatusAt(c, after) != StatusClosed {
		t.Fatalf("closed after the reopen period: %s", r.StatusAt(c, after))
	}
	if err := r.Reopen(c, after); err != ErrReopenTooLate {
		t.Fatalf("reopening after the period: %v", err)
	}
	if err := r.Confirm(c, resolved.Add(time.Hour)); err != nil || r.Status != StatusClosed {
		t.Fatalf("confirm: %v", err)
	}
	if err := r.Withdraw(after); code(err) != "helpdesk.wrong_status" {
		t.Fatalf("withdrawing a closed request: %v", err)
	}
}

func TestReassignAndReroute(t *testing.T) {
	c := category(ScopeFaculty)
	r, _, _ := NewRequest(c, RaiseInput{Subject: "Name spelled wrong", Body: "On my ID"}, now)
	to := uuid.New()
	if err := r.Reassign(to); err != nil || r.Status != StatusInProgress || *r.OwnerID != to {
		t.Fatalf("reassign: %v %+v", err, r)
	}
	letters := category(ScopeInstitution)
	letters.TargetDays = 5
	if err := r.Reroute(c); err != ErrSameCategory {
		t.Fatalf("rerouting to the same category: %v", err)
	}
	if err := r.Reroute(letters); err != nil || r.Status != StatusOpen || r.OwnerID != nil || r.CategoryID != letters.ID {
		t.Fatalf("reroute: %v %+v", err, r)
	}
	if want := now.Add(5 * Day); !r.TargetAt.Equal(want) {
		t.Fatalf("the new category's target, from when it was raised: %s", r.TargetAt)
	}
	letters.Archive(now)
	if err := r.Reroute(c); err != nil {
		t.Fatal(err)
	}
	if err := r.Reroute(letters); err != ErrInactive {
		t.Fatalf("rerouting to an archived category: %v", err)
	}
}

func TestReference(t *testing.T) {
	if got := Reference(2026, 731); got != "HLP-2026-000731" {
		t.Fatal(got)
	}
}
