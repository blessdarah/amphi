package marks

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/ids"
)

type Deps struct {
	Tx        Tx
	Store     Store
	Offerings Offerings
	Courses   Courses
	Units     Units
	Heads     Heads
	Grading   Grading
	Access    access.Authorizer
	Clock     clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Who does what (PRD M13 roles, A-19): the offering's lecturers open its sheet, set its CA items,
// enter marks and submit it (they are named on the offering, A-15: no role is needed). The HOD
// of the course's department approves or returns it (marks.approve_department), then the Dean
// (marks.approve_faculty); neither may have entered a mark on it (BR-ACCESS-001). HODs, Deans,
// the Vice-Dean for programmes, the registrar, the Director of Academic Affairs and the DVC
// teaching read the sheets of their scope (marks.read). Every write runs in one transaction:
// load (locked) → who may → domain rule → store → audit → outbox.

// ---------- what a page sees ----------

// View is a sheet with its offering, a graded line per registered student, the checks, a
// summary and what the caller may do.
type View struct {
	Sheet
	Offering Offering
	Rows     []GradedRow
	Problems []Problem
	Summary  Summary
	Rights   Rights
	Graded   bool // academic rules are in force for the semester's year (A-08): totals have grades
}

// GradedRow is a student's line with its grade, once the total is known.
type GradedRow struct {
	Row
	Grade *Grade
}

// Summary is the sheet at a glance (Paper P5-19 grade distribution).
type Summary struct {
	Students, Complete, Excused, Missing int
	Mean                                 *float64 // of the totals known, out of 100
	Passed                               int
	ByGrade                              map[string]int
}

// Rights is what the caller may do with the sheet now. Why says why approving isn't theirs
// when they could otherwise: "own_marks" (BR-ACCESS-001).
type Rights struct {
	Enter, Submit, Approve, Return bool
	Why                            string
}

// Open is an offering's sheet. Its lecturers open it the first time, with the course's CA /
// exam weighting copied in (BR-FND-013); anyone else who reads the unit's marks gets
// marks.not_found until then.
func (s *Service) Open(ctx context.Context, offering uuid.UUID) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	var sheet Sheet
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		o, err := s.d.Offerings.Offering(ctx, offering)
		if err != nil {
			return err
		}
		sheet, err = s.d.Store.ByOffering(ctx, offering)
		if err == nil {
			return s.canRead(ctx, a, o)
		}
		if !isErr(err, ErrNotFound) {
			return err
		}
		if !teaches(a, o) {
			if rerr := s.canRead(ctx, a, o); rerr != nil {
				return rerr
			}
			return ErrNotFound // not opened by its lecturers yet
		}
		if !o.Approved {
			return ErrOfferingNotOpen
		}
		ca, exam, err := s.d.Courses.Weighting(ctx, o.CourseID)
		if err != nil {
			return err
		}
		faculty, err := s.d.Units.FacultyOf(ctx, o.DepartmentID)
		if err != nil {
			return err
		}
		now := s.d.Clock.Now()
		sheet = Sheet{ID: ids.New(), OfferingID: o.ID, SemesterID: o.SemesterID, CourseID: o.CourseID, DepartmentID: o.DepartmentID,
			FacultyID: faculty, CourseCode: o.CourseCode, Group: o.Group, CAWeight: ca, ExamWeight: exam, Status: StatusDraft,
			Version: 1, CreatedAt: now, UpdatedAt: now}
		if err := s.d.Store.Insert(ctx, sheet); err != nil {
			return err
		}
		return s.record(ctx, AuditOpen, EventOpened, nil, sheet, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, sheet.ID)
}

// Get is one sheet, for its lecturers and those who read the unit's marks.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (View, error) {
	return s.view(ctx, id)
}

func (s *Service) view(ctx context.Context, id uuid.UUID) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	var v View
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		sheet, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		o, err := s.d.Offerings.Offering(ctx, sheet.OfferingID)
		if err != nil {
			return err
		}
		if err := s.canRead(ctx, a, o); err != nil {
			return err
		}
		students, err := s.d.Offerings.ClassList(ctx, o.ID)
		if err != nil {
			return err
		}
		rows := sheet.Rows(students)
		v = View{Sheet: sheet, Offering: o, Problems: sheet.Problems(rows)}
		grade, ok, err := s.d.Grading.Grader(ctx, sheet.FacultyID, sheet.SemesterID)
		if err != nil {
			return err
		}
		v.Graded = ok
		v.Rows, v.Summary = graded(rows, grade, ok)
		v.Rights = s.rights(ctx, a, o, sheet)
		return nil
	})
	return v, err
}

