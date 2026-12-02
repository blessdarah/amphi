package results

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
)

// Who does what with resit sheets (Admin Flows A-21): the course's lecturers open its sheet,
// enter the marks and submit it; the HOD of its department approves or returns it
// (marks.approve_department), never someone who entered a mark (BR-ACCESS-001). Whoever reads
// the department's marks reads its resit sheets (marks.read).

// ResitSheetView is a resit sheet with its students and what the caller may do.
type ResitSheetView struct {
	ResitSheet
	Course   Course
	Students map[uuid.UUID]Student
	Rights   ResitRights
	Names    map[uuid.UUID]string // whoever opened, entered, submitted or approved
}

// ResitRights is what the caller may do with the sheet now. Why says why approving isn't theirs
// when they could otherwise: "own_marks" (BR-ACCESS-001).
type ResitRights struct {
	Enter, Submit, Approve, Return bool
	Why                            string
}

// ResitSheets is a semester's resit sheets the caller reads or teaches, by course code.
func (s *Service) ResitSheets(ctx context.Context, semester uuid.UUID) ([]ResitSheetView, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []ResitSheetView
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		list, err := s.d.Store.ResitSheetsIn(ctx, semester)
		if err != nil {
			return err
		}
		var offerings []uuid.UUID
		for _, sh := range list {
			ok, err := s.seesResit(ctx, a, sh)
			if err != nil {
				return err
			}
			if ok {
				out = append(out, ResitSheetView{ResitSheet: sh})
				offerings = append(offerings, sh.OfferingID)
			}
		}
		if len(out) == 0 {
			return nil
		}
		courses, err := s.d.Registrations.Courses(ctx, offerings)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Course = courses[out[i].OfferingID]
		}
		return nil
	})
	return out, err
}

// GetResitSheet is one resit sheet with its students and what the caller may do.
func (s *Service) GetResitSheet(ctx context.Context, id uuid.UUID) (ResitSheetView, error) {
	a, err := user(ctx)
	if err != nil {
		return ResitSheetView{}, err
	}
	var out ResitSheetView
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		sh, err := s.d.Store.GetResitSheet(ctx, id)
		if err != nil {
			return err
		}
		t, err := s.d.Registrations.Teaching(ctx, sh.OfferingID)
		if err != nil {
			return err
		}
		if !s.seesResitAs(ctx, a, sh, t) {
			return ErrResitNotFound
		}
		out = ResitSheetView{ResitSheet: sh, Students: map[uuid.UUID]Student{}}
		courses, err := s.d.Registrations.Courses(ctx, []uuid.UUID{sh.OfferingID})
		if err != nil {
			return err
		}
		out.Course = courses[sh.OfferingID]
		var ids []uuid.UUID
		for _, l := range sh.Lines {
			ids = append(ids, l.StudentID)
		}
		rows, err := s.d.Students.Rows(ctx, ids)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Students[r.ID] = r
		}
		slices.SortFunc(out.Lines, func(x, y ResitLine) int {
			return strings.Compare(out.Students[x.StudentID].Matricule, out.Students[y.StudentID].Matricule)
		})
		lecturer := slices.Contains(t.Lecturers, a.PersonID)
		approver := s.requireDepartment(ctx, access.MarksApproveDepartment, sh.DepartmentID) == nil
		switch sh.Status {
		case ResitDraft:
			out.Rights.Enter, out.Rights.Submit = lecturer, lecturer
		case ResitSubmitted:
			if approver && sh.Entered(a.UserID) {
				out.Rights.Why = "own_marks"
			} else if approver {
				out.Rights.Approve, out.Rights.Return = true, true
			}
		}
		people := append([]uuid.UUID{sh.OpenedBy}, sh.Entrants...)
		for _, p := range []*uuid.UUID{sh.SubmittedBy, sh.ApprovedBy} {
			if p != nil {
				people = append(people, *p)
			}
		}
		out.Names, err = s.d.Staff.Names(ctx, people)
		return err
	})
	return out, err
}

