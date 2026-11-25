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
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/clock"
	"unisys/internal/platform/ids"
)

type Deps struct {
	Tx            Tx
	Store         Store
	Registrations Registrations
	Marks         Marks
	Students      Students
	Grading       Grading
	Programmes    Programmes
	Staff         Staff
	Access        access.Authorizer
	Clock         clock.Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Who does what (Admin Flows A-20, Lecturer Flows L-19): the Dean convenes a cohort's jury once
// every sheet is approved (results.convene). The jury's members, while their membership lasts,
// set outcomes apart from the proposal with a reason; no role is needed, the deliberation
// names them (BR-ACCESS-004). The president signs the minutes. The Registrar publishes
// (results.publish), never someone who approved one of the sheets (BR-ACCESS-002). Deans,
// Vice-Deans, the Registrar, the Director of Academic Affairs and the DVC teaching read the
// results of their scope (results.read). Every write runs in one transaction: load (locked) →
// who may → domain rule → store → audit → outbox.

// ---------- what a page sees ----------

// CohortBoard is one cohort of a semester: where its marks are and its deliberation, if any.
type CohortBoard struct {
	Cohort
	Programme    Programme
	Readiness    Readiness
	Deliberation *Deliberation // nil until convened
	CanConvene   bool
}

// View is a deliberation with its sheet and what the caller may do.
type View struct {
	Deliberation
	Programme Programme
	Readiness Readiness       // the cohort's sheets now
	Courses   []Course        // the sheet's columns, by code
	Students  []StudentResult // live while open; as signed afterwards
	Graded    bool            // academic rules are in force for the semester's year (A-08)
	Rights    Rights
	Names     map[uuid.UUID]string // the jury, whoever convened, signed, published or decided
}

// Rights is what the caller may do with the deliberation now. Why says why publishing isn't
// theirs when they could otherwise: "own_approval" (BR-ACCESS-002).
type Rights struct {
	Decide, Sign, Publish bool
	Why                   string
}

// Cohorts is a semester's cohorts the caller reads or sits a jury for, with where their marks
// are (BR-ASSESS-012) and their deliberation.
func (s *Service) Cohorts(ctx context.Context, semester uuid.UUID) ([]CohortBoard, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	today := s.today()
	var out []CohortBoard
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		cohorts, err := s.d.Registrations.Cohorts(ctx, semester)
		if err != nil {
			return err
		}
		dels, err := s.d.Store.ForSemester(ctx, semester)
		if err != nil {
			return err
		}
		statuses, err := s.d.Marks.Statuses(ctx, semester)
		if err != nil {
			return err
		}
		for _, c := range cohorts {
			var d *Deliberation
			for i := range dels {
				if dels[i].ProgrammeID == c.ProgrammeID && dels[i].Level == c.Level {
					d = &dels[i]
				}
			}
			if !s.reads(ctx, c.FacultyID) && (d == nil || !d.Sits(a.UserID, today)) {
				continue
			}
			lines, err := s.d.Registrations.Lines(ctx, semester, c.ProgrammeID, c.Level)
			if err != nil {
				return err
			}
			courses, err := s.d.Registrations.Courses(ctx, offeringsOf(lines))
			if err != nil {
				return err
			}
			p, err := s.d.Programmes.Programme(ctx, c.ProgrammeID)
			if err != nil {
				return err
			}
			b := CohortBoard{Cohort: c, Programme: p, Readiness: Ready(lines, courses, statuses), Deliberation: d}
			b.CanConvene = d == nil && b.Readiness.Ready() && s.require(ctx, access.ResultsConvene, c.FacultyID) == nil
			out = append(out, b)
		}
		return nil
	})
	slices.SortFunc(out, func(x, y CohortBoard) int {
		if c := strings.Compare(x.Programme.Code, y.Programme.Code); c != 0 {
			return c
		}
		return x.Level - y.Level
	})
	return out, err
}

// Get is one deliberation with its sheet.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	var v View
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		d, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		if err := s.canRead(ctx, a, d); err != nil {
			return err
		}
		v, err = s.view(ctx, a, d)
		return err
	})
	return v, err
}