// graded grades each complete total and sums up the sheet.
func graded(rows []Row, grade func(Tenths) (Grade, bool), ok bool) ([]GradedRow, Summary) {
	sum := Summary{Students: len(rows), ByGrade: map[string]int{}}
	out := make([]GradedRow, 0, len(rows))
	var total Tenths
	for _, r := range rows {
		g := GradedRow{Row: r}
		switch {
		case r.Excused:
			sum.Excused++
		case r.Missing > 0:
			sum.Missing++
		case r.Total != nil:
			sum.Complete++
			total += *r.Total
			if ok {
				if gr, has := grade(*r.Total); has {
					g.Grade = &gr
					sum.ByGrade[gr.Letter]++
					if gr.Outcome == "passed" {
						sum.Passed++
					}
				}
			}
		}
		out = append(out, g)
	}
	if sum.Complete > 0 {
		mean := float64(total) / 10 / float64(sum.Complete)
		sum.Mean = &mean
	}
	return out, sum
}

// rights works out what the caller may do. Call inside a Tx.
func (s *Service) rights(ctx context.Context, a actor.Actor, o Offering, sheet Sheet) Rights {
	var r Rights
	if teaches(a, o) && sheet.Status == StatusDraft {
		r.Enter, r.Submit = true, true
	}
	act, ok := stageAction[sheet.Status]
	if !ok {
		return r
	}
	if s.require(ctx, act, sheet.DepartmentID) == nil && !sheet.Entered(a.UserID) {
		r.Approve, r.Return = true, true
	}
	// An approver who entered marks is told why it isn't theirs, at whichever step it is: a HOD
	// whose sheet was routed to the Dean sees "you entered marks on it" (Paper P5-19).
	if sheet.Entered(a.UserID) && (s.require(ctx, access.MarksApproveDepartment, sheet.DepartmentID) == nil ||
		s.require(ctx, access.MarksApproveFaculty, sheet.DepartmentID) == nil) {
		r.Why = "own_marks"
	}
	return r
}

// stageAction: who decides each stage.
var stageAction = map[Status]access.Action{StatusAtHOD: access.MarksApproveDepartment, StatusAtDean: access.MarksApproveFaculty}

// ---------- the lecturers' work ----------