// OpenResitSheet opens the resit sheet of a course on the semester's resit list (its
// lecturers), with the students who resit it, under the rules in force.
func (s *Service) OpenResitSheet(ctx context.Context, semester, offering uuid.UUID) (ResitSheetView, error) {
	var id uuid.UUID
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		a, err := user(ctx)
		if err != nil {
			return err
		}
		t, err := s.d.Registrations.Teaching(ctx, offering)
		if err != nil {
			return err
		}
		if !slices.Contains(t.Lecturers, a.PersonID) {
			return ErrResitNotLecturer
		}
		list, err := s.resitList(ctx, semester, func(uuid.UUID) bool { return true })
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(c ResitCourse) bool { return c.OfferingID == offering })
		if i < 0 {
			return ErrNotOnResitList
		}
		c := list[i]
		if c.SheetID != nil {
			return ErrResitOpen
		}
		p, ok, err := s.d.Grading.Policy(ctx, c.FacultyID, semester)
		if err != nil {
			return err
		}
		if !ok {
			return ErrResitNoRules
		}
		var examMax int
		lines := make([]ResitLine, 0, len(c.Students))
		for _, st := range c.Students {
			sc, err := s.d.Marks.Script(ctx, offering, st.ID)
			if err != nil {
				return err
			}
			examMax = sc.ExamMax
			l := ResitLine{StudentID: st.ID, FirstGrade: st.Letter, CA: sc.CA}
			if st.Total != nil {
				l.FirstTotal = *st.Total
			}
			lines = append(lines, l)
		}
		sh := NewResitSheet(c, semester, t.DepartmentID, p.ResitMode, examMax, p.ResitCapTotal, lines, a.UserID, s.d.Clock.Now())
		if err := s.d.Store.InsertResitSheet(ctx, sh); err != nil {
			return err
		}
		id = sh.ID
		return s.recordResit(ctx, AuditResitOpen, nil, sh, "")
	})
	if err != nil {
		return ResitSheetView{}, err
	}
	return s.GetResitSheet(ctx, id)
}

// EnterResitMarks records marks on a draft (its lecturers). No version: lecturers enter at the
// same time, each mark on its own.
func (s *Service) EnterResitMarks(ctx context.Context, id uuid.UUID, entries []ResitEntry) (ResitSheetView, error) {
	return s.onResit(ctx, id, nil, AuditResitEnter, func(ctx context.Context, sh *ResitSheet, a actor.Actor, t Teaching) (string, error) {
		if !slices.Contains(t.Lecturers, a.PersonID) {
			return "", ErrResitNotLecturer
		}
		if err := sh.Enter(entries, a.UserID, s.d.Clock.Now()); err != nil {
			return "", err
		}
		return "", s.d.Store.SetResitMarks(ctx, *sh)
	})
}

// SubmitResitSheet sends a complete draft to the HOD (its lecturers).
func (s *Service) SubmitResitSheet(ctx context.Context, id uuid.UUID, version int) (ResitSheetView, error) {
	return s.onResit(ctx, id, &version, AuditResitSubmit, func(_ context.Context, sh *ResitSheet, a actor.Actor, t Teaching) (string, error) {
		if !slices.Contains(t.Lecturers, a.PersonID) {
			return "", ErrResitNotLecturer
		}
		return "", sh.Submit(a.UserID, s.d.Clock.Now())
	})
}

// ReturnResitSheet sends a submitted sheet back to its lecturers, with why (the HOD).
func (s *Service) ReturnResitSheet(ctx context.Context, id uuid.UUID, version int, comment string) (ResitSheetView, error) {
	return s.onResit(ctx, id, &version, AuditResitReturn, func(ctx context.Context, sh *ResitSheet, a actor.Actor, _ Teaching) (string, error) {
		if err := s.requireDepartment(ctx, access.MarksApproveDepartment, sh.DepartmentID); err != nil {
			return "", err
		}
		return comment, sh.Return(a.UserID, comment, s.d.Clock.Now())
	})
}