// view builds a deliberation's page. Call inside a Tx.
func (s *Service) view(ctx context.Context, a actor.Actor, d Deliberation) (View, error) {
	sh, err := s.sheet(ctx, d)
	if err != nil {
		return View{}, err
	}
	p, err := s.d.Programmes.Programme(ctx, d.ProgrammeID)
	if err != nil {
		return View{}, err
	}
	v := View{Deliberation: d, Programme: p, Readiness: sh.readiness, Courses: sh.courses, Students: sh.students, Graded: sh.graded}
	if d.Status != StatusOpen {
		v.Students = s.named(ctx, d.Results, sh.students)
	}
	people := []uuid.UUID{d.ConvenedBy}
	for _, m := range d.Members {
		people = append(people, m.UserID)
	}
	for _, x := range []*uuid.UUID{d.SignedBy, d.PublishedBy} {
		if x != nil {
			people = append(people, *x)
		}
	}
	for _, r := range v.Students {
		if r.DecidedBy != nil && !slices.Contains(people, *r.DecidedBy) {
			people = append(people, *r.DecidedBy)
		}
	}
	if v.Names, err = s.d.Staff.Names(ctx, people); err != nil {
		return View{}, err
	}
	today := s.today()
	sits := d.Sits(a.UserID, today)
	v.Rights.Decide = d.Status == StatusOpen && sits && sh.graded
	v.Rights.Sign = v.Rights.Decide && d.President() == a.UserID && sh.readiness.Ready()
	if d.Status == StatusSigned && s.require(ctx, access.ResultsPublish, d.FacultyID) == nil {
		if approvedAny(sh.sheets, a.UserID) {
			v.Rights.Why = "own_approval"
		} else {
			v.Rights.Publish = true
		}
	}
	return v, nil
}

// named gives the frozen results the students' names and matricules from the live sheet.
func (s *Service) named(_ context.Context, frozen, live []StudentResult) []StudentResult {
	byID := map[uuid.UUID]Student{}
	for _, r := range live {
		byID[r.ID] = r.Student
	}
	out := make([]StudentResult, 0, len(frozen))
	for _, r := range frozen {
		if st, ok := byID[r.ID]; ok {
			r.Student = st
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y StudentResult) int { return strings.Compare(x.Matricule, y.Matricule) })
	return out
}

// cohortSheet is a cohort's marks worked out under the rules.
type cohortSheet struct {
	readiness Readiness
	courses   []Course
	sheets    map[uuid.UUID]Sheet
	students  []StudentResult
	graded    bool
}

// sheet reads a cohort's registrations and marks and computes its results. Call inside a Tx.
func (s *Service) sheet(ctx context.Context, d Deliberation) (cohortSheet, error) {
	var out cohortSheet
	lines, err := s.d.Registrations.Lines(ctx, d.SemesterID, d.ProgrammeID, d.Level)
	if err != nil {
		return out, err
	}
	offerings := offeringsOf(lines)
	courses, err := s.d.Registrations.Courses(ctx, offerings)
	if err != nil {
		return out, err
	}
	want := map[uuid.UUID][]uuid.UUID{}
	var studentIDs []uuid.UUID
	for _, l := range lines {
		want[l.OfferingID] = append(want[l.OfferingID], l.StudentID)
		if !slices.Contains(studentIDs, l.StudentID) {
			studentIDs = append(studentIDs, l.StudentID)
		}
	}
	if out.sheets, err = s.d.Marks.Sheets(ctx, want); err != nil {
		return out, err
	}
	out.readiness = Ready(lines, courses, out.sheets)
	for _, c := range out.readiness.Courses {
		out.courses = append(out.courses, c.Course)
	}
	students, err := s.d.Students.Rows(ctx, studentIDs)
	if err != nil {
		return out, err
	}
	slices.SortFunc(students, func(x, y Student) int { return strings.Compare(x.Matricule, y.Matricule) })
	p, ok, err := s.d.Grading.Policy(ctx, d.FacultyID, d.SemesterID)
	if err != nil {
		return out, err
	}
	out.graded = ok
	if !ok {
		for _, st := range students {
			out.students = append(out.students, StudentResult{Student: st})
		}
		return out, nil
	}
	out.students = Compute(p, students, lines, courses, out.sheets, d.Decisions)
	return out, nil
}

