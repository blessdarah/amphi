// Package inbox is the staff Inbox (A-22, Paper P6-22 "Waiting on me"): one list of every
// decision that waits on the caller, whatever module it belongs to. It stores nothing. Each
// decision step is a Source that asks its module, as the caller, what they may decide now, so
// each module's own access and separation-of-duties rules decide what shows. The decision
// itself stays in the module (its endpoint and page); an item links there.
package inbox

import (
	"time"

	"github.com/google/uuid"
)

// Kind is one decision step.
type Kind string

const (
	KindFacultyProposal  Kind = "faculty_proposal"  // VC approves or refuses a proposed faculty or school (M01)
	KindHeadAppointment  Kind = "head_appointment"  // Dean or VC confirms a proposed head (A-03)
	KindCurriculum       Kind = "curriculum"        // Vice-Dean, Dean or DVC teaching decides a stage (A-07)
	KindAcademicRules    Kind = "academic_rules"    // VC approves or rejects a rules change (A-08)
	KindStudentDocument  Kind = "student_document"  // faculty officer reviews an uploaded document (S-03)
	KindRecordCorrection Kind = "record_correction" // registrar decides a correction to a locked field (S-04)
	KindStatusRequest    Kind = "status_request"    // Vice-Dean student records decides a status change (A-14)
	KindStatusRecord     Kind = "status_record"     // registrar records an approved status change (A-14)
	KindLateRegistration Kind = "late_registration" // registrar decides a late registration (A-17)
	KindOverCredit       Kind = "over_credit"       // HOD decides an over-credit request (A-17)
	KindOfferings        Kind = "offerings"         // Dean approves or returns a department's offerings (A-15)
	KindSlipCheck        Kind = "slip_check"        // cashier confirms or rejects a bank slip (A-10)
	KindSlipApproval     Kind = "slip_approval"     // Bursar approves a confirmed slip (A-10)
	KindMarksSheet       Kind = "marks_sheet"       // HOD or Dean approves or returns a marks sheet (A-19)
	KindDeliberation     Kind = "deliberation"      // the jury president signs, or the Registrar publishes, a cohort's results (A-20)
	KindDocumentRequest  Kind = "document_request"  // the Registrar issues a transcript or attestation (A-21)
	KindGradeAppeal      Kind = "grade_appeal"      // the Registry sends it on, the Dean decides, the second marker marks (A-21)
	KindResitSheet       Kind = "resit_sheet"       // the HOD approves or returns a course's resit marks (A-21)
)

// Kinds in the order the Inbox lists them when they are equally due.
var Kinds = []Kind{KindMarksSheet, KindDeliberation, KindGradeAppeal, KindResitSheet, KindDocumentRequest, KindFacultyProposal, KindHeadAppointment, KindCurriculum, KindAcademicRules, KindOfferings,
	KindStatusRequest, KindStatusRecord, KindRecordCorrection, KindStudentDocument, KindLateRegistration, KindOverCredit,
	KindSlipCheck, KindSlipApproval}

// Group is the "By type" list of the Inbox (Paper P6-22): the module family an item belongs to.
type Group string

const (
	GroupAcademics Group = "academics"
	GroupStudents  Group = "students"
	GroupMoney     Group = "money"
	GroupMarks     Group = "marks"
)

// Groups in panel order.
var Groups = []Group{GroupMarks, GroupAcademics, GroupStudents, GroupMoney}

// GroupOf is the family of a kind.
func GroupOf(k Kind) Group {
	switch k {
	case KindStudentDocument, KindRecordCorrection, KindStatusRequest, KindStatusRecord, KindLateRegistration, KindOverCredit:
		return GroupStudents
	case KindSlipCheck, KindSlipApproval:
		return GroupMoney
	case KindMarksSheet, KindDeliberation, KindDocumentRequest, KindGradeAppeal, KindResitSheet:
		return GroupMarks
	}
	return GroupAcademics
}

// Target is how long an item of a kind may wait before it is overdue (the SLA column).
// TODO(A-22): set per institution in Setup → Inbox rules; these are the defaults.
func Target(k Kind) time.Duration {
	day := 24 * time.Hour
	switch k {
	case KindSlipCheck, KindSlipApproval, KindLateRegistration, KindOverCredit:
		return 2 * day // a student is waiting to pay or register
	case KindStudentDocument, KindRecordCorrection, KindStatusRequest, KindStatusRecord, KindDocumentRequest:
		return 3 * day
	case KindHeadAppointment, KindOfferings, KindMarksSheet, KindDeliberation, KindGradeAppeal, KindResitSheet:
		return 5 * day
	}
	return 7 * day // faculty proposals, curricula, academic rules: boards and senate meet less often
}

// Bulk: decisions of this kind may be taken many at a time (A-22: low-risk types only; never
// marks or money). The module's own bulk action does it.
func Bulk(k Kind) bool {
	switch k {
	case KindStudentDocument, KindLateRegistration, KindFacultyProposal, KindHeadAppointment:
		return true
	}
	return false
}

// Item is one decision waiting on the caller. Its words come from the module: Subject is who or
// what it is about ("Ndi Clovis Tamfu", "Faculty of Law"), Detail what is asked ("suspend",
// "C+ → B"), Reference a code people quote (a matricule, a unit code, a slip reference).
type Item struct {
	Kind      Kind
	ID        uuid.UUID // the record to decide (offerings: the department)
	Version   int       // send back when deciding; 0 where the step has none
	Subject   string
	Detail    string
	Reference string
	Scope     *uuid.UUID // the unit it concerns, when there is one
	From      *uuid.UUID // who asked (a user); nil when it came from the system or a student
	FromName  string     // filled by the service
	Since     time.Time  // when it started waiting on a decision
	Href      string     // the staff page where it is decided
	Semester  *uuid.UUID // offerings and registration exceptions: the semester it belongs to
}

// Due is when it should be decided by.
func (i Item) Due() time.Time { return i.Since.Add(Target(i.Kind)) }

// When is how urgent an item is, for "Group by due date".
type When string

const (
	WhenOverdue  When = "overdue"
	WhenToday    When = "today"
	WhenThisWeek When = "this_week"
	WhenLater    When = "later"
)

// WhenOf places an item against now (in the school's time zone, loc).
func WhenOf(i Item, now time.Time, loc *time.Location) When {
	due := i.Due().In(loc)
	now = now.In(loc)
	switch {
	case due.Before(now):
		return WhenOverdue
	case sameDay(due, now):
		return WhenToday
	case due.Before(now.AddDate(0, 0, 7)):
		return WhenThisWeek
	}
	return WhenLater
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
