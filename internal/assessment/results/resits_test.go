package results

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func intOf(n int) *int { return &n }

// resitSheet is CSC201's resit sheet, capped at C (50), with four students failed at 32, 28, 42, 21.
func resitSheet(mode ResitMode) (ResitSheet, []uuid.UUID) {
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	var lines []ResitLine
	for i, first := range []int{320, 280, 420, 210} {
		lines = append(lines, ResitLine{StudentID: ids[i], FirstTotal: first, FirstGrade: "F", CA: 150})
	}
	c := ResitCourse{Course: Course{OfferingID: uuid.New(), CourseCode: "CSC201"}, FacultyID: uuid.New(), Cap: "C"}
	return NewResitSheet(c, uuid.New(), uuid.New(), mode, 700, intOf(500), lines, uuid.New(), time.Now()), ids
}

// The cap (Paper P5-21): 78 records C · 50, 50 stays 50, 46 stays 46; ABS: the first mark stands.
func TestResitRecorded(t *testing.T) {
	sh, ids := resitSheet(ResitReplacesMark)
	lect := uuid.New()
	err := sh.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(780)}, {Student: ids[1], Mark: intOf(500)}, {Student: ids[2], Mark: intOf(460)},
		{Student: ids[3], Absent: true}}, lect, time.Now())
	if err != nil || sh.MarkMax != 1000 {
		t.Fatalf("enter: %v (max %d)", err, sh.MarkMax)
	}
	want := []*int{intOf(500), intOf(500), intOf(460), nil}
	for i, l := range sh.Lines {
		got := sh.Recorded(l)
		if (got == nil) != (want[i] == nil) || (got != nil && *got != *want[i]) {
			t.Errorf("line %d: recorded %v, want %v", i, got, want[i])
		}
	}
	if !sh.Capped(sh.Lines[0]) || sh.Capped(sh.Lines[1]) || sh.Capped(sh.Lines[3]) {
		t.Error("capped: only the 78")
	}
	// Replacing the exam: the CA (15) is carried over, the exam is out of 70.
	ex, ids := resitSheet(ResitReplacesExam)
	if err := ex.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(701)}}, lect, time.Now()); err == nil {
		t.Error("over the exam's weight")
	}
	_ = ex.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(300)}}, lect, time.Now())
	if got := ex.Recorded(ex.Lines[0]); got == nil || *got != 450 {
		t.Errorf("CA + exam: %v, want 450", got)
	}
}

func TestResitChain(t *testing.T) {
	sh, ids := resitSheet(ResitReplacesMark)
	lect, hod := uuid.New(), uuid.New()
	now := time.Now()
	if err := sh.Enter([]ResitEntry{{Student: uuid.New(), Mark: intOf(500)}}, lect, now); !errors.Is(err, ErrResitStudent) {
		t.Errorf("a student not on the sheet: %v", err)
	}
	_ = sh.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(600)}}, lect, now)
	if err := sh.Submit(lect, now); !errors.Is(err, ErrResitIncomplete) {
		t.Errorf("incomplete: %v", err)
	}
	_ = sh.Enter([]ResitEntry{{Student: ids[1], Absent: true}, {Student: ids[2], Mark: intOf(400)}, {Student: ids[3], Mark: intOf(0)}}, lect, now)
	if err := sh.Submit(lect, now); err != nil || sh.Status != ResitSubmitted {
		t.Fatalf("submit: %v", err)
	}
	if err := sh.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(700)}}, lect, now); err == nil {
		t.Error("entered once submitted")
	}
	if err := sh.Approve(lect, now); !errors.Is(err, ErrResitOwnMarks) {
		t.Errorf("the lecturer approves: %v", err)
	}
	if err := sh.Return(hod, " ", now); err == nil {
		t.Error("returned without why")
	}
	if err := sh.Return(hod, "Check line 3", now); err != nil || sh.Status != ResitDraft || sh.ReturnComment != "Check line 3" {
		t.Fatalf("return: %v", err)
	}
	_ = sh.Submit(lect, now)
	if err := sh.Approve(hod, now); err != nil || sh.Status != ResitApproved {
		t.Fatalf("approve: %v", err)
	}
}

// A HOD who teaches the course entered a mark that a lecturer then re-entered: they still can't
// approve or return the sheet (review on PR #1: the line's latest author isn't enough).
func TestResitEarlierEntrant(t *testing.T) {
	sh, ids := resitSheet(ResitReplacesMark)
	lect, hod := uuid.New(), uuid.New()
	now := time.Now()
	_ = sh.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(500)}}, hod, now)
	_ = sh.Enter([]ResitEntry{{Student: ids[0], Mark: intOf(550)}, {Student: ids[1], Absent: true}, {Student: ids[2], Absent: true},
		{Student: ids[3], Absent: true}}, lect, now)
	if err := sh.Submit(lect, now); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := sh.Approve(hod, now); !errors.Is(err, ErrResitOwnMarks) {
		t.Errorf("approve by an earlier entrant: %v", err)
	}
	if err := sh.Return(hod, "Check it", now); !errors.Is(err, ErrResitOwnMarks) {
		t.Errorf("return by an earlier entrant: %v", err)
	}
}
