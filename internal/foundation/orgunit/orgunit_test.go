package orgunit

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)

func code(err error) apperr.Code {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestNewDepartment(t *testing.T) {
	faculty := uuid.New()
	u, err := NewDepartment(uuid.New(), faculty, " csc ", " Computer Science ", "Informatique", now)
	if err != nil || u.Code != "CSC" || u.NameEN != "Computer Science" || u.Type != TypeDepartment ||
		u.Status != StatusActive || *u.ParentID != faculty || u.Version != 1 {
		t.Fatalf("got %+v, %v", u, err)
	}
	for _, bad := range []string{"C", "1CS", "CS-C", "ABCDEFGHI"} {
		if _, err := NewDepartment(uuid.New(), faculty, bad, "x", "x", now); code(err) != "orgunit.invalid_code" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := NewDepartment(uuid.New(), faculty, "CSC", "  ", "x", now); code(err) != apperr.CodeBadRequest {
		t.Errorf("blank name: %v", err)
	}
}

func TestRename(t *testing.T) {
	u, _ := NewDepartment(uuid.New(), uuid.New(), "CSC", "Computer Science", "Informatique", now)
	en := "Computing"
	if err := u.Rename(&en, nil, now.Add(time.Hour)); err != nil || u.NameEN != en || u.NameFR != "Informatique" || u.Version != 2 {
		t.Fatalf("got %+v, %v", u, err)
	}
	blank := ""
	if err := u.Rename(nil, &blank, now); err == nil || u.NameFR != "Informatique" || u.Version != 2 {
		t.Fatalf("blank rename should leave the unit untouched: %+v, %v", u, err)
	}
}

// BR-FND-002: a unit with active courses can't be archived.
func TestArchive(t *testing.T) {
	u, _ := NewDepartment(uuid.New(), uuid.New(), "CSC", "Computer Science", "Informatique", now)
	err := u.Archive(3, now)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != "orgunit.in_use" || e.Params["activeCourses"] != 3 || u.Status != StatusActive {
		t.Fatalf("in use: %v %+v", err, u)
	}
	if err := u.Archive(0, now); err != nil || u.Status != StatusArchived || u.ArchivedAt == nil || u.Version != 2 {
		t.Fatalf("archive: %v %+v", err, u)
	}
	en := "x"
	if err := u.Rename(&en, nil, now); err != ErrNotActive {
		t.Errorf("rename archived: %v", err)
	}
	if err := u.Archive(0, now); err != ErrNotActive {
		t.Errorf("archive twice: %v", err)
	}
}
