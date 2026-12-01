package results

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// published is a student's published line: CSC301 at 44 (D) and CSC302 at 62 (B).
func published() (PublishedLine, uuid.UUID) {
	off, other := uuid.New(), uuid.New()
	t1, t2 := 440, 620
	return PublishedLine{DeliberationID: uuid.New(), FacultyID: uuid.New(), StudentID: uuid.New(), Outcome: OutcomeResit,
		Courses: []CourseResult{
			{OfferingID: off, SheetID: uuid.New(), CourseCode: "CSC301", Credits: 6, Total: &t1, Letter: "D", Outcome: CourseFailed, Resit: true},
			{OfferingID: other, SheetID: uuid.New(), CourseCode: "CSC302", Credits: 6, Total: &t2, Letter: "B", Outcome: CoursePassed},
		}}, off
}

func TestNewAppeal(t *testing.T) {
	line, off := published()
	pub := time.Date(2027, 2, 5, 9, 0, 0, 0, time.UTC)
	by := uuid.New()
	a, err := NewAppeal(line, off, pub, "  Q4 was not marked  ", by, pub.AddDate(0, 0, 4))
	if err != nil || a.Status != AppealFiled || a.PublishedTotal != 440 || a.PublishedGrade != "D" || a.Reason != "Q4 was not marked" || !a.Blind {
		t.Fatalf("appeal %+v %v", a, err)
	}
	if _, err := NewAppeal(line, off, pub, "late", by, pub.AddDate(0, 0, AppealDays).Add(time.Minute)); !errors.Is(err, ErrAppealClosed) {
		t.Errorf("after the window: %v", err)
	}
	if _, err := NewAppeal(line, off, pub, " ", by, pub); err == nil {
		t.Error("no reason")
	}
	if _, err := NewAppeal(line, uuid.New(), pub, "why", by, pub); !errors.Is(err, ErrNotPublished) {
		t.Errorf("another course: %v", err)
	}
	line.Courses[0].Total, line.Courses[0].Letter = nil, ""
	if _, err := NewAppeal(line, off, pub, "why", by, pub); !errors.Is(err, ErrNoGrade) {
		t.Errorf("deferred course: %v", err)
	}
}

func TestAppealChain(t *testing.T) {
	line, off := published()
	now := time.Date(2027, 2, 9, 10, 0, 0, 0, time.UTC)
	today := time.Date(2027, 2, 9, 0, 0, 0, 0, time.UTC)
	lecturer, registrar, dean, marker := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sc := Script{CA: 180, ExamMax: 700, Entrants: []uuid.UUID{lecturer}}
	a, _ := NewAppeal(line, off, now, "Q4", registrar, now)

	if err := a.Decline(registrar, "", now); err == nil {
		t.Error("declined without why")
	}
	if err := a.Uphold(sc, dean, "", now); err == nil {
		t.Error("upheld before the Dean has it")
	}
	if err := a.Send(registrar, now); err != nil || a.Status != AppealAtDean {
		t.Fatalf("send: %v", err)
	}
	if err := a.Assign(sc, lecturer, dean, today, true, "", today, now); !errors.Is(err, ErrOwnScript) {
		t.Errorf("the course's marker as second marker: %v", err)
	}
	if err := a.Assign(sc, marker, dean, today.AddDate(0, 0, -1), true, "", today, now); err == nil {
		t.Error("a date in the past")
	}
	if err := a.Assign(sc, marker, dean, today.AddDate(0, 0, 7), true, "Q4 on the extra sheet", today, now); err != nil ||
		a.Status != AppealSecondMarking {
		t.Fatalf("assign: %v", err)
	}
	if err := a.Mark(sc, dean, 380, now); !errors.Is(err, ErrNotMarker) {
		t.Errorf("someone else marks: %v", err)
	}
	if err := a.Mark(sc, marker, 701, now); err == nil {
		t.Error("over the exam's maximum")
	}
	if err := a.Mark(sc, marker, 380, now); err != nil || a.Status != AppealAtDean || *a.SecondTotal != 560 {
		t.Fatalf("mark: %v %v", err, a.SecondTotal)
	}
	if err := a.Change(sc, lecturer, 560, Grade{Letter: "C+"}, "re-marked", now); !errors.Is(err, ErrOwnScript) {
		t.Errorf("a Dean who marked the course: %v", err)
	}
	if err := a.Change(sc, dean, 440, Grade{Letter: "D"}, "same", now); !errors.Is(err, ErrSameGrade) {
		t.Errorf("same mark: %v", err)
	}
	if err := a.Change(sc, dean, 560, Grade{Letter: "C+"}, " ", now); err == nil {
		t.Error("changed without why")
	}
	if err := a.Change(sc, dean, 560, Grade{Letter: "C+"}, "Q4 marked by the second marker", now); err != nil ||
		a.Status != AppealChanged || *a.NewTotal != 560 || a.NewGrade != "C+" {
		t.Fatalf("change: %v", err)
	}
}

// A changed grade rewrites the semester: CSC301 from D (44) to C+ (56) passes; the GPA and the
// outcome follow, unless the jury had decided otherwise.
func TestRegrade(t *testing.T) {
	line, off := published()
	r := StudentResult{Student: Student{ID: line.StudentID}, Courses: line.Courses, Attempted: 12, Earned: 6, Proposal: OutcomeResit,
		Outcome: OutcomeResit}
	g := 2.0
	r.GPA = &g
	after := Regrade(lmd(), r, off, 560)
	if after.Outcome != OutcomePass || after.Earned != 12 || after.GPA == nil || *after.GPA != 2.75 {
		t.Fatalf("regraded: %s earned %d gpa %v", after.Outcome, after.Earned, after.GPA)
	}
	if c := after.Courses[0]; c.Letter != "C+" || c.Outcome != CoursePassed || *c.Total != 560 {
		t.Errorf("course: %+v", c)
	}
	jury := uuid.New()
	r.Outcome, r.DecidedBy, r.Reason = OutcomeRepeat, &jury, "Absent from the resit session"
	if after := Regrade(lmd(), r, off, 560); after.Outcome != OutcomeRepeat || after.Proposal != OutcomePass || after.DecidedBy == nil {
		t.Errorf("the jury's decision stands: %s / %s", after.Outcome, after.Proposal)
	}
}
