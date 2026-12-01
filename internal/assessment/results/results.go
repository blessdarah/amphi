// Package results is M15 Deliberations & results, A-20 Jury and publication: a jury
// deliberates on a cohort's approved marks, the president signs the minutes, and the Registrar
// publishes the results to the students.
package results

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Status of a deliberation.
type Status string

const (
	StatusOpen      Status = "open"      // the jury works through the sheet
	StatusSigned    Status = "signed"    // the president signed the minutes: the results are frozen
	StatusPublished Status = "published" // the students see them
)

// Outcome is what a semester comes to for a student: the system's proposal, or the jury's.
type Outcome string

const (
	OutcomePass        Outcome = "pass"        // every course passed
	OutcomeCompensated Outcome = "compensated" // passed, some courses by compensation (BR-ASSESS-004)
	OutcomeResit       Outcome = "resit"       // failed courses, each of which may be resat (BR-ASSESS-005)
	OutcomeRepeat      Outcome = "repeat"      // a failed course that can't be resat
	OutcomeDeferred    Outcome = "deferred"    // a course without a total (excused): decided later
)

// Outcomes in the order a page offers them.
var Outcomes = []Outcome{OutcomePass, OutcomeCompensated, OutcomeResit, OutcomeRepeat, OutcomeDeferred}

func (o Outcome) Valid() bool { return slices.Contains(Outcomes, o) }

// Course outcomes: a course line's result.
const (
	CoursePassed      = "passed"
	CourseCompensated = "compensated"
	CourseFailed      = "failed"
	CourseDeferred    = "deferred" // excused, or no total
)

// Borderline reasons: why the jury should look at a student first (A-20 "borderline list").
const (
	NearPass  = "near_pass"  // a failed course within NearPassMarks of the pass mark
	NearGPA   = "near_gpa"   // compensation missed by a GPA within NearGPAPoints of the minimum
	OverLimit = "over_limit" // compensation missed by one course too many
)

const (
	NearPassMarks = 2
	NearGPAPoints = 0.10
	MaxMembers    = 15
	MaxReason     = 1000
	MaxMinutes    = 5000
)

// Member of a jury.
type Member struct {
	UserID    uuid.UUID
	President bool
}

// Decision is an outcome the jury set apart from the proposal, with why and by whom (BR-ASSESS-013).
type Decision struct {
	StudentID uuid.UUID
	Outcome   Outcome
	Reason    string
	By        uuid.UUID
	At        time.Time
}

// Deliberation is the jury of one cohort: a semester's registered students of one programme and level.
type Deliberation struct {
	ID, SemesterID, ProgrammeID, FacultyID uuid.UUID
	Level                                  int
	Status                                 Status
	EndsOn                                 time.Time // the jury's last day (BR-ACCESS-004)
	ConvenedBy                             uuid.UUID
	ConvenedAt                             time.Time
	Minutes                                string
	SignedBy, PublishedBy                  *uuid.UUID
	SignedAt, PublishedAt                  *time.Time
	Members                                []Member
	Decisions                              []Decision
	Results                                []StudentResult // frozen at signing; empty while open
	Version                                int
	CreatedAt, UpdatedAt                   time.Time
}

// President is the jury's president.
func (d Deliberation) President() uuid.UUID {
	for _, m := range d.Members {
		if m.President {
			return m.UserID
		}
	}
	return uuid.Nil
}

// Sits reports whether user is on the jury on day (a date): membership ends after EndsOn.
func (d Deliberation) Sits(user uuid.UUID, day time.Time) bool {
	if day.After(d.EndsOn) {
		return false
	}
	return slices.ContainsFunc(d.Members, func(m Member) bool { return m.UserID == user })
}

var (
	ErrNotFound       = apperr.NotFound("results.not_found")
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
	ErrConvened       = apperr.Conflict("results.already_convened")                // the cohort has its deliberation
	ErrNotReady       = apperr.Conflict("results.sheets_not_approved")             // BR-ASSESS-012
	ErrNoCohort       = apperr.NotFound("results.no_cohort")                       // nobody is registered
	ErrNoRules        = apperr.Conflict("results.no_rules")                        // no academic rules in force (A-08)
	ErrNotJury        = &apperr.Error{Code: "results.not_jury", Status: 403}       // not on the jury, or no longer (BR-ACCESS-004)
	ErrNotPresident   = &apperr.Error{Code: "results.not_president", Status: 403}  // only the president signs
	ErrOwnApproval    = &apperr.Error{Code: "results.own_approval", Status: 403}   // BR-ACCESS-002
	ErrUnknownStudent = apperr.NotFound("results.unknown_student")                 // not in the cohort
	ErrUnknownMember  = &apperr.Error{Code: "results.unknown_member", Status: 422} // not active staff
)