// SetItems replaces a draft's CA items (the "CA /30" columns).
func (s *Service) SetItems(ctx context.Context, id uuid.UUID, version int, items []Item) (View, error) {
	err := s.lecturerChange(ctx, id, &version, func(ctx context.Context, sheet *Sheet, _ actor.Actor) error {
		before := *sheet
		if err := sheet.SetItems(items, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, *sheet); err != nil {
			return err
		}
		if err := s.d.Store.SetItems(ctx, *sheet); err != nil {
			return err
		}
		return s.record(ctx, AuditItems, EventItems, &before, *sheet, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, id)
}

// Enter writes cells of a draft: the grid's autosave. The last write wins per cell, so two
// lecturers of one offering can fill it together; no version is needed.
func (s *Service) Enter(ctx context.Context, id uuid.UUID, entries []Entry) (View, error) {
	err := s.lecturerChange(ctx, id, nil, func(ctx context.Context, sheet *Sheet, a actor.Actor) error {
		students, err := s.d.Offerings.ClassList(ctx, sheet.OfferingID)
		if err != nil {
			return err
		}
		registered := make(map[uuid.UUID]bool, len(students))
		for _, st := range students {
			registered[st.ID] = true
		}
		before := cellsOf(*sheet, entries)
		if err := sheet.Enter(entries, registered, a.UserID, s.d.Clock.Now()); err != nil {
			return err
		}
		var put []Cell
		var clear []Entry
		after := cellsOf(*sheet, entries)
		for _, e := range entries {
			if c, ok := after[cellKey(e.StudentID, e.Item)]; ok {
				put = append(put, c)
			} else {
				clear = append(clear, e)
			}
		}
		if err := s.d.Store.SetCells(ctx, sheet.ID, put, clear); err != nil {
			return err
		}
		if err := s.d.Store.AddEntrant(ctx, sheet.ID, a.UserID); err != nil {
			return err
		}
		// One audit entry per batch, with each cell before and after (who changed which mark).
		return audit.Record(ctx, AuditEnter, "marks_sheet", sheet.ID, before, after, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, id)
}

func cellKey(student uuid.UUID, item string) string { return student.String() + "/" + item }

// cellsOf picks the cells an entry batch touches, by student and item.
func cellsOf(sheet Sheet, entries []Entry) map[string]Cell {
	want := map[string]bool{}
	for _, e := range entries {
		want[cellKey(e.StudentID, e.Item)] = true
	}
	out := map[string]Cell{}
	for _, c := range sheet.Cells {
		if k := cellKey(c.StudentID, c.Item); want[k] {
			out[k] = c
		}
	}
	return out
}

// Submit hands a complete draft over (L-15): to the HOD of the course's department, or straight
// to the Dean when the HOD entered marks on it or there is no HOD (BR-ASSESS-010).
func (s *Service) Submit(ctx context.Context, id uuid.UUID, version int) (View, error) {
	err := s.lecturerChange(ctx, id, &version, func(ctx context.Context, sheet *Sheet, a actor.Actor) error {
		students, err := s.d.Offerings.ClassList(ctx, sheet.OfferingID)
		if err != nil {
			return err
		}
		head, err := s.d.Heads.HeadOf(ctx, sheet.DepartmentID)
		if err != nil {
			return err
		}
		before := *sheet
		ds, err := sheet.Submit(a.UserID, sheet.Problems(sheet.Rows(students)), head == nil || sheet.Entered(*head), s.d.Clock.Now())
		if err != nil {
			return err
		}
		return s.decide(ctx, &before, sheet, ds, AuditSubmit, EventSubmitted)
	})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, id)
}

// lecturerChange loads a sheet (locked), checks the caller teaches its offering and the version
// they read (nil: no check), then applies fn.
func (s *Service) lecturerChange(ctx context.Context, id uuid.UUID, version *int, fn func(ctx context.Context, sheet *Sheet, a actor.Actor) error) error {
	a, err := user(ctx)
	if err != nil {
		return err
	}
	return s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		sheet, err := s.d.Store.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		o, err := s.d.Offerings.Offering(ctx, sheet.OfferingID)
		if err != nil {
			return err
		}
		if !teaches(a, o) {
			if s.canRead(ctx, a, o) != nil {
				return ErrNotFound
			}
			return ErrNotLecturer
		}
		if version != nil && sheet.Version != *version {
			return ErrStaleVersion
		}
		return fn(ctx, &sheet, a)
	})
}

// ---------- the review chain (A-19) ----------

// Approve: the HOD passes the sheet to the Dean; the Dean's approval makes it final.
func (s *Service) Approve(ctx context.Context, id uuid.UUID, version int, comment string) (View, error) {
	return s.review(ctx, id, version, func(sheet *Sheet, by uuid.UUID) (Decision, error) {
		return sheet.Approve(by, comment, s.d.Clock.Now())
	})
}

// Return sends a sheet under review back to its lecturers, with what to fix.
func (s *Service) Return(ctx context.Context, id uuid.UUID, version int, comment string) (View, error) {
	return s.review(ctx, id, version, func(sheet *Sheet, by uuid.UUID) (Decision, error) {
		return sheet.Return(by, comment, s.d.Clock.Now())
	})
}

func (s *Service) review(ctx context.Context, id uuid.UUID, version int, apply func(*Sheet, uuid.UUID) (Decision, error)) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		sheet, err := s.d.Store.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		act, ok := stageAction[sheet.Status]
		if !ok {
			return wrongStatus(sheet.Status, StatusAtHOD, StatusAtDean)
		}
		if err := s.require(ctx, act, sheet.DepartmentID); err != nil {
			return err
		}
		if sheet.Version != version {
			return ErrStaleVersion
		}
		before := sheet
		d, err := apply(&sheet, a.UserID)
		if err != nil {
			return err
		}
		action, event := AuditApprove, EventForwarded
		switch {
		case d.Outcome == OutcomeReturned:
			action, event = AuditReturn, EventReturned
		case sheet.Status == StatusApproved:
			event = EventApproved
		}
		return s.decide(ctx, &before, &sheet, []Decision{d}, action, event)
	})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, id)
}

// decide saves a sheet changed by decisions, the decisions, and records them. Call inside a Tx.
func (s *Service) decide(ctx context.Context, before, sheet *Sheet, ds []Decision, action audit.Action, event string) error {
	if err := s.d.Store.Update(ctx, *sheet); err != nil {
		return err
	}
	reason := ""
	for _, d := range ds {
		d.ID = ids.New()
		if err := s.d.Store.AddDecision(ctx, sheet.ID, d); err != nil {
			return err
		}
		sheet.Decisions = append(sheet.Decisions, d)
		if d.Comment != "" {
			reason = d.Comment
		}
	}
	return s.record(ctx, action, event, before, *sheet, reason)
}

// ---------- progress and the Inbox ----------

