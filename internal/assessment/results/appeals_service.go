package results

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
)

// Who does what with grade appeals (Admin Flows A-21): the Registry records a student's appeal,
// sends it to the Dean or declines it (appeals.record). The Dean of the course's faculty asks a
// second marker, upholds or changes the grade (appeals.decide), never on a course they marked
// (BR-ACCESS-001). The second marker, named on the appeal, re-marks the exam; blind, they see
// neither the student nor the first marks. Whoever reads the faculty's results reads its appeals
// and the log of grade changes (results.read).

// AppealView is an appeal with what the caller may see and do.
type AppealView struct {
	Appeal
	Student Student // empty for a blind second marker
	Course  Course
	Script  *Script // the CA and the first exam mark; nil for a blind second marker
	Rights  AppealRights
	Names   map[uuid.UUID]string // whoever filed, sent, assigned, marked or decided; the second marker
	Blinded bool                 // the caller marks it blind: no student, reason, published or first marks
}

// AppealRights is what the caller may do with the appeal now. Why says why deciding isn't
// theirs when they could otherwise: "own_script" (BR-ACCESS-001).
type AppealRights struct {
	Send, Decline, Assign, Mark, Uphold, Change bool
	Why                                         string
}

// FileAppeal is an appeal as the Registry records it.
type FileAppeal struct {
	Student, Offering uuid.UUID
	Reason            string
}

// AssignMarker is the Dean's request for a second marking.
type AssignMarker struct {
	Marker uuid.UUID
	MarkBy time.Time
	Blind  bool
	Note   string
}

// GradeChangeView is a line of the grade change log, with the student and who decided.
type GradeChangeView struct {
	GradeChange
	Student Student
	Decider string
}

// Appeals lists the appeals the caller reads (a semester's, or every one), newest first: the
// faculty's for whoever reads its results or decides its appeals, every one for the Registry,
// and the ones they mark for a second marker.
func (s *Service) Appeals(ctx context.Context, q AppealQuery) ([]AppealView, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []AppealView
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		list, err := s.d.Store.ListAppeals(ctx, AppealFilter{Semester: q.Semester, Status: q.Status, Open: q.Open, Limit: AppealsLimit})
		if err != nil {
			return err
		}
		sees := map[uuid.UUID]bool{}
		for _, ap := range list {
			r, seen := sees[ap.FacultyID]
			if !seen {
				r = s.readsAppeals(ctx, ap.FacultyID)
				sees[ap.FacultyID] = r
			}
			if r || ap.markedBy(a.UserID) {
				out = append(out, AppealView{Appeal: ap})
			}
		}
		return s.dress(ctx, a, out)
	})
	return out, err
}

// AppealQuery narrows the appeals listed: a semester, a status, or open (in progress) or not.
// Filters apply before the limit, so the newest decided appeals never hide older open ones.
type AppealQuery struct {
	Semester *uuid.UUID
	Status   *AppealStatus
	Open     *bool
}

// AppealsLimit is how many appeals a list returns, newest first.
const AppealsLimit = 500

// GetAppeal is one appeal, with the student's marks and what the caller may do.
func (s *Service) GetAppeal(ctx context.Context, id uuid.UUID) (AppealView, error) {
	a, err := user(ctx)
	if err != nil {
		return AppealView{}, err
	}
	var out AppealView
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		ap, err := s.d.Store.GetAppeal(ctx, id)
		if err != nil {
			return err
		}
		if !s.readsAppeals(ctx, ap.FacultyID) && !ap.markedBy(a.UserID) {
			return ErrAppealNotFound
		}
		out, err = s.appealView(ctx, a, ap)
		return err
	})
	return out, err
}

func (s *Service) appealView(ctx context.Context, a actor.Actor, ap Appeal) (AppealView, error) {
	views := []AppealView{{Appeal: ap}}
	if err := s.dress(ctx, a, views); err != nil {
		return AppealView{}, err
	}
	v := views[0]
	sc, err := s.d.Marks.Script(ctx, ap.OfferingID, ap.StudentID)
	if err != nil {
		return AppealView{}, err
	}
	if !v.blindTo(a.UserID) {
		v.Script = &sc
	}
	v.Rights = s.appealRights(ctx, a, ap, sc)
	ids := []uuid.UUID{ap.FiledBy}
	for _, p := range []*uuid.UUID{ap.SentBy, ap.AssignedBy, ap.MarkerID, ap.DecidedBy} {
		if p != nil {
			ids = append(ids, *p)
		}
	}
	if v.Names, err = s.d.Staff.Names(ctx, ids); err != nil {
		return AppealView{}, err
	}
	return v, nil
}

