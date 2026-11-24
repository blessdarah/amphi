// Package marks is M13's CA and marks entry, with the A-19 review chain (PRD Wave 2 §M13,
// Lecturer Flows L-13 to L-15, Admin Flows A-19, Paper P5-19). Each offering has one marks
// sheet: CA items marked on their own scale (Test /10, TP /10), whose maxima add up to the CA
// weight, an exam out of the exam weight, and a total out of 100 that is computed, never typed
// (BR-ASSESS-008). The offering's lecturers enter marks; on submission the sheet goes to the
// HOD, then the Dean, and nobody who entered a mark on it may approve it (BR-ACCESS-001,
// BR-ASSESS-010). Pure rules live in this file.
package marks

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Tenths is a mark in tenths: 7.5 is 75. Marks have one decimal at most, and sums stay exact.
type Tenths int

// ParseTenths reads "7.5", "7,5" or "8". More than one decimal, or not a number, is refused.
func ParseTenths(s string) (Tenths, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	whole, frac, dot := strings.Cut(s, ".")
	if whole == "" || len(frac) > 1 || (dot && frac == "") {
		return 0, false
	}
	w, err := strconv.Atoi(whole)
	if err != nil || w < 0 {
		return 0, false
	}
	f := 0
	if frac != "" {
		if f, err = strconv.Atoi(frac); err != nil {
			return 0, false
		}
	}
	return Tenths(w*10 + f), true
}

// String writes a mark with its decimal only when it has one: "8", "7.5".
func (t Tenths) String() string {
	if t%10 == 0 {
		return strconv.Itoa(int(t / 10))
	}
	return strconv.Itoa(int(t/10)) + "." + strconv.Itoa(int(t%10))
}

// Float is the mark as a number (grading).
func (t Tenths) Float() float64 { return float64(t) / 10 }

// Flag is a recorded non-mark, distinct from a blank (BR-ASSESS-009).
type Flag string

const (
	FlagAbsent  Flag = "ABS" // counts as 0
	FlagExcused Flag = "EXC" // no total: the student sits it later (the reason stays with the clinic, BR-ACCESS-005)
)

// Exam is the item code of the exam column.
const Exam = ""

// Status is where a sheet is (A-19).
type Status string

const (
	StatusDraft    Status = "draft"   // the lecturers enter marks; also after a return
	StatusAtHOD    Status = "at_hod"  // submitted: the head of the course's department approves or returns it
	StatusAtDean   Status = "at_dean" // the Dean approves or returns it
	StatusApproved Status = "approved"
)

// Stage is a step of the chain, named after who acts.
type Stage string

const (
	StageLecturer Stage = "lecturer"
	StageHOD      Stage = "hod"
	StageDean     Stage = "dean"
)

type Outcome string

const (
	OutcomeSubmitted Outcome = "submitted"
	OutcomeRouted    Outcome = "routed" // the HOD entered marks on it, so it went straight to the Dean
	OutcomeApproved  Outcome = "approved"
	OutcomeReturned  Outcome = "returned"
)

// Item is a CA column.
type Item struct {
	Code     string // TEST, TP, PROJ
	Name     string
	Max      Tenths
	Position int
}

// Cell is one mark of one student: a score or a flag.
type Cell struct {
	StudentID uuid.UUID
	Item      string // Exam for the exam
	Score     *Tenths
	Flag      Flag
	EnteredBy uuid.UUID
	EnteredAt time.Time
}

// Decision is one step of the review history.
type Decision struct {
	ID      uuid.UUID
	Stage   Stage
	Outcome Outcome
	By      *uuid.UUID
	At      time.Time
	Comment string
}

// Sheet is one offering's marks.
type Sheet struct {
	ID, OfferingID, SemesterID, CourseID, DepartmentID, FacultyID uuid.UUID
	CourseCode, Group                                             string
	CAWeight, ExamWeight                                          int // out of 100: CA /30, exam /70
	Status                                                        Status
	ReturnComment                                                 string
	SubmittedBy                                                   *uuid.UUID
	SubmittedAt, ApprovedAt                                       *time.Time
	Items                                                         []Item
	Cells                                                         []Cell
	Entrants                                                      []uuid.UUID // everyone who entered a mark: never its approver
	Decisions                                                     []Decision  // oldest first
	Version                                                       int
	CreatedAt, UpdatedAt                                          time.Time
}

