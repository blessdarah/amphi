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
	err := u.Archive(Usage{ActiveCourses: 3}, now)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != "orgunit.in_use" || e.Params["activeCourses"] != 3 || u.Status != StatusActive {
		t.Fatalf("in use: %v %+v", err, u)
	}
	if err := u.Archive(Usage{}, now); err != nil || u.Status != StatusArchived || u.ArchivedAt == nil || u.Version != 2 {
		t.Fatalf("archive: %v %+v", err, u)
	}
	en := "x"
	if err := u.Rename(&en, nil, now); err != ErrNotActive {
		t.Errorf("rename archived: %v", err)
	}
	if err := u.Archive(Usage{}, now); err != ErrNotActive {
		t.Errorf("archive twice: %v", err)
	}
}

func TestFacultyProposalLifecycle(t *testing.T) {
	registrar, vc := uuid.New(), uuid.New()
	u, err := NewFaculty(uuid.New(), TypeFaculty, "law", "Faculty of Law", "Faculté de Droit", registrar, now)
	if err != nil || u.Code != "LAW" || u.Status != StatusProposed || u.ParentID != nil || *u.ProposedBy != registrar {
		t.Fatalf("got %+v, %v", u, err)
	}
	if _, err := NewFaculty(uuid.New(), TypeDepartment, "LAW", "x", "x", registrar, now); code(err) != apperr.CodeBadRequest {
		t.Errorf("a department is not a faculty: %v", err)
	}
	en := "Faculty of Law and Political Science"
	if err := u.Rename(&en, nil, now); err != nil || u.Version != 2 {
		t.Fatalf("rename while proposed: %v", err)
	}
	if err := u.Archive(Usage{}, now); err != ErrNotActive {
		t.Errorf("archive a proposal: %v", err)
	}

	// separation of duties: the proposer can't decide
	if err := u.Approve(registrar, now); err != ErrOwnProposal {
		t.Errorf("self-approval: %v", err)
	}
	if err := u.Refuse(registrar, "no", now); err != ErrOwnProposal {
		t.Errorf("self-refusal: %v", err)
	}
	if err := u.Approve(vc, now.Add(time.Hour)); err != nil || u.Status != StatusActive || u.DecidedAt == nil || u.Version != 3 {
		t.Fatalf("approve: %+v %v", u, err)
	}
	if err := u.Approve(vc, now); err != ErrNotProposed {
		t.Errorf("approve twice: %v", err)
	}
	err = u.Archive(Usage{ActiveDepartments: 2}, now)
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != "orgunit.in_use" || e.Params["activeDepartments"] != 2 {
		t.Errorf("archive with departments: %v", err)
	}
}

func TestRefuseNeedsAReason(t *testing.T) {
	u, _ := NewFaculty(uuid.New(), TypeSchool, "ENG", "School of Engineering", "École d'ingénieurs", uuid.New(), now)
	vc := uuid.New()
	if err := u.Refuse(vc, "  ", now); code(err) != apperr.CodeBadRequest || u.Status != StatusProposed {
		t.Fatalf("blank reason: %v %+v", err, u)
	}
	if err := u.Refuse(vc, "Not in the strategic plan", now); err != nil || u.Status != StatusRefused || u.DecidedAt == nil {
		t.Fatalf("refuse: %v %+v", err, u)
	}
	en := "x"
	if err := u.Rename(&en, nil, now); err != ErrNotActive {
		t.Errorf("rename refused: %v", err)
	}
}

func TestEstablishedFacultyIsActiveWithoutAProposer(t *testing.T) {
	u, err := EstablishedFaculty(uuid.New(), TypeSchool, "eng", "School of Engineering", "École d'ingénieurs", now)
	if err != nil || u.Status != StatusActive || u.ProposedBy != nil || u.DecidedAt != nil || u.Code != "ENG" || u.Version != 1 {
		t.Fatalf("got %+v, %v", u, err)
	}
	if _, err := EstablishedFaculty(uuid.New(), TypeFaculty, "1X", "x", "x", now); code(err) != "orgunit.invalid_code" {
		t.Errorf("bad code: %v", err)
	}
}
