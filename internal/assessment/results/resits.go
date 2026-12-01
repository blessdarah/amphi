package results

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Resit marks (Admin Flows A-21, Paper P5-21 resit marks entry): one resit sheet per course on a
// semester's resit list (BR-ASSESS-005). Its students are frozen from the published results when
// it opens. The course's lecturers enter each resit mark, or ABS (the first mark stands), and
// submit it; the HOD approves it or returns it, never someone who entered a mark (BR-ACCESS-001).
// The mark recorded is capped at the lowest mark of the rules' cap grade (78 → C · 50; 46 stays
// 46). Approval records it in the student's published semester, as a grade change.

// ResitStatus is where a resit sheet is.
type ResitStatus string

const (
	ResitDraft     ResitStatus = "draft"     // the lecturers enter marks
	ResitSubmitted ResitStatus = "submitted" // with the HOD
	ResitApproved  ResitStatus = "approved"  // recorded in the published results
)

// ResitMode is what a resit replaces (the academic rules, A-08).
type ResitMode string

const (
	ResitReplacesExam ResitMode = "replace_exam" // the CA is carried over; the resit takes the exam's place
	ResitReplacesMark ResitMode = "replace_mark" // the resit mark is the course mark
)

const MaxReturnComment = 2000

// ResitSheet is one course's resit marks.
type ResitSheet struct {
	ID, SemesterID, OfferingID, DepartmentID, FacultyID uuid.UUID
	CourseCode                                          string
	Mode                                                ResitMode
	MarkMax                                             int    // tenths: the exam's weight, or 100
	Cap                                                 string // the cap grade; "": none
	CapTotal                                            *int   // its lowest mark, tenths
	Status                                              ResitStatus
	ReturnComment                                       string
	OpenedBy                                            uuid.UUID
	SubmittedBy, ApprovedBy                             *uuid.UUID
	SubmittedAt, ApprovedAt                             *time.Time
	Lines                                               []ResitLine
	Version                                             int
	CreatedAt, UpdatedAt                                time.Time
}

// ResitLine is one student's resit.
type ResitLine struct {
	StudentID  uuid.UUID
	FirstTotal int // tenths, as published
	FirstGrade string
	CA         int  // tenths, carried over when the resit replaces the exam
	Mark       *int // tenths, as entered
	Absent     bool // ABS: the first mark stands
	EnteredBy  *uuid.UUID
	EnteredAt  *time.Time
}

// Entered: a mark or ABS is in.
func (l ResitLine) Entered() bool { return l.Mark != nil || l.Absent }

// ResitEntry is one mark as entered: Mark, or Absent.
type ResitEntry struct {
	Student uuid.UUID
	Mark    *int // tenths
	Absent  bool
}

var (
	ErrResitNotFound    = apperr.NotFound("resits.not_found")
	ErrNotOnResitList   = apperr.NotFound("resits.not_on_list")                   // nobody resits this course this semester
	ErrResitOpen        = apperr.Conflict("resits.already_open")                  // the course has its resit sheet
	ErrResitNotLecturer = &apperr.Error{Code: "resits.not_lecturer", Status: 403} // only the course's lecturers enter marks
	ErrResitOwnMarks    = &apperr.Error{Code: "resits.own_marks", Status: 403}    // BR-ACCESS-001
	ErrResitIncomplete  = apperr.Conflict("resits.incomplete")                    // a student has no mark and isn't ABS
	ErrResitStatus      = &apperr.Error{Code: "resits.wrong_status", Status: 409} // see wrongResitStatus
	ErrResitStudent     = apperr.Invalid("resits.unknown_student", nil)           // not on the sheet
	errResitRange       = apperr.Invalid("resits.out_of_range", nil)              // 0 to the sheet's maximum
	errResitComment     = apperr.Invalid("resits.comment_required", nil)          // a return says why
	ErrResitNoRules     = apperr.Conflict("resits.no_rules")                      // no academic rules to grade the marks
)

func wrongResitStatus(have ResitStatus, need ResitStatus) error {
	return &apperr.Error{Code: ErrResitStatus.Code, Status: 409, Params: map[string]any{"status": have, "allowed": []ResitStatus{need}}}
}

