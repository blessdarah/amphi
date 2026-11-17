package programme

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)

func details() Details {
	max := 36
	return Details{NameEN: "BSc Computer Science", NameFR: "Licence en Informatique", Cycle: CycleLicence,
		QualEN: "Bachelor of Science", QualFR: "Licence en Sciences", Levels: 3, TotalCredits: 180, Mode: ModeFullTime,
		MaxSemesterCredits: &max, Options: []Option{{Code: "ai", NameEN: "AI", NameFR: "IA", FromLevel: 3}}}
}

func errCode(err error) apperr.Code {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func field(err error) any {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Params["field"]
	}
	return nil
}

func TestNew(t *testing.T) {
	p, err := New(uuid.New(), uuid.New(), " bsc csc ", details(), false, now)
	if err != nil || p.Code != "BSC-CSC" || p.Status != StatusDraft || p.ActivatedAt != nil || p.Options[0].Code != "AI" || p.Version != 1 {
		t.Fatalf("got %+v, %v", p, err)
	}
	est, err := New(uuid.New(), uuid.New(), "BSC-MAT", details(), true, now)
	if err != nil || est.Status != StatusActive || est.ActivatedAt == nil {
		t.Fatalf("established: %+v, %v", est, err)
	}
	for _, bad := range []string{"1BSC", "BSC--CSC", "A-B-C-D-E"} {
		if _, err := New(uuid.New(), uuid.New(), bad, details(), false, now); errCode(err) != "programme.invalid_code" {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestNewChecksFields(t *testing.T) {
	owner := uuid.New()
	cases := map[string]func(d *Details){
		"cycle":              func(d *Details) { d.Cycle = "hnd" },
		"levels":             func(d *Details) { d.Levels = 0 },
		"totalCredits":       func(d *Details) { d.TotalCredits = 0 },
		"mode":               func(d *Details) { d.Mode = "weekend" },
		"minSemesterCredits": func(d *Details) { min := 40; d.MinSemesterCredits = &min },
		"options.fromLevel":  func(d *Details) { d.Options[0].FromLevel = 4 },
		"options.code": func(d *Details) {
			d.Options = append(d.Options, Option{Code: "AI", NameEN: "x", NameFR: "x", FromLevel: 1})
		},
		"contributingDepartmentIds": func(d *Details) { d.Contributors = []uuid.UUID{owner} },
	}
	for want, mutate := range cases {
		d := details()
		mutate(&d)
		if _, err := New(uuid.New(), owner, "BSC-CSC", d, false, now); field(err) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestStructureIsLockedOnceActive(t *testing.T) {
	p, _ := New(uuid.New(), uuid.New(), "BSC-CSC", details(), false, now)
	levels := 4
	if err := p.Edit(Changes{Levels: &levels}, now); err != nil || p.Levels != 4 || p.Version != 2 {
		t.Fatalf("draft edit: %v %+v", err, p)
	}
	if err := p.Activate(now); err != nil || p.Status != StatusActive {
		t.Fatalf("activate: %v", err)
	}
	levels = 3
	if err := p.Edit(Changes{Levels: &levels}, now); err != ErrStructureLocked {
		t.Errorf("structural edit when active: %v", err)
	}
	same, name := 4, "BSc Computing"
	if err := p.Edit(Changes{Levels: &same, NameEN: &name}, now); err != nil || p.NameEN != name {
		t.Errorf("unchanged structure plus a rename should pass: %v", err)
	}
	var none *int
	if err := p.Edit(Changes{MaxSemesterCredits: &none}, now); err != ErrStructureLocked {
		t.Errorf("clearing a credit limit is structural: %v", err)
	}
}

func TestLifecycle(t *testing.T) {
	p, _ := New(uuid.New(), uuid.New(), "BSC-CSC", details(), false, now)
	if err := p.Close(now); errCode(err) != "programme.wrong_status" {
		t.Errorf("close a draft: %v", err)
	}
	if err := p.Retire(0, now); errCode(err) != "programme.wrong_status" {
		t.Errorf("retire a draft: %v", err)
	}
	if err := p.CanDelete(); err != nil {
		t.Errorf("a draft can be deleted: %v", err)
	}
	_ = p.Activate(now)
	if err := p.CanDelete(); errCode(err) != "programme.wrong_status" {
		t.Errorf("an active programme can't be deleted: %v", err)
	}
	if err := p.Close(now); err != nil || p.Status != StatusClosed || p.ClosedAt == nil {
		t.Fatalf("close: %v", err)
	}
	if err := p.Activate(now); err != nil || p.Status != StatusActive || p.ClosedAt != nil {
		t.Fatalf("reopen: %v %+v", err, p)
	}
	err := p.Retire(12, now)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != "programme.has_students" || e.Params["currentStudents"] != 12 {
		t.Errorf("retire with students: %v", err)
	}
	if err := p.Retire(0, now); err != nil || p.Status != StatusRetired || p.RetiredAt == nil {
		t.Fatalf("retire: %v", err)
	}
	name := "x"
	if err := p.Edit(Changes{NameEN: &name}, now); errCode(err) != "programme.wrong_status" {
		t.Errorf("edit retired: %v", err)
	}
}
