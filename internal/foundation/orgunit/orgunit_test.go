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

func TestEdit(t *testing.T) {
	u, _ := NewDepartment(uuid.New(), uuid.New(), "CSC", "Computer Science", "Informatique", now)
	en := "Computing"
	if err := u.Edit(Changes{NameEN: &en}, now.Add(time.Hour)); err != nil || u.NameEN != en || u.NameFR != "Informatique" || u.Version != 2 {
		t.Fatalf("got %+v, %v", u, err)
	}
	blank := ""
	if err := u.Edit(Changes{NameFR: &blank}, now); err == nil || u.NameFR != "Informatique" || u.Version != 2 {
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
	if err := u.Edit(Changes{NameEN: &en}, now); err != ErrNotActive {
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
	if err := u.Edit(Changes{NameEN: &en}, now); err != nil || u.Version != 2 {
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
	if err := u.Edit(Changes{NameEN: &en}, now); err != ErrNotActive {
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

// A unit's founding date is a date, never in the future; its colour is one of the eight.
func TestDetails(t *testing.T) {
	u, _ := NewDepartment(uuid.New(), uuid.New(), "CSC", "Computer Science", "Informatique", now)
	founded := time.Date(1993, 10, 1, 15, 4, 0, 0, time.FixedZone("WAT", 3600))
	if err := u.SetDetails(Details{Established: &founded, Colour: "teal"}, now); err != nil ||
		u.Established.Format(time.RFC3339) != "1993-10-01T00:00:00Z" || u.Colour != "teal" {
		t.Fatalf("set: %v %+v", err, u.Details)
	}
	later := now.Add(48 * time.Hour)
	if err := u.SetDetails(Details{Established: &later}, now); code(err) != apperr.CodeBadRequest {
		t.Errorf("future: %v", err)
	}
	if err := u.SetDetails(Details{Colour: "green"}, now); code(err) != apperr.CodeBadRequest || u.Colour != "teal" {
		t.Errorf("colour: %v", err)
	}
	none, clear := "", time.Time{}
	if err := u.Edit(Changes{Colour: &none, Established: &clear}, now); err != nil || u.Colour != "" || u.Established != nil || u.Version != 2 {
		t.Fatalf("clear: %v %+v", err, u)
	}
}

// While onboarding, a department moves straight away, unless students are on its programmes.
func TestMoveTo(t *testing.T) {
	from, to := uuid.New(), uuid.New()
	u, _ := NewDepartment(uuid.New(), from, "CSC", "Computer Science", "Informatique", now)
	fac, _ := EstablishedFaculty(to, TypeFaculty, "ENG", "Engineering", "Ingénierie", now)
	if err := u.MoveTo(fac, 2, now); code(err) != "orgunit.has_students" || *u.ParentID != from {
		t.Fatalf("students: %v", err)
	}
	if err := u.MoveTo(fac, 0, now); err != nil || *u.ParentID != to || u.Version != 2 {
		t.Fatalf("move: %v %+v", err, u)
	}
	if err := u.MoveTo(fac, 0, now); err != ErrSameFaculty {
		t.Errorf("same faculty: %v", err)
	}
	prop, _ := NewFaculty(uuid.New(), TypeFaculty, "LAW", "Law", "Droit", uuid.New(), now)
	if err := u.MoveTo(prop, 0, now); err != ErrUnknownFaculty {
		t.Errorf("to a proposal: %v", err)
	}
	other, _ := NewDepartment(uuid.New(), to, "MAT", "Maths", "Maths", now)
	if err := u.MoveTo(other, 0, now); err != ErrUnknownFaculty {
		t.Errorf("under a department: %v", err)
	}
}

// The tree puts departments under their faculty, sums their counts and finds vacant posts.
func TestBuildStructure(t *testing.T) {
	sci, _ := EstablishedFaculty(uuid.New(), TypeFaculty, "SC", "Science", "Sciences", now)
	law, _ := NewFaculty(uuid.New(), TypeFaculty, "LAW", "Law", "Droit", uuid.New(), now)
	csc, _ := NewDepartment(uuid.New(), sci.ID, "CSC", "Computer Science", "Informatique", now)
	mat, _ := NewDepartment(uuid.New(), sci.ID, "MAT", "Mathematics", "Mathématiques", now)
	heads := map[uuid.UUID]Head{sci.ID: {Name: "Dean"}, csc.ID: {Name: "HOD"}}
	pending := map[uuid.UUID]Head{mat.ID: {Name: "Next HOD"}}
	s := build([]Unit{csc, law, mat, sci}, heads, pending,
		map[uuid.UUID]int{csc.ID: 3, mat.ID: 2}, map[uuid.UUID]int{csc.ID: 40}, map[uuid.UUID]int{sci.ID: 900})
	if len(s.Faculties) != 2 || s.Faculties[0].Code != "LAW" {
		t.Fatalf("faculties: %+v", s.Faculties)
	}
	f, ok := s.Find(sci.ID)
	if !ok || len(f.Departments) != 2 || f.Programmes != 5 || f.Courses != 40 || f.Students != 900 || f.Head.Name != "Dean" {
		t.Fatalf("science: %+v", f)
	}
	if f.Vacant() != 1 || f.Ready() || f.Departments[1].Pending.Name != "Next HOD" {
		t.Errorf("vacant: %d", f.Vacant())
	}
	if s.Faculties[0].Vacant() != 0 || s.Vacant() != 1 {
		t.Errorf("a proposal has no post to fill: %d", s.Vacant())
	}
}
