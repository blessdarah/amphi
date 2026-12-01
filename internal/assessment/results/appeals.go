package results

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Grade appeals (Admin Flows A-21, Paper P5-21): a student appeals one published course grade.
// The Registry records it within the window after publication (BR-ASSESS-014) and sends it to
// the Dean, or declines it. The Dean upholds the grade, changes it, or first asks a second
// marker, who is never one of the course's markers (BR-ACCESS-001), and who re-marks the exam;
// the CA stands. A change rewrites the student's published semester; every decision on a grade
// is logged and never edited.

// AppealStatus is where an appeal is.
type AppealStatus string

const (
	AppealFiled         AppealStatus = "filed"          // recorded by the Registry: it sends it on, or declines it
	AppealAtDean        AppealStatus = "at_dean"        // the Dean decides, or asks for a second marking
	AppealSecondMarking AppealStatus = "second_marking" // with the second marker
	AppealUpheld        AppealStatus = "upheld"         // the published grade stands
	AppealChanged       AppealStatus = "changed"        // the grade changed: the results were rewritten
	AppealDeclined      AppealStatus = "declined"       // not receivable (the Registry)
)

// AppealStatuses: every status, in queue order.
var AppealStatuses = []AppealStatus{AppealFiled, AppealAtDean, AppealSecondMarking, AppealUpheld, AppealChanged, AppealDeclined}

// Open: the appeal is still being handled.
func (s AppealStatus) Open() bool {
	return s == AppealFiled || s == AppealAtDean || s == AppealSecondMarking
}

// AppealDays is how long after publication a grade may be appealed (BR-ASSESS-014, to confirm:
// set per institution in the academic rules once agreed).
const AppealDays = 14

const (
	MaxAppealReason = 2000
	MaxMarkerNote   = 1000
	MaxDecision     = 1000
)

// Appeal is one student's appeal against one published course grade.
type Appeal struct {
	ID, StudentID, DeliberationID, SemesterID, FacultyID, OfferingID, SheetID uuid.UUID
	Reference, CourseCode                                                     string
	PublishedTotal                                                            int // tenths
	PublishedGrade                                                            string
	Reason                                                                    string // the student's
	Status                                                                    AppealStatus
	FiledBy                                                                   uuid.UUID
	FiledAt                                                                   time.Time
	SentBy                                                                    *uuid.UUID
	SentAt                                                                    *time.Time
	MarkerID                                                                  *uuid.UUID
	MarkBy                                                                    *time.Time
	Blind                                                                     bool
	MarkerNote                                                                string
	AssignedBy                                                                *uuid.UUID
	AssignedAt                                                                *time.Time
	SecondExam, SecondTotal                                                   *int // tenths
	MarkedAt                                                                  *time.Time
	DecidedBy                                                                 *uuid.UUID
	DecidedAt                                                                 *time.Time
	NewTotal                                                                  *int
	NewGrade                                                                  string
	Decision                                                                  string // why it was upheld, changed or declined
	Version                                                                   int
	CreatedAt, UpdatedAt                                                      time.Time
}

// Script is what the marks sheet says of one student's course: the CA that stands, the exam,
// and who marked it (never a second marker, BR-ACCESS-001).
type Script struct {
	SheetID  uuid.UUID
	CA       int  // tenths
	Exam     *int // tenths; nil: absent or excused
	ExamMax  int  // tenths
	Entrants []uuid.UUID
}

// Marked: the user entered marks on the sheet.
func (s Script) Marked(user uuid.UUID) bool { return slices.Contains(s.Entrants, user) }

var (
	ErrAppealNotFound = apperr.NotFound("appeals.not_found")
	ErrNotPublished   = apperr.NotFound("appeals.not_published")                 // no published grade for this student and course
	ErrAppealClosed   = apperr.Conflict("appeals.window_closed")                 // BR-ASSESS-014
	ErrAppealOpen     = apperr.Conflict("appeals.already_open")                  // one appeal in progress per course
	ErrNoGrade        = apperr.Conflict("appeals.no_grade")                      // a deferred course has no grade to appeal
	ErrOwnScript      = &apperr.Error{Code: "appeals.own_script", Status: 403}   // a marker of the course (BR-ACCESS-001)
	ErrNotMarker      = &apperr.Error{Code: "appeals.not_marker", Status: 403}   // only the second marker marks
	ErrMarkerNotStaff = apperr.Invalid("appeals.marker_not_staff", nil)          // the marker is active staff
	ErrSameGrade      = apperr.Invalid("appeals.same_total", nil)                // a change changes the mark
	ErrNoPolicy       = apperr.Conflict("appeals.no_rules")                      // no academic rules to grade the new mark
	ErrAppealStatus   = &apperr.Error{Code: "appeals.wrong_status", Status: 409} // see wrongAppealStatus
	errAppealReason   = apperr.Invalid("appeals.reason_required", nil)           // the student's reason
	errDecisionReason = apperr.Invalid("appeals.decision_reason_required", nil)  // why the Dean changes it or the Registry declines it
)

