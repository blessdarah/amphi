package roles

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := now.Add(d); return &t }

func field(err error) any {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Params["field"]
	}
	return nil
}

func hod() Role { r, _ := Lookup("hod"); return r }

func TestCatalogue(t *testing.T) {
	for _, key := range []string{"system_admin", "registrar", "vice_chancellor", "bursar"} {
		if r, ok := Lookup(key); !ok || !r.Critical || r.Scope != ScopeInstitution {
			t.Errorf("%s should be a critical institution role: %+v", key, r)
		}
	}
	if r, _ := Lookup("dean"); r.Scope != ScopeFaculty || r.Critical {
		t.Errorf("dean: %+v", r)
	}
	if _, ok := Lookup("student"); ok {
		t.Error("student comes from enrolment, not appointment")
	}
}

func TestNew(t *testing.T) {
	user, admin, dept := uuid.New(), uuid.New(), uuid.New()
	a, err := New(uuid.New(), user, admin, hod(), &dept, nil, nil, false, " Letter 2026/14 ", now)
	if err != nil || a.ValidFrom != now || a.ValidTo != nil || a.Reason != "Letter 2026/14" || a.StateAt(now) != StateActive {
		t.Fatalf("got %+v, %v", a, err)
	}
	if _, err := New(uuid.New(), admin, admin, hod(), &dept, nil, nil, false, "", now); err != ErrSelf {
		t.Errorf("self-grant: %v", err)
	}
	reg, _ := Lookup("registrar")
	cases := []struct {
		name, field string
		run         func() error
	}{
		{"department role without a unit", "scopeId", func() error {
			_, err := New(uuid.New(), user, admin, hod(), nil, nil, nil, false, "", now)
			return err
		}},
		{"institution role with a unit", "scopeId", func() error {
			_, err := New(uuid.New(), user, admin, reg, &dept, nil, nil, false, "", now)
			return err
		}},
		{"starts in the past", "validFrom", func() error {
			_, err := New(uuid.New(), user, admin, hod(), &dept, at(-24*time.Hour), nil, false, "", now)
			return err
		}},
		{"acting without an end", "validTo", func() error {
			_, err := New(uuid.New(), user, admin, hod(), &dept, nil, nil, true, "", now)
			return err
		}},
		{"ends before it starts", "validTo", func() error {
			_, err := New(uuid.New(), user, admin, hod(), &dept, at(48*time.Hour), at(24*time.Hour), false, "", now)
			return err
		}},
	}
	for _, c := range cases {
		if got := field(c.run()); got != c.field {
			t.Errorf("%s: field %v, want %s", c.name, got, c.field)
		}
	}
}

func TestStates(t *testing.T) {
	a := Assignment{ValidFrom: now.Add(time.Hour)}
	if a.StateAt(now) != StateScheduled {
		t.Error("scheduled")
	}
	a = Assignment{ValidFrom: now.Add(-48 * time.Hour), ValidTo: at(-time.Hour)}
	if a.StateAt(now) != StateExpired {
		t.Error("expired")
	}
	a.RevokedAt = at(-2 * time.Hour)
	if a.StateAt(now) != StateRevoked {
		t.Error("revoked wins")
	}
}

func TestChangeEndAndRevoke(t *testing.T) {
	user, admin, dept := uuid.New(), uuid.New(), uuid.New()
	a, _ := New(uuid.New(), user, admin, hod(), &dept, nil, at(24*time.Hour), true, "", now)
	if err := a.ChangeEnd(at(72*time.Hour), admin, now); err != nil || !a.ValidTo.Equal(*at(72 * time.Hour)) || a.Version != 2 {
		t.Fatalf("extend acting: %v %+v", err, a)
	}
	if err := a.ChangeEnd(nil, admin, now); field(err) != "validTo" {
		t.Errorf("an acting role can't lose its end: %v", err)
	}
	if err := a.ChangeEnd(at(time.Hour), user, now); err != ErrSelf {
		t.Errorf("holder changes own role: %v", err)
	}
	if err := a.Revoke(admin, "Back from leave", now); err != nil || a.StateAt(now) != StateRevoked || !a.ValidTo.Equal(now) || a.Version != 3 {
		t.Fatalf("revoke: %v %+v", err, a)
	}
	if err := a.Revoke(admin, "", now); err != ErrEnded {
		t.Errorf("revoke twice: %v", err)
	}
	if err := a.ChangeEnd(at(time.Hour), admin, now); err != ErrEnded {
		t.Errorf("change a revoked one: %v", err)
	}
}

// Every position from Roles and Access with an institution, faculty or department scope is
// in the catalogue, once, with the scope its group says.
func TestCatalogueCoversTheUnitScopedPositions(t *testing.T) {
	want := map[string]Scope{
		"system_admin": ScopeInstitution, "vice_chancellor": ScopeInstitution, "dvc_teaching": ScopeInstitution,
		"dvc_research": ScopeInstitution, "dvc_internal_control": ScopeInstitution, "registrar": ScopeInstitution,
		"director_academic_affairs": ScopeInstitution, "director_student_affairs": ScopeInstitution,
		"bursar": ScopeInstitution, "director_hr": ScopeInstitution, "internal_auditor": ScopeInstitution,
		"cashier": ScopeInstitution, "admissions_officer": ScopeInstitution, "facilities_officer": ScopeInstitution, "dean": ScopeFaculty, "vice_dean_programmes": ScopeFaculty,
		"vice_dean_research": ScopeFaculty, "vice_dean_student_records": ScopeFaculty, "faculty_officer": ScopeFaculty,
		"faculty_exams_officer": ScopeFaculty, "hod": ScopeDepartment, "department_secretary": ScopeDepartment,
	}
	seen := map[string]bool{}
	for _, r := range Catalogue {
		if seen[r.Key] {
			t.Errorf("%s listed twice", r.Key)
		}
		seen[r.Key] = true
		if want[r.Key] != r.Scope {
			t.Errorf("%s: scope %q, want %q", r.Key, r.Scope, want[r.Key])
		}
	}
	if len(seen) != len(want) {
		t.Errorf("catalogue has %d roles, want %d", len(seen), len(want))
	}
}

// Every role the access policy grants is one that can be held: appointed from the catalogue,
// or given by a record (a student by enrolment, an adviser by an adviser link, an applicant by sign-up). A typo in
// Policy would otherwise deny everyone quietly.
func TestPolicyRolesExist(t *testing.T) {
	// an applicant by signing up to apply (M05)
	fromRecords := map[access.Role]bool{access.RoleStudent: true, access.RoleAdviser: true, access.RoleApplicant: true}
	for action, grants := range access.Policy {
		for _, g := range grants {
			if _, ok := Lookup(string(g.Role)); !ok && !fromRecords[g.Role] {
				t.Errorf("%s grants %q, which is neither in the catalogue nor given by a record", action, g.Role)
			}
		}
	}
}