// ---------- convening (the Dean) ----------

// Convene is what the Dean sets up for a cohort's jury.
type Convene struct {
	Semester, Programme uuid.UUID
	Level               int
	President           uuid.UUID
	Members             []uuid.UUID
	EndsOn              time.Time // a date
}

// Convene opens a cohort's deliberation once every one of its sheets is approved (BR-ASSESS-012).
func (s *Service) Convene(ctx context.Context, in Convene) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	var d Deliberation
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		cohorts, err := s.d.Registrations.Cohorts(ctx, in.Semester)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(cohorts, func(c Cohort) bool { return c.ProgrammeID == in.Programme && c.Level == in.Level })
		if i < 0 {
			return ErrNoCohort
		}
		c := cohorts[i]
		if err := s.require(ctx, access.ResultsConvene, c.FacultyID); err != nil {
			return err
		}
		members, err := NewJury(in.President, in.Members, in.EndsOn, s.today())
		if err != nil {
			return err
		}
		now := s.d.Clock.Now()
		d = Deliberation{ID: ids.New(), SemesterID: in.Semester, ProgrammeID: in.Programme, FacultyID: c.FacultyID, Level: in.Level,
			Status: StatusOpen, EndsOn: in.EndsOn, ConvenedBy: a.UserID, ConvenedAt: now, Members: members, Version: 1,
			CreatedAt: now, UpdatedAt: now}
		sh, err := s.sheet(ctx, d)
		if err != nil {
			return err
		}
		if !sh.graded {
			return ErrNoRules
		}
		if !sh.readiness.Ready() {
			return notReady(sh.readiness)
		}
		for _, m := range members {
			ok, err := s.d.Staff.Active(ctx, m.UserID)
			if err != nil {
				return err
			}
			if !ok {
				e := *ErrUnknownMember
				e.Params = map[string]any{"userId": m.UserID}
				return &e
			}
		}
		if err := s.d.Store.Insert(ctx, d); err != nil {
			return err
		}
		return s.record(ctx, AuditConvene, EventConvened, nil, d, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, d.ID)
}

func notReady(r Readiness) error {
	e := *ErrNotReady
	e.Params = map[string]any{"approved": r.Approved, "courses": len(r.Courses)}
	return &e
}

// FindStaff finds active staff to sit on a jury of the faculty, by name, email or staff number
// (the Dean, convening).
func (s *Service) FindStaff(ctx context.Context, faculty uuid.UUID, query string, limit int) ([]Person, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []Person
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.ResultsConvene, faculty); err != nil {
			return err
		}
		var err error
		out, err = s.d.Staff.Search(ctx, query, limit)
		return err
	})
	return out, err
}

// ---------- the jury ----------