func wrongAppealStatus(have AppealStatus, need ...AppealStatus) error {
	return &apperr.Error{Code: ErrAppealStatus.Code, Status: 409, Params: map[string]any{"status": have, "allowed": need}}
}

// AppealReference: "APL-2027-000031".
func AppealReference(year, n int) string { return fmt.Sprintf("APL-%d-%06d", year, n) }

// NewAppeal records a student's appeal against a published course grade, within the window
// after publication (BR-ASSESS-014).
func NewAppeal(line PublishedLine, offering uuid.UUID, publishedAt time.Time, reason string, by uuid.UUID, now time.Time) (Appeal, error) {
	i := slices.IndexFunc(line.Courses, func(c CourseResult) bool { return c.OfferingID == offering })
	if i < 0 {
		return Appeal{}, ErrNotPublished
	}
	c := line.Courses[i]
	if c.Total == nil || c.Letter == "" {
		return Appeal{}, ErrNoGrade
	}
	if now.After(publishedAt.AddDate(0, 0, AppealDays)) {
		return Appeal{}, ErrAppealClosed
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > MaxAppealReason {
		return Appeal{}, errAppealReason
	}
	return Appeal{ID: uuid.New(), StudentID: line.StudentID, DeliberationID: line.DeliberationID, FacultyID: line.FacultyID,
		OfferingID: offering, SheetID: c.SheetID, CourseCode: c.CourseCode, PublishedTotal: *c.Total, PublishedGrade: c.Letter,
		Reason: reason, Status: AppealFiled, FiledBy: by, FiledAt: now, Blind: true, Version: 1, CreatedAt: now, UpdatedAt: now}, nil
}

// Send: the Registry passes the appeal to the Dean.
func (a *Appeal) Send(by uuid.UUID, now time.Time) error {
	if a.Status != AppealFiled {
		return wrongAppealStatus(a.Status, AppealFiled)
	}
	a.Status, a.SentBy, a.SentAt = AppealAtDean, &by, &now
	return nil
}

// Decline: the Registry turns down an appeal it can't receive, with why.
func (a *Appeal) Decline(by uuid.UUID, why string, now time.Time) error {
	if a.Status != AppealFiled {
		return wrongAppealStatus(a.Status, AppealFiled)
	}
	why = strings.TrimSpace(why)
	if why == "" || len([]rune(why)) > MaxDecision {
		return errDecisionReason
	}
	a.Status, a.DecidedBy, a.DecidedAt, a.Decision = AppealDeclined, &by, &now, why
	return nil
}

// Assign: the Dean asks a second marker to re-mark the exam by a date. The marker is never one
// of the course's markers (BR-ACCESS-001), nor the Dean.
func (a *Appeal) Assign(sc Script, marker, by uuid.UUID, markBy time.Time, blind bool, note string, today, now time.Time) error {
	if a.Status != AppealAtDean {
		return wrongAppealStatus(a.Status, AppealAtDean)
	}
	switch {
	case sc.Marked(marker):
		return ErrOwnScript
	case marker == by:
		return invalid("markerId", "someone other than you")
	case markBy.Before(today):
		return invalid("markBy", "today or later")
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > MaxMarkerNote {
		return invalid("note", "at most 1000 characters")
	}
	a.Status, a.MarkerID, a.MarkBy, a.Blind, a.MarkerNote = AppealSecondMarking, &marker, &markBy, blind, note
	a.AssignedBy, a.AssignedAt = &by, &now
	a.SecondExam, a.SecondTotal, a.MarkedAt = nil, nil, nil
	return nil
}

// Mark: the second marker's exam mark; with the CA that stands, the course mark the Dean sees.
func (a *Appeal) Mark(sc Script, by uuid.UUID, exam int, now time.Time) error {
	if a.Status != AppealSecondMarking {
		return wrongAppealStatus(a.Status, AppealSecondMarking)
	}
	if a.MarkerID == nil || *a.MarkerID != by {
		return ErrNotMarker
	}
	if exam < 0 || exam > sc.ExamMax {
		return invalid("exam", fmt.Sprintf("0 to %d tenths", sc.ExamMax))
	}
	total := sc.CA + exam
	a.Status, a.SecondExam, a.SecondTotal, a.MarkedAt = AppealAtDean, &exam, &total, &now
	return nil
}

// Uphold: the Dean confirms the published grade.
func (a *Appeal) Uphold(sc Script, by uuid.UUID, why string, now time.Time) error {
	if err := a.deciding(sc, by); err != nil {
		return err
	}
	why = strings.TrimSpace(why)
	if len([]rune(why)) > MaxDecision {
		return invalid("reason", "at most 1000 characters")
	}
	a.Status, a.DecidedBy, a.DecidedAt, a.Decision = AppealUpheld, &by, &now, why
	return nil
}

// Change: the Dean sets a new course mark, graded under the rules, with why (it goes in the log).
func (a *Appeal) Change(sc Script, by uuid.UUID, total int, g Grade, why string, now time.Time) error {
	if err := a.deciding(sc, by); err != nil {
		return err
	}
	if total < 0 || total > 1000 {
		return invalid("total", "0 to 1000 tenths")
	}
	if total == a.PublishedTotal {
		return ErrSameGrade
	}
	why = strings.TrimSpace(why)
	if why == "" || len([]rune(why)) > MaxDecision {
		return errDecisionReason
	}
	a.Status, a.DecidedBy, a.DecidedAt, a.Decision = AppealChanged, &by, &now, why
	a.NewTotal, a.NewGrade = &total, g.Letter
	return nil
}

func (a Appeal) deciding(sc Script, by uuid.UUID) error {
	if a.Status != AppealAtDean {
		return wrongAppealStatus(a.Status, AppealAtDean)
	}
	if sc.Marked(by) {
		return ErrOwnScript
	}
	return nil
}

// ---------- rewriting a published result ----------

// Regrade recomputes a student's published semester with one course's new total, under the
// rules. The jury's decision stands where it departed from the proposal (BR-ASSESS-013);
// otherwise the outcome follows the new proposal.
func Regrade(p Policy, r StudentResult, offering uuid.UUID, total int) StudentResult {
	lines := make([]Line, 0, len(r.Courses))
	courses := map[uuid.UUID]Course{}
	sheets := map[uuid.UUID]Sheet{}
	for _, c := range r.Courses {
		lines = append(lines, Line{StudentID: r.ID, OfferingID: c.OfferingID, Credits: c.Credits})
		courses[c.OfferingID] = Course{OfferingID: c.OfferingID, CourseCode: c.CourseCode, Credits: c.Credits}
		sh := Sheet{SheetID: c.SheetID, OfferingID: c.OfferingID, Status: "approved", Totals: map[uuid.UUID]int{}, Excused: map[uuid.UUID]bool{}}
		switch {
		case c.OfferingID == offering:
			sh.Totals[r.ID] = total
		case c.Total != nil:
			sh.Totals[r.ID] = *c.Total
		}
		sheets[c.OfferingID] = sh
	}
	out := compute(p, r.Student, lines, courses, sheets)
	out.Outcome, out.Reason, out.DecidedBy = out.Proposal, r.Reason, r.DecidedBy
	if r.DecidedBy != nil {
		out.Outcome = r.Outcome
	}
	return out
}

// GradeChange is one line of the log of grades changed or confirmed after publication.
type GradeChange struct {
	ID, StudentID, DeliberationID, SemesterID, FacultyID, OfferingID uuid.UUID
	CourseCode                                                       string
	Kind                                                             string // changed, upheld
	AppealID                                                         *uuid.UUID
	FromTotal, ToTotal                                               int
	FromGrade, ToGrade                                               string
	FromGPA, ToGPA                                                   *float64
	FromOutcome, ToOutcome                                           Outcome
	Reason                                                           string
	DecidedBy                                                        uuid.UUID
	DecidedAt                                                        time.Time
}
