package course

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)

func details() Details {
	return Details{TitleEN: "Data Structures", TitleFR: "Structures de données", Credits: 6,
		Hours: Hours{30, 15, 15}, Weighting: Weighting{30, 70}, Language: LanguageEN}
}

func code(err error) apperr.Code {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestNewNormalisesAndValidatesCode(t *testing.T) {
	c, err := New(uuid.New(), uuid.New(), " csc-301 ", details(), now)
	if err != nil || c.Code != "CSC301" || c.Status != StatusActive || c.Version != 1 {
		t.Fatalf("got %+v, %v", c, err)
	}
	for _, bad := range []string{"CS", "C301", "CSC30", "12345", "CSCDE301"} {
		if _, err := New(uuid.New(), uuid.New(), bad, details(), now); code(err) != "course.invalid_code" {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestNewChecksFields(t *testing.T) {
	cases := map[string]func(d *Details){
		"titleEn":   func(d *Details) { d.TitleEN = "  " },
		"credits":   func(d *Details) { d.Credits = 0 },
		"weighting": func(d *Details) { d.Weighting = Weighting{40, 70} },
		"hours":     func(d *Details) { d.Hours.Lecture = -1 },
		"language":  func(d *Details) { d.Language = "de" },
	}
	for field, mutate := range cases {
		d := details()
		mutate(&d)
		_, err := New(uuid.New(), uuid.New(), "CSC301", d, now)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Code != apperr.CodeBadRequest || e.Params["field"] != field {
			t.Errorf("%s: %v", field, err)
		}
	}
}

func TestEditBumpsVersionAndKeepsOtherFields(t *testing.T) {
	c, _ := New(uuid.New(), uuid.New(), "CSC301", details(), now)
	title, credits := "Advanced Data Structures", 5
	if err := c.Edit(Changes{TitleEN: &title, Credits: &credits}, false, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c.TitleEN != title || c.Credits != 5 || c.TitleFR != "Structures de données" || c.Version != 2 || !c.UpdatedAt.After(now) {
		t.Fatalf("got %+v", c)
	}
}

func TestEditInvalidChangeLeavesCourseUntouched(t *testing.T) {
	c, _ := New(uuid.New(), uuid.New(), "CSC301", details(), now)
	w := Weighting{50, 60}
	if err := c.Edit(Changes{Weighting: &w}, false, now); err == nil {
		t.Fatal("want error")
	}
	if c.Weighting != (Weighting{30, 70}) || c.Version != 1 {
		t.Fatalf("course changed: %+v", c)
	}
}

// BR-FND-013: once a curriculum uses the course, credits and weighting need an approved change.
func TestEditInUseRefusesCreditAndWeightingChanges(t *testing.T) {
	c, _ := New(uuid.New(), uuid.New(), "CSC301", details(), now)
	credits, same, title := 5, 6, "New title"
	if err := c.Edit(Changes{Credits: &credits}, true, now); err != ErrNeedsApproval {
		t.Errorf("credits: %v", err)
	}
	if err := c.Edit(Changes{Credits: &same, TitleEN: &title}, true, now); err != nil {
		t.Errorf("unchanged credits plus a title edit should pass: %v", err)
	}
}

func TestLifecycle(t *testing.T) {
	c, _ := New(uuid.New(), uuid.New(), "CSC301", details(), now)
	if err := c.Delete(true, now); err != ErrInUse {
		t.Errorf("delete in use: %v", err)
	}
	if err := c.Retire(now); err != nil || c.Status != StatusRetired || c.RetiredAt == nil || c.Version != 2 {
		t.Fatalf("retire: %+v %v", c, err)
	}
	title := "x"
	if err := c.Edit(Changes{TitleEN: &title}, false, now); err != ErrNotActive {
		t.Errorf("edit retired: %v", err)
	}
	if err := c.Retire(now); err != ErrNotActive {
		t.Errorf("retire twice: %v", err)
	}
	if err := c.Delete(false, now); err != ErrNotActive {
		t.Errorf("delete retired: %v", err)
	}

	d, _ := New(uuid.New(), uuid.New(), "CSC302", details(), now)
	if err := d.Delete(false, now); err != nil || d.Status != StatusDeleted {
		t.Fatalf("delete unused: %+v %v", d, err)
	}
}

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`50%_a\b`); got != `50\%\_a\\b` {
		t.Fatalf("got %q", got)
	}
}