// ExamMax is the exam's maximum: its weight, in tenths.
func (s Sheet) ExamMax() Tenths { return Tenths(s.ExamWeight * 10) }

// CAMax is the CA component's maximum.
func (s Sheet) CAMax() Tenths { return Tenths(s.CAWeight * 10) }

// Max is an item's maximum (Exam: the exam's); false when the sheet has no such item.
func (s Sheet) Max(item string) (Tenths, bool) {
	if item == Exam {
		return s.ExamMax(), true
	}
	for _, it := range s.Items {
		if it.Code == item {
			return it.Max, true
		}
	}
	return 0, false
}

// Entered: the user entered at least one mark on the sheet.
func (s Sheet) Entered(user uuid.UUID) bool { return slices.Contains(s.Entrants, user) }

// ---------- errors ----------

var (
	ErrNotFound        = apperr.NotFound("marks.not_found")
	ErrStaleVersion    = apperr.Conflict(apperr.CodeConflict)
	ErrLocked          = apperr.Conflict("marks.locked")                        // submitted: changes go through a correction (BR-ASSESS-002)
	ErrNotLecturer     = &apperr.Error{Code: "marks.not_lecturer", Status: 403} // only the offering's lecturers enter marks
	ErrOwnMarks        = &apperr.Error{Code: "marks.own_marks", Status: 403}    // BR-ACCESS-001
	ErrOfferingNotOpen = apperr.Conflict("marks.offering_not_approved")         // only an approved offering has marks
	ErrUnknownOffering = apperr.NotFound("marks.unknown_offering")
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"marks.not_found", "marks.locked", "marks.not_lecturer", "marks.own_marks",
	"marks.offering_not_approved", "marks.unknown_offering", "marks.wrong_status", "marks.checks_failed",
	"marks.not_registered", "marks.unknown_item", "marks.out_of_range"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have Status, need ...Status) error {
	return &apperr.Error{Code: "marks.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": need}}
}

// ---------- the CA items ----------

const (
	MaxItems   = 10
	MaxComment = 2000
)

var codeRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}$`)

// SetItems replaces the CA columns of a draft. A removed item takes its marks with it.
// Whether the maxima add up to the CA weight is a check (Problems): it may be half done.
func (s *Sheet) SetItems(items []Item, now time.Time) error {
	if s.Status != StatusDraft {
		return ErrLocked
	}
	if len(items) > MaxItems {
		return invalid("items", "at most 10 CA items")
	}
	seen := map[string]bool{}
	out := make([]Item, 0, len(items))
	for i, it := range items {
		it.Code = strings.ToUpper(strings.TrimSpace(it.Code))
		it.Name = strings.TrimSpace(it.Name)
		switch {
		case !codeRe.MatchString(it.Code):
			return invalid("items.code", "a capital letter, then up to 7 capitals or digits")
		case seen[it.Code]:
			return invalid("items.code", "each code once")
		case it.Name == "" || len([]rune(it.Name)) > 60:
			return invalid("items.name", "1 to 60 characters")
		case it.Max <= 0 || it.Max > s.CAMax():
			return invalid("items.max", "more than 0, at most the CA weight")
		}
		seen[it.Code] = true
		it.Position = i + 1
		out = append(out, it)
	}
	s.Items = out
	keep := s.Cells[:0:0]
	for _, c := range s.Cells {
		if c.Item == Exam || seen[c.Item] {
			keep = append(keep, c)
		}
	}
	s.Cells = keep
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// ---------- entering marks ----------

// Entry is one cell as entered: a score, a flag, or neither (clear it).
type Entry struct {
	StudentID uuid.UUID
	Item      string
	Score     *Tenths
	Flag      Flag
}

// Enter writes cells of a draft (the grid's autosave; the last write wins per cell). Each
// student must be registered on the offering (registered), each item on the sheet, each score
// within its maximum. All or nothing: one bad cell refuses the batch, naming it.
func (s *Sheet) Enter(entries []Entry, registered map[uuid.UUID]bool, by uuid.UUID, now time.Time) error {
	if s.Status != StatusDraft {
		return ErrLocked
	}
	idx := map[[2]string]int{}
	for i, c := range s.Cells {
		idx[[2]string{c.StudentID.String(), c.Item}] = i
	}
	for i := range entries { // check every cell first: one bad cell changes nothing
		e := &entries[i]
		e.Item = strings.ToUpper(strings.TrimSpace(e.Item))
		if !registered[e.StudentID] {
			return cellErr("marks.not_registered", *e)
		}
		max, ok := s.Max(e.Item)
		if !ok {
			return cellErr("marks.unknown_item", *e)
		}
		if e.Score != nil && (e.Flag != "" || *e.Score < 0 || *e.Score > max) {
			return &apperr.Error{Code: "marks.out_of_range", Status: 422,
				Params: map[string]any{"studentId": e.StudentID, "item": e.Item, "max": max.String()}}
		}
		if e.Flag != "" && e.Flag != FlagAbsent && e.Flag != FlagExcused {
			return invalid("flag", "ABS or EXC")
		}
	}
	for _, e := range entries {
		key := [2]string{e.StudentID.String(), e.Item}
		i, had := idx[key]
		if e.Score == nil && e.Flag == "" { // cleared: blank again
			if had {
				s.Cells[i].Item = "\x00" // dropped below
			}
			continue
		}
		c := Cell{StudentID: e.StudentID, Item: e.Item, Score: e.Score, Flag: e.Flag, EnteredBy: by, EnteredAt: now}
		if had {
			s.Cells[i] = c
		} else {
			idx[key] = len(s.Cells)
			s.Cells = append(s.Cells, c)
		}
	}
	keep := s.Cells[:0]
	for _, c := range s.Cells {
		if c.Item != "\x00" {
			keep = append(keep, c)
		}
	}
	s.Cells = keep
	if len(entries) > 0 && !s.Entered(by) {
		s.Entrants = append(s.Entrants, by)
	}
	return nil
}

func cellErr(code string, e Entry) error {
	return &apperr.Error{Code: apperr.Code(code), Status: 422, Params: map[string]any{"studentId": e.StudentID, "item": e.Item}}
}

// ---------- rows: what each student has ----------

// Student is a registered student, as the sheet lists them.
type Student struct {
	ID        uuid.UUID
	Matricule string
	Name      string
}

// Row is a student's line: their cells, CA total, exam and total. Total is nil until every
// cell is filled, or when anything is excused.
type Row struct {
	Student
	Cells   map[string]Cell // by item (Exam: the exam)
	CA      *Tenths         // the CA items added up (ABS counts 0)
	Exam    *Cell
	Total   *Tenths // CA + exam, out of 100 (1000 tenths)
	Missing int     // blank cells
	Excused bool
}

// Rows builds a line for each registered student, in their order. Cells of students no longer
// registered are kept on the sheet but not shown (a student who dropped the course).
func (s Sheet) Rows(students []Student) []Row {
	by := map[uuid.UUID]map[string]Cell{}
	for _, c := range s.Cells {
		if by[c.StudentID] == nil {
			by[c.StudentID] = map[string]Cell{}
		}
		by[c.StudentID][c.Item] = c
	}
	out := make([]Row, 0, len(students))
	for _, st := range students {
		r := Row{Student: st, Cells: by[st.ID]}
		if r.Cells == nil {
			r.Cells = map[string]Cell{}
		}
		var ca Tenths
		complete := len(s.Items) > 0 || s.CAWeight == 0 // a CA component with no items yet isn't entered
		if !complete {
			r.Missing++
		}
		for _, it := range s.Items {
			c, ok := r.Cells[it.Code]
			switch {
			case !ok:
				r.Missing++
				complete = false
			case c.Flag == FlagExcused:
				r.Excused = true
			case c.Score != nil:
				ca += *c.Score
			}
		}
		if complete && !r.Excused {
			r.CA = &ca
		}
		if c, ok := r.Cells[Exam]; ok {
			r.Exam = &c
			if c.Flag == FlagExcused {
				r.Excused = true
			}
		} else {
			r.Missing++
		}
		if r.Missing == 0 && !r.Excused {
			total := ca
			if r.Exam.Score != nil {
				total += *r.Exam.Score
			}
			r.Total = &total
		}
		out = append(out, r)
	}
	return out
}

// ---------- checks: what stops a sheet being submitted ----------

// Problem is one reason a sheet can't be submitted yet (Paper P5-19 "Checks").
type Problem struct {
	Code   string
	Params map[string]any
}

// Problems lists every problem: the CA items don't add up to the CA weight (BR-ASSESS-007),
// cells are blank (BR-ASSESS-009), nobody is registered.
func (s Sheet) Problems(rows []Row) []Problem {
	var out []Problem
	var sum Tenths
	for _, it := range s.Items {
		sum += it.Max
	}
	if s.CAWeight > 0 && sum != s.CAMax() {
		out = append(out, Problem{Code: "ca_items_total", Params: map[string]any{"total": sum.String(), "weight": s.CAMax().String()}})
	}
	if len(rows) == 0 {
		out = append(out, Problem{Code: "no_students"})
	}
	missing, students := 0, 0
	for _, r := range rows {
		if r.Missing > 0 {
			missing += r.Missing
			students++
		}
	}
	if missing > 0 {
		out = append(out, Problem{Code: "missing_marks", Params: map[string]any{"cells": missing, "students": students}})
	}
	return out
}

// ---------- the review chain ----------

// Submit hands a draft over (L-15): to the HOD, or straight to the Dean when the HOD entered
// marks on it (BR-ASSESS-010: the approver is chosen by the domain, never an entrant).
func (s *Sheet) Submit(by uuid.UUID, problems []Problem, hodEntered bool, now time.Time) ([]Decision, error) {
	if s.Status != StatusDraft {
		return nil, wrongStatus(s.Status, StatusDraft)
	}
	if len(problems) > 0 {
		return nil, &apperr.Error{Code: "marks.checks_failed", Status: 409, Params: map[string]any{"problems": problems}}
	}
	s.SubmittedBy, s.SubmittedAt, s.ReturnComment = &by, &now, ""
	ds := []Decision{{Stage: StageLecturer, Outcome: OutcomeSubmitted, By: &by, At: now}}
	s.Status = StatusAtHOD
	if hodEntered {
		s.Status = StatusAtDean
		ds = append(ds, Decision{Stage: StageHOD, Outcome: OutcomeRouted, At: now})
	}
	s.Version, s.UpdatedAt = s.Version+1, now
	return ds, nil
}

// StageOf is the stage a submitted sheet waits on.
func StageOf(st Status) Stage {
	switch st {
	case StatusAtHOD:
		return StageHOD
	case StatusAtDean:
		return StageDean
	}
	return ""
}

// Approve: the current stage approves (the service checked who may). The HOD passes it to the
// Dean; the Dean's approval makes it final, for the jury (A-20).
func (s *Sheet) Approve(by uuid.UUID, comment string, now time.Time) (Decision, error) {
	stage, err := s.decidable(by, comment, false)
	if err != nil {
		return Decision{}, err
	}
	if s.Status == StatusAtHOD {
		s.Status = StatusAtDean
	} else {
		s.Status, s.ApprovedAt = StatusApproved, &now
	}
	s.Version, s.UpdatedAt = s.Version+1, now
	return Decision{Stage: stage, Outcome: OutcomeApproved, By: &by, At: now, Comment: strings.TrimSpace(comment)}, nil
}

// Return sends a sheet under review back to its lecturers with comments, before approval
// (BR-ASSESS-011). After approval, changes go only through corrections (BR-ASSESS-002).
func (s *Sheet) Return(by uuid.UUID, comment string, now time.Time) (Decision, error) {
	stage, err := s.decidable(by, comment, true)
	if err != nil {
		return Decision{}, err
	}
	s.Status, s.ReturnComment = StatusDraft, strings.TrimSpace(comment)
	s.Version, s.UpdatedAt = s.Version+1, now
	return Decision{Stage: stage, Outcome: OutcomeReturned, By: &by, At: now, Comment: s.ReturnComment}, nil
}

func (s Sheet) decidable(by uuid.UUID, comment string, needComment bool) (Stage, error) {
	stage := StageOf(s.Status)
	if stage == "" {
		return "", wrongStatus(s.Status, StatusAtHOD, StatusAtDean)
	}
	if s.Entered(by) {
		return "", ErrOwnMarks
	}
	c := strings.TrimSpace(comment)
	if needComment && c == "" {
		return "", invalid("comment", "required: say what to fix")
	}
	if len([]rune(c)) > MaxComment {
		return "", invalid("comment", "at most 2000 characters")
	}
	return stage, nil
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}