// Progress is one offering of a semester and where its marks are (A-19 progress board).
type Progress struct {
	Offering Offering
	SheetID  *uuid.UUID
	Status   string // not_started, draft, at_hod, at_dean, approved
	Returned bool   // a draft sent back by a reviewer
	Version  int
}

// ProgressFilter narrows Progress.
type ProgressFilter struct {
	Semester   uuid.UUID
	Mine       bool       // the offerings the caller teaches
	Department *uuid.UUID // one department
	Status     string
}

// Progress lists a semester's approved offerings the caller teaches (Mine) or whose marks they
// read, with each sheet's status (offerings without a sheet: not_started).
func (s *Service) Progress(ctx context.Context, f ProgressFilter) ([]Progress, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []Progress
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		var offerings []Offering
		if f.Mine {
			offerings, err = s.d.Offerings.Taught(ctx, f.Semester, a.PersonID)
		} else {
			offerings, err = s.d.Offerings.Approved(ctx, f.Semester)
		}
		if err != nil {
			return err
		}
		sheets, err := s.d.Store.List(ctx, f.Semester, nil)
		if err != nil {
			return err
		}
		byOffering := map[uuid.UUID]Sheet{}
		for _, sh := range sheets {
			byOffering[sh.OfferingID] = sh
		}
		reads := map[uuid.UUID]bool{}
		for _, o := range offerings {
			if f.Department != nil && o.DepartmentID != *f.Department {
				continue
			}
			if !f.Mine {
				r, seen := reads[o.DepartmentID]
				if !seen {
					r = s.require(ctx, access.MarksRead, o.DepartmentID) == nil
					reads[o.DepartmentID] = r
				}
				if !r {
					continue
				}
			}
			p := Progress{Offering: o, Status: "not_started"}
			if sh, ok := byOffering[o.ID]; ok {
				id := sh.ID
				p.SheetID, p.Status, p.Version = &id, string(sh.Status), sh.Version
				p.Returned = sh.Status == StatusDraft && sh.ReturnComment != ""
			}
			if f.Status == "" || p.Status == f.Status {
				out = append(out, p)
			}
		}
		return nil
	})
	return out, err
}

// Waiting lists the sheets whose current stage the caller decides and didn't enter marks on
// (their Inbox, A-22), oldest submission first.
func (s *Service) Waiting(ctx context.Context, limit int) ([]Sheet, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []Sheet
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		for _, st := range []Status{StatusAtHOD, StatusAtDean} {
			sheets, err := s.d.Store.InStatus(ctx, st, 500)
			if err != nil {
				return err
			}
			for _, sh := range sheets {
				if !sh.Entered(a.UserID) && s.require(ctx, stageAction[st], sh.DepartmentID) == nil {
					out = append(out, sh)
				}
			}
		}
		return nil
	})
	slices.SortFunc(out, func(x, y Sheet) int { return timeOf(x.SubmittedAt).Compare(timeOf(y.SubmittedAt)) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, err
}

// ---------- helpers ----------

func teaches(a actor.Actor, o Offering) bool { return slices.Contains(o.Lecturers, a.PersonID) }

// canRead: the offering's lecturers, and whoever reads the department's marks or decides them.
func (s *Service) canRead(ctx context.Context, a actor.Actor, o Offering) error {
	if teaches(a, o) {
		return nil
	}
	for _, act := range []access.Action{access.MarksRead, access.MarksApproveDepartment, access.MarksApproveFaculty} {
		if s.require(ctx, act, o.DepartmentID) == nil {
			return nil
		}
	}
	return apperr.Forbidden()
}

func (s *Service) require(ctx context.Context, act access.Action, department uuid.UUID) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "marks_sheet", OrgUnit: &department})
}

func (s *Service) record(ctx context.Context, action audit.Action, event string, before *Sheet, after Sheet, reason string) error {
	var b any
	if before != nil {
		b = summaryOf(*before)
	}
	if err := audit.Record(ctx, action, "marks_sheet", after.ID, b, summaryOf(after), reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, changed(event, after), int64(after.Version))
}

// summaryOf is what the audit log keeps of a sheet's state (not its marks: those are logged per batch).
func summaryOf(s Sheet) map[string]any {
	return map[string]any{"status": s.Status, "items": s.Items, "returnComment": s.ReturnComment, "version": s.Version}
}

func user(ctx context.Context) (actor.Actor, error) {
	a, ok := actor.From(ctx)
	if !ok || a.Kind != actor.KindUser {
		return actor.Actor{}, apperr.Unauthorized()
	}
	return a, nil
}

func isErr(err error, target *apperr.Error) bool {
	e := apperr.As(err)
	return e != nil && e.Code == target.Code
}