// dress adds the students and courses, hiding the student from a blind second marker.
func (s *Service) dress(ctx context.Context, a actor.Actor, vs []AppealView) error {
	if len(vs) == 0 {
		return nil
	}
	var students, offerings []uuid.UUID
	for _, v := range vs {
		students = append(students, v.StudentID)
		if !slices.Contains(offerings, v.OfferingID) {
			offerings = append(offerings, v.OfferingID)
		}
	}
	rows, err := s.d.Students.Rows(ctx, students)
	if err != nil {
		return err
	}
	courses, err := s.d.Registrations.Courses(ctx, offerings)
	if err != nil {
		return err
	}
	for i := range vs {
		vs[i].Course = courses[vs[i].OfferingID]
		if vs[i].blindTo(a.UserID) { // nothing that hints at the first result (review on PR #5)
			vs[i].Blinded, vs[i].PublishedTotal, vs[i].PublishedGrade, vs[i].Reason = true, 0, "", ""
			continue
		}
		for _, r := range rows {
			if r.ID == vs[i].StudentID {
				vs[i].Student = r
			}
		}
	}
	return nil
}

func (s *Service) appealRights(ctx context.Context, a actor.Actor, ap Appeal, sc Script) AppealRights {
	var r AppealRights
	switch ap.Status {
	case AppealFiled:
		ok := s.requireAppeal(ctx, access.AppealRecord, ap.FacultyID) == nil
		r.Send, r.Decline = ok, ok
	case AppealAtDean:
		if s.requireAppeal(ctx, access.AppealDecide, ap.FacultyID) == nil {
			if sc.Marked(a.UserID) {
				r.Why = "own_script"
			} else {
				r.Assign, r.Uphold, r.Change = true, true, true
			}
		}
	case AppealSecondMarking:
		r.Mark = ap.markedBy(a.UserID)
		if s.requireAppeal(ctx, access.AppealDecide, ap.FacultyID) == nil && !sc.Marked(a.UserID) {
			r.Assign = true // another marker, if this one can't
		}
	}
	return r
}

// File records a student's appeal against a published course grade (the Registry).
func (s *Service) File(ctx context.Context, in FileAppeal) (AppealView, error) {
	var id uuid.UUID
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		a, err := user(ctx)
		if err != nil {
			return err
		}
		row, err := s.d.Store.PublishedResult(ctx, in.Student, in.Offering)
		if err != nil {
			return err
		}
		if err := s.requireAppeal(ctx, access.AppealRecord, row.FacultyID); err != nil {
			return err
		}
		now := s.d.Clock.Now()
		ap, err := NewAppeal(row.PublishedLine, in.Offering, row.PublishedAt, in.Reason, a.UserID, now)
		if err != nil {
			return err
		}
		ap.SemesterID = row.SemesterID
		n, err := s.d.Store.NextAppealNumber(ctx, now.Year())
		if err != nil {
			return err
		}
		ap.Reference = AppealReference(now.Year(), n)
		if err := s.d.Store.InsertAppeal(ctx, ap); err != nil {
			return err
		}
		id = ap.ID
		return s.recordAppeal(ctx, AuditAppealFile, EventAppealFiled, nil, ap, "")
	})
	if err != nil {
		return AppealView{}, err
	}
	return s.GetAppeal(ctx, id)
}

// Send passes a filed appeal to the Dean (the Registry).
func (s *Service) Send(ctx context.Context, id uuid.UUID, version int) (AppealView, error) {
	return s.onAppeal(ctx, id, version, AuditAppealSend, func(ctx context.Context, ap *Appeal, a actor.Actor, _ Script) (string, error) {
		if err := s.requireAppeal(ctx, access.AppealRecord, ap.FacultyID); err != nil {
			return "", err
		}
		return "", ap.Send(a.UserID, s.d.Clock.Now())
	})
}

// Decline turns down a filed appeal, with why (the Registry).
func (s *Service) Decline(ctx context.Context, id uuid.UUID, version int, reason string) (AppealView, error) {
	return s.onAppeal(ctx, id, version, AuditAppealDecline, func(ctx context.Context, ap *Appeal, a actor.Actor, _ Script) (string, error) {
		if err := s.requireAppeal(ctx, access.AppealRecord, ap.FacultyID); err != nil {
			return "", err
		}
		return reason, ap.Decline(a.UserID, reason, s.d.Clock.Now())
	})
}