// Decide sets one student's outcome (a jury member, while the deliberation is open). Choosing
// the proposal clears the jury's decision; anything else needs a reason (BR-ASSESS-013). No
// version: members decide different students at the same time, and the last write wins per
// student.
func (s *Service) Decide(ctx context.Context, id, student uuid.UUID, outcome Outcome, reason string) (View, error) {
	err := s.jury(ctx, id, nil, false, func(ctx context.Context, d *Deliberation, a actor.Actor, sh cohortSheet) error {
		i := slices.IndexFunc(sh.students, func(r StudentResult) bool { return r.ID == student })
		if i < 0 {
			return ErrUnknownStudent
		}
		before := decisionOf(*d, student)
		if err := d.Decide(student, sh.students[i].Proposal, outcome, reason, a.UserID, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.SetDecisions(ctx, *d); err != nil {
			return err
		}
		d.Version++
		d.UpdatedAt = s.d.Clock.Now()
		if err := s.d.Store.Update(ctx, *d); err != nil {
			return err
		}
		if err := audit.Record(ctx, AuditDecide, "deliberation", d.ID, before, decisionOf(*d, student), strings.TrimSpace(reason)); err != nil {
			return err
		}
		return outbox.Publish(ctx, changed(EventDecided, *d), int64(d.Version))
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// decisionOf is what the audit log keeps of one student's outcome.
func decisionOf(d Deliberation, student uuid.UUID) map[string]any {
	for _, x := range d.Decisions {
		if x.StudentID == student {
			return map[string]any{"studentId": student, "outcome": x.Outcome, "reason": x.Reason}
		}
	}
	return map[string]any{"studentId": student, "outcome": "proposal"}
}

// Sign freezes the results (the president, every sheet still approved).
func (s *Service) Sign(ctx context.Context, id uuid.UUID, version int, minutes string) (View, error) {
	err := s.jury(ctx, id, &version, true, func(ctx context.Context, d *Deliberation, a actor.Actor, sh cohortSheet) error {
		if !sh.readiness.Ready() {
			return notReady(sh.readiness)
		}
		before := *d
		if err := d.Sign(a.UserID, minutes, sh.students, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, *d); err != nil {
			return err
		}
		if err := s.d.Store.SetResults(ctx, *d); err != nil {
			return err
		}
		return s.record(ctx, AuditSign, EventSigned, &before, *d, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// jury loads a deliberation (locked) for a member who sits on it today (the president when
// president is set), checks the version they read (nil: no check), works out its sheet and
// applies fn.
func (s *Service) jury(ctx context.Context, id uuid.UUID, version *int, president bool,
	fn func(ctx context.Context, d *Deliberation, a actor.Actor, sh cohortSheet) error) error {
	a, err := user(ctx)
	if err != nil {
		return err
	}
	return s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		d, err := s.d.Store.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !d.Sits(a.UserID, s.today()) {
			if s.canRead(ctx, a, d) != nil {
				return ErrNotFound
			}
			return ErrNotJury
		}
		if president && d.President() != a.UserID {
			return ErrNotPresident
		}
		if version != nil && d.Version != *version {
			return ErrStaleVersion
		}
		if d.Status != StatusOpen {
			return wrongStatus(d.Status, StatusOpen)
		}
		sh, err := s.sheet(ctx, d)
		if err != nil {
			return err
		}
		if !sh.graded {
			return ErrNoRules
		}
		return fn(ctx, &d, a, sh)
	})
}

// ---------- publication (the Registrar) ----------

// Publish gives the signed results to the students, who are told they are out (never what
// they are, BR-ACCESS-007). Nobody who approved one of the sheets publishes (BR-ACCESS-002).
func (s *Service) Publish(ctx context.Context, id uuid.UUID, version int) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		d, err := s.d.Store.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := s.require(ctx, access.ResultsPublish, d.FacultyID); err != nil {
			if s.canRead(ctx, a, d) != nil {
				return ErrNotFound
			}
			return err
		}
		if d.Version != version {
			return ErrStaleVersion
		}
		if d.Status != StatusSigned {
			return wrongStatus(d.Status, StatusSigned)
		}
		sheets, err := s.d.Marks.Sheets(ctx, frozenStudents(d))
		if err != nil {
			return err
		}
		if approvedAny(sheets, a.UserID) {
			return ErrOwnApproval
		}
		before := d
		if err := d.Publish(a.UserID, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, d); err != nil {
			return err
		}
		if err := s.record(ctx, AuditPublish, EventPublished, &before, d, ""); err != nil {
			return err
		}
		for _, r := range d.Results {
			if err := outbox.Publish(ctx, Published{StudentID: r.ID, DeliberationID: d.ID, SemesterID: d.SemesterID}, 1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// frozenStudents is, per offering, the students of the signed results.
func frozenStudents(d Deliberation) map[uuid.UUID][]uuid.UUID {
	out := map[uuid.UUID][]uuid.UUID{}
	for _, r := range d.Results {
		for _, c := range r.Courses {
			out[c.OfferingID] = append(out[c.OfferingID], r.ID)
		}
	}
	return out
}

func approvedAny(sheets map[uuid.UUID]Sheet, user uuid.UUID) bool {
	for _, sh := range sheets {
		if slices.Contains(sh.Approvers, user) {
			return true
		}
	}
	return false
}

// ---------- the Inbox ----------

// Step is what a deliberation waits on someone for.
type Step string

const (
	StepSign    Step = "sign"    // the president signs the minutes
	StepPublish Step = "publish" // the Registrar publishes
)

// Waiting is one deliberation waiting on the caller.
type Waiting struct {
	Deliberation
	Programme Programme
	Step      Step
	Since     time.Time
}

// Waiting lists the deliberations waiting on the caller (their Inbox, A-22): open ones they
// preside over, and signed ones they may publish. Oldest first.
func (s *Service) Waiting(ctx context.Context, limit int) ([]Waiting, error) {
	a, err := user(ctx)
	if err != nil {
		return nil, err
	}
	today := s.today()
	var out []Waiting
	err = s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		open, err := s.d.Store.InStatus(ctx, StatusOpen, 500)
		if err != nil {
			return err
		}
		for _, d := range open {
			if d.President() == a.UserID && d.Sits(a.UserID, today) {
				out = append(out, Waiting{Deliberation: d, Step: StepSign, Since: d.ConvenedAt})
			}
		}
		signed, err := s.d.Store.InStatus(ctx, StatusSigned, 500)
		if err != nil {
			return err
		}
		for _, d := range signed {
			if s.require(ctx, access.ResultsPublish, d.FacultyID) == nil {
				out = append(out, Waiting{Deliberation: d, Step: StepPublish, Since: timeOf(d.SignedAt)})
			}
		}
		slices.SortFunc(out, func(x, y Waiting) int { return x.Since.Compare(y.Since) })
		if len(out) > limit {
			out = out[:limit]
		}
		for i := range out {
			if out[i].Programme, err = s.d.Programmes.Programme(ctx, out[i].ProgrammeID); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// ---------- helpers ----------

// today is the clock's date, at midnight UTC like a stored date.
func (s *Service) today() time.Time {
	y, m, d := s.d.Clock.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Service) reads(ctx context.Context, faculty uuid.UUID) bool {
	for _, act := range []access.Action{access.ResultsRead, access.ResultsConvene, access.ResultsPublish} {
		if s.require(ctx, act, faculty) == nil {
			return true
		}
	}
	return false
}

// canRead: the jury while it sits, and whoever reads, convenes or publishes the faculty's results.
func (s *Service) canRead(ctx context.Context, a actor.Actor, d Deliberation) error {
	if d.Sits(a.UserID, s.today()) || s.reads(ctx, d.FacultyID) {
		return nil
	}
	return apperr.Forbidden()
}

func (s *Service) require(ctx context.Context, act access.Action, faculty uuid.UUID) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "deliberation", OrgUnit: &faculty})
}

func (s *Service) record(ctx context.Context, action audit.Action, event string, before *Deliberation, after Deliberation, reason string) error {
	var b any
	if before != nil {
		b = summaryOf(*before)
	}
	if err := audit.Record(ctx, action, "deliberation", after.ID, b, summaryOf(after), reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, changed(event, after), int64(after.Version))
}

// summaryOf is what the audit log keeps of a deliberation's state.
func summaryOf(d Deliberation) map[string]any {
	return map[string]any{"status": d.Status, "members": d.Members, "endsOn": d.EndsOn.Format(time.DateOnly), "minutes": d.Minutes,
		"version": d.Version}
}

func offeringsOf(lines []Line) []uuid.UUID {
	var out []uuid.UUID
	for _, l := range lines {
		if !slices.Contains(out, l.OfferingID) {
			out = append(out, l.OfferingID)
		}
	}
	return out
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func user(ctx context.Context) (actor.Actor, error) {
	a, ok := actor.From(ctx)
	if !ok || a.Kind != actor.KindUser {
		return actor.Actor{}, apperr.Unauthorized()
	}
	return a, nil
}