// ErrorCodes are this package's error codes (the i18n catalogue has a message for each).
var ErrorCodes = []string{"results.not_found", "results.already_convened", "results.sheets_not_approved", "results.no_cohort",
	"results.no_rules", "results.not_jury", "results.not_president", "results.own_approval", "results.unknown_student",
	"results.unknown_member", "results.wrong_status",
	"appeals.not_found", "appeals.not_published", "appeals.window_closed", "appeals.already_open", "appeals.no_grade", "appeals.own_script",
	"appeals.not_marker", "appeals.marker_not_staff", "appeals.same_total", "appeals.no_rules", "appeals.wrong_status",
	"appeals.reason_required", "appeals.decision_reason_required",
	"resits.not_found", "resits.not_on_list", "resits.already_open", "resits.not_lecturer", "resits.own_marks", "resits.incomplete",
	"resits.wrong_status", "resits.unknown_student", "resits.out_of_range", "resits.comment_required", "resits.no_rules"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have Status, need Status) error {
	return &apperr.Error{Code: "results.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": []Status{need}}}
}

// NewJury checks a jury before it is convened: one president among up to MaxMembers people,
// each once, sitting until a day after today.
func NewJury(president uuid.UUID, members []uuid.UUID, endsOn, today time.Time) ([]Member, error) {
	if president == uuid.Nil {
		return nil, invalid("president", "required")
	}
	if !endsOn.After(today) {
		return nil, invalid("endsOn", "after_today")
	}
	out := []Member{{UserID: president, President: true}}
	for _, m := range members {
		if m == uuid.Nil || slices.ContainsFunc(out, func(x Member) bool { return x.UserID == m }) {
			continue
		}
		out = append(out, Member{UserID: m})
	}
	if len(out) > MaxMembers {
		return nil, invalid("members", "max")
	}
	return out, nil
}

// Decide sets a student's outcome. The proposal itself clears any decision; anything else needs
// a reason (BR-ASSESS-013). The jury never changes marks: only the outcome.
func (d *Deliberation) Decide(student uuid.UUID, proposal, outcome Outcome, reason string, by uuid.UUID, now time.Time) error {
	if d.Status != StatusOpen {
		return wrongStatus(d.Status, StatusOpen)
	}
	if !outcome.Valid() {
		return invalid("outcome", "enum")
	}
	reason = strings.TrimSpace(reason)
	d.Decisions = slices.DeleteFunc(d.Decisions, func(x Decision) bool { return x.StudentID == student })
	if outcome == proposal {
		return nil
	}
	switch {
	case reason == "":
		return invalid("reason", "required")
	case len([]rune(reason)) > MaxReason:
		return invalid("reason", "max")
	}
	d.Decisions = append(d.Decisions, Decision{StudentID: student, Outcome: outcome, Reason: reason, By: by, At: now})
	return nil
}

// Sign freezes the results and closes the deliberation for the jury.
func (d *Deliberation) Sign(by uuid.UUID, minutes string, results []StudentResult, now time.Time) error {
	if d.Status != StatusOpen {
		return wrongStatus(d.Status, StatusOpen)
	}
	minutes = strings.TrimSpace(minutes)
	if len([]rune(minutes)) > MaxMinutes {
		return invalid("minutes", "max")
	}
	d.Status, d.Minutes, d.SignedBy, d.SignedAt, d.Results = StatusSigned, minutes, &by, &now, results
	d.Version++
	d.UpdatedAt = now
	return nil
}

// Publish makes the signed results the students'.
func (d *Deliberation) Publish(by uuid.UUID, now time.Time) error {
	if d.Status != StatusSigned {
		return wrongStatus(d.Status, StatusSigned)
	}
	d.Status, d.PublishedBy, d.PublishedAt = StatusPublished, &by, &now
	d.Version++
	d.UpdatedAt = now
	return nil
}

// Sheets are the marks sheets the signed results were made from.
func (d Deliberation) Sheets() []uuid.UUID {
	var out []uuid.UUID
	for _, r := range d.Results {
		for _, c := range r.Courses {
			if c.SheetID != uuid.Nil && !slices.Contains(out, c.SheetID) {
				out = append(out, c.SheetID)
			}
		}
	}
	return out
}

// ---------- computing the results ----------