// Assign asks a second marker to re-mark the exam (the Dean).
func (s *Service) Assign(ctx context.Context, id uuid.UUID, version int, in AssignMarker) (AppealView, error) {
	return s.onAppeal(ctx, id, version, AuditAppealAssign, func(ctx context.Context, ap *Appeal, a actor.Actor, sc Script) (string, error) {
		if err := s.requireAppeal(ctx, access.AppealDecide, ap.FacultyID); err != nil {
			return "", err
		}
		if sc.Marked(a.UserID) {
			return "", ErrOwnScript
		}
		if ap.Status == AppealSecondMarking { // another marker: back with the Dean first
			ap.Status = AppealAtDean
		}
		ok, err := s.d.Staff.Active(ctx, in.Marker)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", ErrMarkerNotStaff
		}
		return in.Note, ap.Assign(sc, in.Marker, a.UserID, in.MarkBy, in.Blind, in.Note, s.today(), s.d.Clock.Now())
	})
}

// Mark records the second marker's exam mark (tenths).
func (s *Service) Mark(ctx context.Context, id uuid.UUID, version int, exam int) (AppealView, error) {
	return s.onAppeal(ctx, id, version, AuditAppealMark, func(_ context.Context, ap *Appeal, a actor.Actor, sc Script) (string, error) {
		return "", ap.Mark(sc, a.UserID, exam, s.d.Clock.Now())
	})
}

// Uphold confirms the published grade (the Dean); the log keeps it.
func (s *Service) Uphold(ctx context.Context, id uuid.UUID, version int, reason string) (AppealView, error) {
	return s.onAppeal(ctx, id, version, AuditAppealUphold, func(ctx context.Context, ap *Appeal, a actor.Actor, sc Script) (string, error) {
		if err := s.requireAppeal(ctx, access.AppealDecide, ap.FacultyID); err != nil {
			return "", err
		}
		if err := ap.Uphold(sc, a.UserID, reason, s.d.Clock.Now()); err != nil {
			return "", err
		}
		row, err := s.d.Store.PublishedResult(ctx, ap.StudentID, ap.OfferingID)
		if err != nil {
			return "", err
		}
		return reason, s.d.Store.InsertGradeChange(ctx, gradeChange(*ap, "upheld", row.Result, row.Result))
	})
}

// Change sets a new course mark (tenths), grades it under the rules, rewrites the student's
// published semester and logs the change (the Dean).
func (s *Service) Change(ctx context.Context, id uuid.UUID, version int, total int, reason string) (AppealView, error) {
	return s.onAppeal(ctx, id, version, AuditAppealChange, func(ctx context.Context, ap *Appeal, a actor.Actor, sc Script) (string, error) {
		if err := s.requireAppeal(ctx, access.AppealDecide, ap.FacultyID); err != nil {
			return "", err
		}
		p, ok, err := s.d.Grading.Policy(ctx, ap.FacultyID, ap.SemesterID)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", ErrNoPolicy
		}
		g, _ := p.Grade(total)
		if err := ap.Change(sc, a.UserID, total, g, reason, s.d.Clock.Now()); err != nil {
			return "", err
		}
		row, err := s.d.Store.PublishedResult(ctx, ap.StudentID, ap.OfferingID)
		if err != nil {
			return "", err
		}
		after := Regrade(p, row.Result, ap.OfferingID, total)
		if err := s.d.Store.UpdateResult(ctx, row.DeliberationID, after); err != nil {
			return "", err
		}
		c := gradeChange(*ap, "changed", row.Result, after)
		if err := s.d.Store.InsertGradeChange(ctx, c); err != nil {
			return "", err
		}
		if err := outbox.Publish(ctx, GradeChanged{ChangeID: c.ID, StudentID: c.StudentID, SemesterID: c.SemesterID, OfferingID: c.OfferingID, CourseCode: c.CourseCode, ToTotal: c.ToTotal,
			Kind: "changed", AppealID: &ap.ID}, 1); err != nil {
			return "", err
		}
		return reason, nil
	})
}