// ApproveResitSheet approves a submitted sheet (the HOD) and records each resit mark, capped, in
// the student's published semester: the GPA, credits and outcome follow (Regrade), and each is
// logged with the grade changes. An ABS leaves the first mark.
func (s *Service) ApproveResitSheet(ctx context.Context, id uuid.UUID, version int) (ResitSheetView, error) {
	return s.onResit(ctx, id, &version, AuditResitApprove, func(ctx context.Context, sh *ResitSheet, a actor.Actor, _ Teaching) (string, error) {
		if err := s.requireDepartment(ctx, access.MarksApproveDepartment, sh.DepartmentID); err != nil {
			return "", err
		}
		if err := sh.Approve(a.UserID, s.d.Clock.Now()); err != nil {
			return "", err
		}
		p, ok, err := s.d.Grading.Policy(ctx, sh.FacultyID, sh.SemesterID)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", ErrResitNoRules
		}
		for _, l := range sh.Lines {
			total := sh.Recorded(l)
			if total == nil {
				continue
			}
			row, err := s.d.Store.PublishedResult(ctx, l.StudentID, sh.OfferingID)
			if err != nil {
				return "", err
			}
			i := slices.IndexFunc(row.Result.Courses, func(c CourseResult) bool { return c.OfferingID == sh.OfferingID })
			from := row.Result.Courses[i]
			after := Regrade(p, row.Result, sh.OfferingID, *total)
			if err := s.d.Store.UpdateResult(ctx, row.DeliberationID, after); err != nil {
				return "", err
			}
			g, _ := p.Grade(*total)
			c := GradeChange{ID: uuid.New(), StudentID: l.StudentID, DeliberationID: row.DeliberationID, SemesterID: sh.SemesterID,
				FacultyID: sh.FacultyID, OfferingID: sh.OfferingID, CourseCode: sh.CourseCode, Kind: "resit", FromGrade: from.Letter,
				ToTotal: *total, ToGrade: g.Letter, FromGPA: row.Result.GPA, ToGPA: after.GPA, FromOutcome: row.Result.Outcome,
				ToOutcome: after.Outcome, Reason: "resit", DecidedBy: a.UserID, DecidedAt: s.d.Clock.Now()}
			if from.Total != nil {
				c.FromTotal = *from.Total
			}
			if err := s.d.Store.InsertGradeChange(ctx, c); err != nil {
				return "", err
			}
			if err := outbox.Publish(ctx, GradeChanged{ChangeID: c.ID, StudentID: c.StudentID, SemesterID: c.SemesterID,
				OfferingID: c.OfferingID, CourseCode: c.CourseCode, ToTotal: c.ToTotal, Kind: c.Kind}, 1); err != nil {
				return "", err
			}
		}
		return "", nil
	})
}

// onResit runs one change of a resit sheet: load (locked) → stale? → fn (who may, domain rule,
// side effects) → store → audit → outbox. A nil version skips the stale check (marks entry).
func (s *Service) onResit(ctx context.Context, id uuid.UUID, version *int, action audit.Action,
	fn func(ctx context.Context, sh *ResitSheet, a actor.Actor, t Teaching) (string, error)) (ResitSheetView, error) {
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		a, err := user(ctx)
		if err != nil {
			return err
		}
		sh, err := s.d.Store.GetResitSheetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		t, err := s.d.Registrations.Teaching(ctx, sh.OfferingID)
		if err != nil {
			return err
		}
		if !s.seesResitAs(ctx, a, sh, t) {
			return ErrResitNotFound
		}
		if version != nil && sh.Version != *version {
			return ErrStaleVersion
		}
		before := sh
		before.Lines = slices.Clone(sh.Lines) // fn changes the lines in place: the audit keeps the marks it replaces
		reason, err := fn(ctx, &sh, a, t)
		if err != nil {
			return err
		}
		sh.Version++
		sh.UpdatedAt = s.d.Clock.Now()
		if err := s.d.Store.UpdateResitSheet(ctx, sh); err != nil {
			return err
		}
		return s.recordResit(ctx, action, &before, sh, strings.TrimSpace(reason))
	})
	if err != nil {
		return ResitSheetView{}, err
	}
	return s.GetResitSheet(ctx, id)
}