// Grade is a course total graded under the academic rules (A-08).
type Grade struct {
	Letter  string
	Point   float64
	Rounded int    // the whole mark the grade was read from
	Outcome string // passed, compensable, failed
	Resit   bool   // the grade may resit
}

// Policy is what the academic rules in force say about a cohort's results (A-08).
type Policy struct {
	Grade         func(tenths int) (Grade, bool)
	PassMark      int
	MinGPA        float64
	MaxCourses    int // courses that may be compensated in a semester; 0: none
	RoundGPA      func(float64) float64
	ResitFee      int64     // per course, in the school's currency (BR-ASSESS-005)
	ResitCap      string    // the highest grade a resit gives; "": no cap
	ResitCapTotal *int      // the cap grade's lowest mark, tenths; nil: no cap
	ResitMode     ResitMode // what a resit replaces
}

// Student is a cohort member.
type Student struct {
	ID        uuid.UUID
	Matricule string
	Name      string
}

// Line is one course a student is registered on.
type Line struct {
	StudentID, OfferingID uuid.UUID
	Credits               int
}

// Course is an offering of the cohort, as the sheet shows it.
type Course struct {
	OfferingID, CourseID uuid.UUID
	CourseCode, Group    string
	TitleEN, TitleFR     string
	Credits              int
}

// Sheet is an offering's marks: its status, who approved it, and the cohort's totals.
type Sheet struct {
	SheetID    uuid.UUID
	OfferingID uuid.UUID
	Status     string // the marks sheet's status; approved is final
	Approvers  []uuid.UUID
	Totals     map[uuid.UUID]int // tenths
	Excused    map[uuid.UUID]bool
}

func (s Sheet) Approved() bool { return s.Status == "approved" }

// CourseResult is one course line of a student's results.
type CourseResult struct {
	OfferingID uuid.UUID `json:"offeringId"`
	SheetID    uuid.UUID `json:"sheetId"`
	CourseCode string    `json:"courseCode"`
	Credits    int       `json:"credits"`
	Total      *int      `json:"total,omitempty"` // tenths out of 1000
	Letter     string    `json:"letter,omitempty"`
	Point      *float64  `json:"point,omitempty"`
	Outcome    string    `json:"outcome"` // passed, compensated, failed, deferred
	Resit      bool      `json:"resit,omitempty"`
}

// StudentResult is one line of the deliberation sheet.
type StudentResult struct {
	Student
	Courses    []CourseResult
	Attempted  int      // credits registered
	Earned     int      // credits passed or compensated
	GPA        *float64 // over the graded courses; nil: none graded
	Proposal   Outcome
	Borderline []string
	Outcome    Outcome // the jury's when it decided, else the proposal
	Reason     string
	DecidedBy  *uuid.UUID
}

// Compute works out each student's results from the approved sheets under the rules, and
// applies the jury's decisions. Students come out in their given order; their courses in
// course-code order.
func Compute(p Policy, students []Student, lines []Line, courses map[uuid.UUID]Course, sheets map[uuid.UUID]Sheet, decisions []Decision) []StudentResult {
	byStudent := map[uuid.UUID][]Line{}
	for _, l := range lines {
		byStudent[l.StudentID] = append(byStudent[l.StudentID], l)
	}
	decided := map[uuid.UUID]Decision{}
	for _, d := range decisions {
		decided[d.StudentID] = d
	}
	out := make([]StudentResult, 0, len(students))
	for _, st := range students {
		r := compute(p, st, byStudent[st.ID], courses, sheets)
		r.Outcome = r.Proposal
		if d, ok := decided[st.ID]; ok {
			by := d.By
			r.Outcome, r.Reason, r.DecidedBy = d.Outcome, d.Reason, &by
		}
		out = append(out, r)
	}
	return out
}