// NewResitSheet opens a course's resit sheet with the students who resit it.
func NewResitSheet(c ResitCourse, semester, department uuid.UUID, mode ResitMode, examMax int, capTotal *int, lines []ResitLine,
	by uuid.UUID, now time.Time) ResitSheet {
	max := 1000
	if mode == ResitReplacesExam {
		max = examMax
	} else {
		mode = ResitReplacesMark
	}
	return ResitSheet{ID: uuid.New(), SemesterID: semester, OfferingID: c.OfferingID, DepartmentID: department, FacultyID: c.FacultyID,
		CourseCode: c.CourseCode, Mode: mode, MarkMax: max, Cap: c.Cap, CapTotal: capTotal, Status: ResitDraft, OpenedBy: by, Lines: lines,
		Version: 1, CreatedAt: now, UpdatedAt: now}
}

// Enter records marks on a draft: each one in range, for a student on the sheet.
func (s *ResitSheet) Enter(entries []ResitEntry, by uuid.UUID, now time.Time) error {
	if s.Status != ResitDraft {
		return wrongResitStatus(s.Status, ResitDraft)
	}
	for _, e := range entries {
		i := slices.IndexFunc(s.Lines, func(l ResitLine) bool { return l.StudentID == e.Student })
		if i < 0 {
			return ErrResitStudent
		}
		if e.Mark != nil && (*e.Mark < 0 || *e.Mark > s.MarkMax) {
			return errResitRange
		}
		l := &s.Lines[i]
		l.Mark, l.Absent, l.EnteredBy, l.EnteredAt = nil, e.Absent, &by, &now
		if !e.Absent && e.Mark != nil {
			m := *e.Mark
			l.Mark = &m
		}
		if !l.Entered() { // cleared
			l.EnteredBy, l.EnteredAt = nil, nil
		}
	}
	return nil
}

// Submit sends a complete draft to the HOD.
func (s *ResitSheet) Submit(by uuid.UUID, now time.Time) error {
	if s.Status != ResitDraft {
		return wrongResitStatus(s.Status, ResitDraft)
	}
	for _, l := range s.Lines {
		if !l.Entered() {
			return ErrResitIncomplete
		}
	}
	s.Status, s.SubmittedBy, s.SubmittedAt, s.ReturnComment = ResitSubmitted, &by, &now, ""
	return nil
}

// Return sends a submitted sheet back to its lecturers, with why.
func (s *ResitSheet) Return(by uuid.UUID, comment string, now time.Time) error {
	if s.Status != ResitSubmitted {
		return wrongResitStatus(s.Status, ResitSubmitted)
	}
	if s.Entered(by) {
		return ErrResitOwnMarks
	}
	comment = strings.TrimSpace(comment)
	if comment == "" || len([]rune(comment)) > MaxReturnComment {
		return errResitComment
	}
	s.Status, s.ReturnComment, s.SubmittedBy, s.SubmittedAt = ResitDraft, comment, nil, nil
	return nil
}

// Approve: the HOD, never someone who entered a mark (BR-ACCESS-001).
func (s *ResitSheet) Approve(by uuid.UUID, now time.Time) error {
	if s.Status != ResitSubmitted {
		return wrongResitStatus(s.Status, ResitSubmitted)
	}
	if s.Entered(by) {
		return ErrResitOwnMarks
	}
	s.Status, s.ApprovedBy, s.ApprovedAt = ResitApproved, &by, &now
	return nil
}

// Entered: the user entered a mark on the sheet.
func (s ResitSheet) Entered(user uuid.UUID) bool {
	return slices.ContainsFunc(s.Lines, func(l ResitLine) bool { return l.EnteredBy != nil && *l.EnteredBy == user })
}

// Entrants is everyone who entered a mark.
func (s ResitSheet) Entrants() []uuid.UUID {
	var out []uuid.UUID
	for _, l := range s.Lines {
		if l.EnteredBy != nil && !slices.Contains(out, *l.EnteredBy) {
			out = append(out, *l.EnteredBy)
		}
	}
	return out
}

// Recorded is the course mark a line gives (tenths): the resit mark, plus the CA when it
// replaces the exam, capped at the cap grade's lowest mark. nil: ABS or not entered, the first
// mark stands.
func (s ResitSheet) Recorded(l ResitLine) *int {
	if l.Mark == nil || l.Absent {
		return nil
	}
	t := *l.Mark
	if s.Mode == ResitReplacesExam {
		t += l.CA
	}
	if t > 1000 {
		t = 1000
	}
	if s.CapTotal != nil && t > *s.CapTotal {
		t = *s.CapTotal
	}
	return &t
}

// Capped: the real mark was more than the cap allows.
func (s ResitSheet) Capped(l ResitLine) bool {
	r := s.Recorded(l)
	if r == nil || s.CapTotal == nil {
		return false
	}
	real := *l.Mark
	if s.Mode == ResitReplacesExam {
		real += l.CA
	}
	return real > *r
}