// onAppeal runs one change of an appeal: load (locked) → stale? → fn (who may, domain rule,
// side effects) → store → audit → outbox.
func (s *Service) onAppeal(ctx context.Context, id uuid.UUID, version int, action audit.Action,
	fn func(ctx context.Context, ap *Appeal, a actor.Actor, sc Script) (string, error)) (AppealView, error) {
	err := s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		a, err := user(ctx)
		if err != nil {
			return err
		}
		ap, err := s.d.Store.GetAppealForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !s.readsAppeals(ctx, ap.FacultyID) && !ap.markedBy(a.UserID) {
			return ErrAppealNotFound
		}
		if ap.Version != version {
			return ErrStaleVersion
		}
		sc, err := s.d.Marks.Script(ctx, ap.OfferingID, ap.StudentID)
		if err != nil {
			return err
		}
		before := ap
		reason, err := fn(ctx, &ap, a, sc)
		if err != nil {
			return err
		}
		ap.Version++
		ap.UpdatedAt = s.d.Clock.Now()
		if err := s.d.Store.UpdateAppeal(ctx, ap); err != nil {
			return err
		}
		return s.recordAppeal(ctx, action, EventAppealUpdated, &before, ap, strings.TrimSpace(reason))
	})
	if err != nil {
		return AppealView{}, err
	}
	return s.GetAppeal(ctx, id)
}

func gradeChange(ap Appeal, kind string, before, after StudentResult) GradeChange {
	id := ap.ID
	c := GradeChange{ID: uuid.New(), StudentID: ap.StudentID, DeliberationID: ap.DeliberationID, SemesterID: ap.SemesterID, FacultyID: ap.FacultyID,
		OfferingID: ap.OfferingID, CourseCode: ap.CourseCode, Kind: kind, AppealID: &id, FromTotal: ap.PublishedTotal, FromGrade: ap.PublishedGrade,
		ToTotal: ap.PublishedTotal, ToGrade: ap.PublishedGrade, FromGPA: before.GPA, ToGPA: after.GPA, FromOutcome: before.Outcome,
		ToOutcome: after.Outcome, Reason: ap.Decision, DecidedBy: *ap.DecidedBy, DecidedAt: *ap.DecidedAt}
	if ap.NewTotal != nil {
		c.ToTotal, c.ToGrade = *ap.NewTotal, ap.NewGrade
	}
	return c
}

// GradeChanges is the log of a semester's grades changed or confirmed after publication, in the
// faculties the caller reads, newest first.
func (s *Service) GradeChanges(ctx context.Context, semester uuid.UUID) ([]GradeChangeView, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []GradeChangeView
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		list, err := s.d.Store.GradeChanges(ctx, semester, 500)
		if err != nil {
			return err
		}
		var students, deciders []uuid.UUID
		sees := map[uuid.UUID]bool{}
		for _, c := range list {
			r, seen := sees[c.FacultyID]
			if !seen {
				r = s.readsAppeals(ctx, c.FacultyID)
				sees[c.FacultyID] = r
			}
			if r {
				out = append(out, GradeChangeView{GradeChange: c})
				students = append(students, c.StudentID)
				deciders = append(deciders, c.DecidedBy)
			}
		}
		if len(out) == 0 {
			return nil
		}
		rows, err := s.d.Students.Rows(ctx, students)
		if err != nil {
			return err
		}
		names, err := s.d.Staff.Names(ctx, deciders)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Decider = names[out[i].DecidedBy]
			for _, r := range rows {
				if r.ID == out[i].StudentID {
					out[i].Student = r
				}
			}
		}
		return nil
	})
	return out, err
}

// AppealsWaiting lists the appeals waiting on the caller (their Inbox, A-22): filed ones the
// Registry sends on, ones with the Dean, and ones they second-mark. Oldest first.
func (s *Service) AppealsWaiting(ctx context.Context, limit int) ([]AppealView, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	var out []AppealView
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		for _, st := range []AppealStatus{AppealFiled, AppealAtDean, AppealSecondMarking} {
			st := st
			list, err := s.d.Store.ListAppeals(ctx, AppealFilter{Status: &st, Limit: 500})
			if err != nil {
				return err
			}
			for _, ap := range list {
				var mine bool
				switch st {
				case AppealFiled:
					mine = s.requireAppeal(ctx, access.AppealRecord, ap.FacultyID) == nil
				case AppealAtDean:
					mine = s.requireAppeal(ctx, access.AppealDecide, ap.FacultyID) == nil
				default:
					mine = ap.markedBy(a.UserID)
				}
				if mine {
					out = append(out, AppealView{Appeal: ap})
				}
			}
		}
		slices.SortFunc(out, func(x, y AppealView) int { return x.Since().Compare(y.Since()) })
		if len(out) > limit {
			out = out[:limit]
		}
		return s.dress(ctx, a, out)
	})
	return out, err
}