func compute(p Policy, st Student, lines []Line, courses map[uuid.UUID]Course, sheets map[uuid.UUID]Sheet) StudentResult {
	r := StudentResult{Student: st}
	var points float64
	var graded int
	var compensable, near []int // indexes into r.Courses
	deferred, failedNoResit, failed := false, false, 0
	for _, l := range lines {
		sh := sheets[l.OfferingID]
		c := CourseResult{OfferingID: l.OfferingID, SheetID: sh.SheetID, CourseCode: courses[l.OfferingID].CourseCode, Credits: l.Credits,
			Outcome: CourseDeferred}
		r.Attempted += l.Credits
		total, ok := sh.Totals[st.ID]
		if ok && !sh.Excused[st.ID] {
			t := total
			c.Total = &t
			if g, has := p.Grade(total); has {
				pt := g.Point
				c.Letter, c.Point, c.Resit = g.Letter, &pt, g.Resit
				points += g.Point * float64(l.Credits)
				graded += l.Credits
				switch g.Outcome {
				case "passed":
					c.Outcome = CoursePassed
				case "compensable":
					c.Outcome = CourseFailed
					compensable = append(compensable, len(r.Courses))
				default:
					c.Outcome = CourseFailed
				}
				if c.Outcome == CourseFailed && g.Rounded < p.PassMark && g.Rounded >= p.PassMark-NearPassMarks {
					near = append(near, len(r.Courses))
				}
			}
		}
		if c.Outcome == CourseDeferred {
			deferred = true
		}
		r.Courses = append(r.Courses, c)
	}
	if graded > 0 {
		g := p.RoundGPA(points / float64(graded))
		r.GPA = &g
	}
	// Compensation (BR-ASSESS-004): every compensable course is carried when the semester GPA
	// reaches the minimum and there are no more of them than the rules allow.
	if n := len(compensable); n > 0 && r.GPA != nil {
		gpaOK := *r.GPA >= p.MinGPA
		countOK := n <= p.MaxCourses
		if gpaOK && countOK {
			for _, i := range compensable {
				r.Courses[i].Outcome = CourseCompensated
			}
		} else {
			if !gpaOK && countOK && *r.GPA >= p.MinGPA-NearGPAPoints-1e-9 {
				addReason(&r, NearGPA)
			}
			if gpaOK && n == p.MaxCourses+1 && p.MaxCourses > 0 {
				addReason(&r, OverLimit)
			}
		}
	}
	for _, i := range near { // still failed once compensation is applied
		if r.Courses[i].Outcome == CourseFailed {
			addReason(&r, NearPass)
		}
	}
	compensated := false
	for _, c := range r.Courses {
		switch c.Outcome {
		case CoursePassed:
			r.Earned += c.Credits
		case CourseCompensated:
			r.Earned += c.Credits
			compensated = true
		case CourseFailed:
			failed++
			if !c.Resit {
				failedNoResit = true
			}
		}
	}
	slices.SortFunc(r.Courses, func(a, b CourseResult) int { return strings.Compare(a.CourseCode, b.CourseCode) })
	switch {
	case deferred:
		r.Proposal = OutcomeDeferred
	case failedNoResit:
		r.Proposal = OutcomeRepeat
	case failed > 0:
		r.Proposal = OutcomeResit
	case compensated:
		r.Proposal = OutcomeCompensated
	default:
		r.Proposal = OutcomePass
	}
	return r
}

func addReason(r *StudentResult, why string) {
	if !slices.Contains(r.Borderline, why) {
		r.Borderline = append(r.Borderline, why)
	}
}

// RoundTo rounds a GPA to some decimals, half up or truncated.
func RoundTo(decimals int, truncate bool) func(float64) float64 {
	f := math.Pow(10, float64(decimals))
	return func(x float64) float64 {
		if truncate {
			return math.Floor(x*f+1e-9) / f
		}
		return math.Floor(x*f+0.5+1e-9) / f
	}
}

// Readiness is whether a cohort's sheets let a jury sit (BR-ASSESS-012): every offering its
// students are registered on has an approved sheet.
type Readiness struct {
	Courses  []CourseStatus
	Approved int
}

// CourseStatus is where one offering's marks are.
type CourseStatus struct {
	Course
	SheetID  uuid.UUID
	Status   string // not_started, draft, at_hod, at_dean, approved
	Students int
}

func (r Readiness) Ready() bool { return len(r.Courses) > 0 && r.Approved == len(r.Courses) }

// Ready works out a cohort's readiness, courses in code order.
func Ready(lines []Line, courses map[uuid.UUID]Course, sheets map[uuid.UUID]Sheet) Readiness {
	count := map[uuid.UUID]int{}
	for _, l := range lines {
		count[l.OfferingID]++
	}
	var r Readiness
	for id, n := range count {
		cs := CourseStatus{Course: courses[id], Status: "not_started", Students: n}
		cs.OfferingID = id
		if sh, ok := sheets[id]; ok {
			cs.SheetID, cs.Status = sh.SheetID, sh.Status
			if sh.Approved() {
				r.Approved++
			}
		}
		r.Courses = append(r.Courses, cs)
	}
	slices.SortFunc(r.Courses, func(a, b CourseStatus) int {
		if c := strings.Compare(a.CourseCode, b.CourseCode); c != 0 {
			return c
		}
		return strings.Compare(a.Group, b.Group)
	})
	return r
}