// ResitSheetsWaiting lists the submitted resit sheets the caller approves (their Inbox, A-22).
func (s *Service) ResitSheetsWaiting(ctx context.Context, limit int) ([]ResitSheetView, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []ResitSheetView
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		list, err := s.d.Store.ResitSheetsAt(ctx, ResitSubmitted, 500)
		if err != nil {
			return err
		}
		var offerings []uuid.UUID
		for _, sh := range list {
			if s.requireDepartment(ctx, access.MarksApproveDepartment, sh.DepartmentID) != nil {
				continue
			}
			full, err := s.d.Store.GetResitSheet(ctx, sh.ID)
			if err != nil {
				return err
			}
			if full.Entered(a.UserID) {
				continue
			}
			out = append(out, ResitSheetView{ResitSheet: sh})
			offerings = append(offerings, sh.OfferingID)
			if len(out) == limit {
				break
			}
		}
		if len(out) == 0 {
			return nil
		}
		courses, err := s.d.Registrations.Courses(ctx, offerings)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Course = courses[out[i].OfferingID]
		}
		return nil
	})
	return out, err
}

func (s *Service) seesResit(ctx context.Context, a actor.Actor, sh ResitSheet) (bool, error) {
	t, err := s.d.Registrations.Teaching(ctx, sh.OfferingID)
	if err != nil {
		return false, err
	}
	return s.seesResitAs(ctx, a, sh, t), nil
}

// seesResitAs: the course's lecturers, and whoever reads or approves the department's marks.
func (s *Service) seesResitAs(ctx context.Context, a actor.Actor, sh ResitSheet, t Teaching) bool {
	if slices.Contains(t.Lecturers, a.PersonID) {
		return true
	}
	for _, act := range []access.Action{access.MarksRead, access.MarksApproveDepartment} {
		if s.requireDepartment(ctx, act, sh.DepartmentID) == nil {
			return true
		}
	}
	return false
}

func (s *Service) requireDepartment(ctx context.Context, act access.Action, department uuid.UUID) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "resit_sheet", OrgUnit: &department})
}

func (s *Service) recordResit(ctx context.Context, action audit.Action, before *ResitSheet, after ResitSheet, reason string) error {
	var b any
	if before != nil {
		b = resitSummary(*before)
	}
	if err := audit.Record(ctx, action, "resit_sheet", after.ID, b, resitSummary(after), reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, ResitSheetEvent{SheetID: after.ID, OfferingID: after.OfferingID, SemesterID: after.SemesterID,
		DepartmentID: after.DepartmentID, Status: after.Status, Version: after.Version}, int64(after.Version))
}

// resitSummary is what the audit log keeps of a resit sheet: its status and each mark.
func resitSummary(s ResitSheet) map[string]any {
	marks := map[string]any{}
	for _, l := range s.Lines {
		switch {
		case l.Absent:
			marks[l.StudentID.String()] = "ABS"
		case l.Mark != nil:
			marks[l.StudentID.String()] = *l.Mark
		}
	}
	return map[string]any{"status": s.Status, "marks": marks, "version": s.Version}
}

// TaughtResits is the semester's resit list courses the caller teaches, with their sheet if one
// is open: where a lecturer opens and enters resit marks (A-21). Lecturers don't read the
// faculty's results, so this doesn't go through Resits.
func (s *Service) TaughtResits(ctx context.Context, semester uuid.UUID) ([]ResitCourse, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []ResitCourse
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		list, err := s.resitList(ctx, semester, func(uuid.UUID) bool { return true })
		if err != nil {
			return err
		}
		for _, c := range list {
			t, err := s.d.Registrations.Teaching(ctx, c.OfferingID)
			if err != nil {
				return err
			}
			if slices.Contains(t.Lecturers, a.PersonID) {
				out = append(out, c)
			}
		}
		return nil
	})
	return out, err
}