// Since is when the appeal reached its current step.
func (a Appeal) Since() time.Time {
	switch {
	case a.Status == AppealSecondMarking && a.AssignedAt != nil:
		return *a.AssignedAt
	case a.Status == AppealAtDean && a.MarkedAt != nil:
		return *a.MarkedAt
	case a.Status == AppealAtDean && a.SentAt != nil:
		return *a.SentAt
	}
	return a.FiledAt
}

func (a Appeal) markedBy(user uuid.UUID) bool {
	return a.MarkerID != nil && *a.MarkerID == user && a.Status != AppealDeclined
}

// blindTo: the user is the blind second marker, and nothing else here.
func (v AppealView) blindTo(user uuid.UUID) bool {
	return v.Blind && v.MarkerID != nil && *v.MarkerID == user && v.DecidedBy == nil
}

// readsAppeals: whoever reads the faculty's results, records appeals or decides them.
func (s *Service) readsAppeals(ctx context.Context, faculty uuid.UUID) bool {
	if s.reads(ctx, faculty) {
		return true
	}
	for _, act := range []access.Action{access.AppealRecord, access.AppealDecide} {
		if s.requireAppeal(ctx, act, faculty) == nil {
			return true
		}
	}
	return false
}

func (s *Service) requireAppeal(ctx context.Context, act access.Action, faculty uuid.UUID) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "grade_appeal", OrgUnit: &faculty})
}

func (s *Service) recordAppeal(ctx context.Context, action audit.Action, event string, before *Appeal, after Appeal, reason string) error {
	var b any
	if before != nil {
		b = appealSummary(*before)
	}
	if err := audit.Record(ctx, action, "grade_appeal", after.ID, b, appealSummary(after), reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, AppealEvent{Type: event, AppealID: after.ID, StudentID: after.StudentID, SemesterID: after.SemesterID,
		FacultyID: after.FacultyID, OfferingID: after.OfferingID, Status: after.Status, Version: after.Version}, int64(after.Version))
}

// appealSummary is what the audit log keeps of an appeal's state.
func appealSummary(a Appeal) map[string]any {
	m := map[string]any{"status": a.Status, "course": a.CourseCode, "published": a.PublishedTotal, "version": a.Version}
	if a.MarkerID != nil {
		m["marker"] = *a.MarkerID
	}
	if a.SecondTotal != nil {
		m["secondTotal"] = *a.SecondTotal
	}
	if a.NewTotal != nil {
		m["newTotal"] = *a.NewTotal
	}
	return m
}

// AppealableCourse is one published course a student may still appeal (the Registry's file
// appeal drawer, A-21).
type AppealableCourse struct {
	CourseResult
	SemesterID uuid.UUID
	Title      Course
	ClosesOn   time.Time // the last day of the window (BR-ASSESS-014)
	OpenAppeal bool      // one is already in progress for it
}

// Appealable is a student's published courses with a grade whose appeal window is still open,
// for the Registry (appeals.record), newest semester first.
func (s *Service) Appealable(ctx context.Context, student uuid.UUID) ([]AppealableCourse, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []AppealableCourse
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		pubs, err := s.d.Store.PublishedFor(ctx, student)
		if err != nil {
			return err
		}
		now := s.d.Clock.Now()
		open := AppealFiled
		var offerings []uuid.UUID
		for i := len(pubs) - 1; i >= 0; i-- {
			p := pubs[i]
			if s.requireAppeal(ctx, access.AppealRecord, p.FacultyID) != nil {
				continue
			}
			closes := p.PublishedAt.AddDate(0, 0, AppealDays)
			if now.After(closes) {
				continue
			}
			for _, c := range p.Courses {
				if c.Total == nil || c.Letter == "" {
					continue
				}
				out = append(out, AppealableCourse{CourseResult: c, SemesterID: p.SemesterID, ClosesOn: closes})
				offerings = append(offerings, c.OfferingID)
			}
		}
		if len(out) == 0 {
			return nil
		}
		courses, err := s.d.Registrations.Courses(ctx, offerings)
		if err != nil {
			return err
		}
		var inProgress []Appeal
		for _, st := range []AppealStatus{open, AppealAtDean, AppealSecondMarking} {
			st := st
			list, err := s.d.Store.ListAppeals(ctx, AppealFilter{Status: &st, Limit: 500})
			if err != nil {
				return err
			}
			inProgress = append(inProgress, list...)
		}
		for i := range out {
			out[i].Title = courses[out[i].OfferingID]
			out[i].OpenAppeal = slices.ContainsFunc(inProgress, func(a Appeal) bool {
				return a.StudentID == student && a.OfferingID == out[i].OfferingID
			})
		}
		return nil
	})
	return out, err
}
