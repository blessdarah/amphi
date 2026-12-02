package transcript

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/audit"
	"unisys/internal/outbox"
	"unisys/internal/platform/actor"
	"unisys/internal/platform/apperr"
	"unisys/internal/platform/ids"
)

type Deps struct {
	Tx        Tx
	Store     Store
	Students  Students
	Results   Results
	Holds     Holds
	Calendar  Calendar
	Catalogue Catalogue
	Rules     Rules
	Access    access.Authorizer
	Clock     Clock
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Who does what (Admin Flows A-21): the Registrar records requests, issues, cancels and reissues
// documents (transcripts.issue) and reads them (transcripts.read). Anyone checks a verification
// code, without signing in (BR-LIFE-006). Every write runs in one transaction: load (locked) →
// who may → domain rule → store → audit → outbox.

// ---------- what a page sees ----------

// Row is one request in the queue.
type Row struct {
	Request
	Student Student
	Held    bool // a hold blocks the student's transcripts now
}

// View is one request with its student, what it would say if issued now (or what it says), its
// documents and what the caller may do.
type View struct {
	Request
	Student   Student
	Held      bool
	Content   Content    // the preview while requested; the document's content once issued
	Documents []Document // newest first: the one in force, then the ones it replaced
	Rights    Rights
}

// Rights is what the caller may do with the request now.
type Rights struct {
	Issue, Cancel, Reissue bool
}

// Queue filters requests: open (waiting, not held), held, issued, cancelled; "" every one.
const (
	QueueOpen      = "open"
	QueueHeld      = "held"
	QueueIssued    = "issued"
	QueueCancelled = "cancelled"
)

// Requests lists requests, newest first, of one queue ("" all), optionally one student's.
func (s *Service) Requests(ctx context.Context, queue string, student *uuid.UUID) ([]Row, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []Row
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.TranscriptRead); err != nil {
			return err
		}
		f := Filter{Student: student}
		switch queue {
		case QueueOpen, QueueHeld:
			st := StatusRequested
			f.Status = &st
		case QueueIssued:
			st := StatusIssued
			f.Status = &st
		case QueueCancelled:
			st := StatusCancelled
			f.Status = &st
		}
		rs, err := s.d.Store.List(ctx, f, 500)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, r := range rs {
			if !slices.Contains(ids, r.StudentID) {
				ids = append(ids, r.StudentID)
			}
		}
		students, err := s.d.Students.Students(ctx, ids)
		if err != nil {
			return err
		}
		held := map[uuid.UUID]bool{}
		for _, r := range rs {
			row := Row{Request: r, Student: students[r.StudentID]}
			if r.Status == StatusRequested {
				h, seen := held[r.StudentID]
				if !seen {
					if h, err = s.d.Holds.Blocks(ctx, r.StudentID); err != nil {
						return err
					}
					held[r.StudentID] = h
				}
				row.Held = h
			}
			if (queue == QueueOpen && row.Held) || (queue == QueueHeld && !row.Held) {
				continue
			}
			out = append(out, row)
		}
		return nil
	})
	return out, err
}

// Get is one request.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (View, error) {
	if _, err := user(ctx); err != nil {
		return View{}, err
	}
	var v View
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.TranscriptRead); err != nil {
			return err
		}
		r, err := s.d.Store.Get(ctx, id)
		if err != nil {
			return err
		}
		v, err = s.view(ctx, r)
		return err
	})
	return v, err
}

// view builds a request's page. Call inside a Tx.
func (s *Service) view(ctx context.Context, r Request) (View, error) {
	st, err := s.d.Students.Student(ctx, r.StudentID)
	if err != nil {
		return View{}, err
	}
	v := View{Request: r, Student: st}
	if v.Documents, err = s.d.Store.DocumentsFor(ctx, r.ID); err != nil {
		return View{}, err
	}
	issuer := s.require(ctx, access.TranscriptIssue) == nil
	switch r.Status {
	case StatusRequested:
		if v.Held, err = s.d.Holds.Blocks(ctx, r.StudentID); err != nil {
			return View{}, err
		}
		if v.Content, err = s.content(ctx, st, r.Kind, r.Language); err != nil && !isErr(err, ErrNoResults) {
			return View{}, err
		}
		v.Rights.Issue = issuer && !v.Held && (r.Kind != KindTranscript || len(v.Content.Semesters) > 0)
		v.Rights.Cancel = issuer
	case StatusIssued:
		if len(v.Documents) > 0 {
			v.Content = v.Documents[0].Content
			v.Rights.Reissue = issuer && (v.Documents[0].Status == DocValid || v.Documents[0].Status == DocSuperseded)
		}
	}
	return v, nil
}

// content is what a document of the kind would say about the student now. Call inside a Tx.
func (s *Service) content(ctx context.Context, st Student, kind Kind, language string) (Content, error) {
	c := Content{Name: st.Name, Matricule: st.Matricule, Level: st.Level, Status: st.Status, Language: language}
	p, err := s.d.Catalogue.Programme(ctx, st.ProgrammeID)
	if err != nil {
		return c, err
	}
	c.ProgrammeCode, c.ProgrammeEN, c.ProgrammeFR = p.Code, p.NameEN, p.NameFR
	if kind != KindTranscript {
		return c, nil
	}
	pub, err := s.d.Results.Published(ctx, st.ID)
	if err != nil {
		return c, err
	}
	if len(pub) == 0 {
		return c, ErrNoResults
	}
	var sems, offerings []uuid.UUID
	for _, ps := range pub {
		sems = append(sems, ps.SemesterID)
		for _, pc := range ps.Courses {
			offerings = append(offerings, pc.OfferingID)
		}
	}
	names, err := s.d.Calendar.Semesters(ctx, sems)
	if err != nil {
		return c, err
	}
	titles, err := s.d.Catalogue.CourseTitles(ctx, offerings)
	if err != nil {
		return c, err
	}
	for _, ps := range pub {
		n := names[ps.SemesterID]
		sem := Semester{SemesterID: ps.SemesterID, NameEN: n.NameEN, NameFR: n.NameFR, Year: n.Year, Level: ps.Level,
			Attempted: ps.Attempted, Earned: ps.Earned, GPA: ps.GPA, Outcome: ps.Outcome}
		for _, pc := range ps.Courses {
			t := titles[pc.OfferingID]
			sem.Courses = append(sem.Courses, Course{Code: pc.Code, TitleEN: t[0], TitleFR: t[1], Credits: pc.Credits, Total: pc.Total,
				Letter: pc.Letter, Point: pc.Point, Outcome: pc.Outcome})
		}
		c.Semesters = append(c.Semesters, sem)
		c.Attempted += ps.Attempted
		c.Earned += ps.Earned
	}
	last := pub[len(pub)-1]
	standing, ok, err := s.d.Rules.Standing(ctx, last.FacultyID, last.SemesterID)
	if err != nil {
		return c, err
	}
	if !ok {
		standing = Standing{Best: true, Round: func(f float64) float64 { return float64(int(f*100+0.5)) / 100 }}
	}
	c.CGPA = CGPA(c.Semesters, standing.Best, standing.Round)
	return c, nil
}

// FindStudents finds students for a new request, by name or matricule.
func (s *Service) FindStudents(ctx context.Context, query string, limit int) ([]Student, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []Student
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.TranscriptIssue); err != nil {
			return err
		}
		var err error
		out, err = s.d.Students.Find(ctx, strings.TrimSpace(query), limit)
		return err
	})
	return out, err
}

// ---------- the Registrar's work ----------

// NewRequest is what the Registrar records for a student.
type NewRequestInput struct {
	Student  uuid.UUID
	Kind     Kind
	Copies   int
	Language string
	Note     string
}

// Create records a request.
func (s *Service) Create(ctx context.Context, in NewRequestInput) (View, error) {
	a, err := user(ctx)
	if err != nil {
		return View{}, err
	}
	var r Request
	err = s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.TranscriptIssue); err != nil {
			return err
		}
		if _, err := s.d.Students.Student(ctx, in.Student); err != nil {
			return err
		}
		if r, err = NewRequest(in.Kind, in.Copies, in.Language, in.Note); err != nil {
			return err
		}
		year := s.d.Calendar.Year(ctx)
		n, err := s.d.Store.NextReference(ctx, in.Kind.prefix(), year)
		if err != nil {
			return err
		}
		r.ID, r.StudentID, r.Reference = ids.New(), in.Student, Reference(in.Kind, year, n)
		r.RequestedBy, r.RequestedAt = a.UserID, s.d.Clock.Now()
		if err := s.d.Store.Insert(ctx, r); err != nil {
			return err
		}
		return s.record(ctx, AuditRequest, EventRequested, nil, r, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, r.ID)
}

// Issue issues a request's document: refused while a hold blocks the student's transcripts
// (BR-FIN-002). What it says is frozen, with a new verification code (BR-LIFE-006).
func (s *Service) Issue(ctx context.Context, id uuid.UUID, version int) (View, error) {
	err := s.change(ctx, id, &version, func(ctx context.Context, r *Request, a actor.Actor) error {
		if r.Status != StatusRequested {
			return wrongStatus(r.Status, StatusRequested)
		}
		held, err := s.d.Holds.Blocks(ctx, r.StudentID)
		if err != nil {
			return err
		}
		if held {
			return ErrHeld
		}
		doc, err := s.document(ctx, *r, a.UserID)
		if err != nil {
			return err
		}
		before := *r
		if err := r.Issue(doc.ID, a.UserID, doc.IssuedAt); err != nil {
			return err
		}
		if err := s.d.Store.InsertDocument(ctx, doc); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, *r); err != nil {
			return err
		}
		return s.record(ctx, AuditIssue, EventIssued, &before, *r, "")
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// document makes a request's document as of now. Call inside a Tx.
func (s *Service) document(ctx context.Context, r Request, by uuid.UUID) (Document, error) {
	st, err := s.d.Students.Student(ctx, r.StudentID)
	if err != nil {
		return Document{}, err
	}
	c, err := s.content(ctx, st, r.Kind, r.Language)
	if err != nil {
		return Document{}, err
	}
	code, err := NewCode()
	if err != nil {
		return Document{}, err
	}
	return Document{ID: ids.New(), StudentID: r.StudentID, RequestID: r.ID, Kind: r.Kind, Code: code, Status: DocValid, Content: c,
		IssuedBy: by, IssuedAt: s.d.Clock.Now()}, nil
}

// Cancel withdraws a request, saying why.
func (s *Service) Cancel(ctx context.Context, id uuid.UUID, version int, reason string) (View, error) {
	err := s.change(ctx, id, &version, func(ctx context.Context, r *Request, a actor.Actor) error {
		before := *r
		if err := r.Cancel(reason, a.UserID, s.d.Clock.Now()); err != nil {
			return err
		}
		if err := s.d.Store.Update(ctx, *r); err != nil {
			return err
		}
		return s.record(ctx, AuditCancel, EventCancelled, &before, *r, r.CancelReason)
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// Reissue replaces an issued request's document with a new one, made from the results as they
// are now, with a new code; the old one is revoked and says so when checked (BR-LIFE-006).
func (s *Service) Reissue(ctx context.Context, id uuid.UUID, version int, reason string) (View, error) {
	err := s.change(ctx, id, &version, func(ctx context.Context, r *Request, a actor.Actor) error {
		if r.Status != StatusIssued || r.DocumentID == nil {
			return wrongStatus(r.Status, StatusIssued)
		}
		old, err := s.d.Store.GetDocumentForUpdate(ctx, *r.DocumentID)
		if err != nil {
			return err
		}
		held, err := s.d.Holds.Blocks(ctx, r.StudentID)
		if err != nil {
			return err
		}
		if held {
			return ErrHeld
		}
		doc, err := s.document(ctx, *r, a.UserID)
		if err != nil {
			return err
		}
		if err := old.Revoke(a.UserID, reason, &doc.ID, doc.IssuedAt); err != nil {
			return err
		}
		if err := s.d.Store.InsertDocument(ctx, doc); err != nil {
			return err
		}
		if err := s.d.Store.UpdateDocument(ctx, old); err != nil {
			return err
		}
		before := *r
		r.DocumentID = &doc.ID
		r.ReissueDue = false
		r.Version++
		if err := s.d.Store.Update(ctx, *r); err != nil {
			return err
		}
		return s.record(ctx, AuditReissue, EventRevoked, &before, *r, old.RevokeReason)
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, id)
}

// change loads a request (locked) for the Registrar, checks the version they read (nil: no
// check), then applies fn.
func (s *Service) change(ctx context.Context, id uuid.UUID, version *int, fn func(ctx context.Context, r *Request, a actor.Actor) error) error {
	a, err := user(ctx)
	if err != nil {
		return err
	}
	return s.d.Tx.Tx(ctx, func(ctx context.Context) error {
		if err := s.require(ctx, access.TranscriptIssue); err != nil {
			return err
		}
		r, err := s.d.Store.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if version != nil && r.Version != *version {
			return ErrStaleVersion
		}
		return fn(ctx, &r, a)
	})
}

// ---------- checking a code (public) ----------

// Verify is the document behind a code, as anyone checking it sees it: valid with what it says,
// or revoked. No sign-in (BR-LIFE-006).
func (s *Service) Verify(ctx context.Context, code string) (Document, error) {
	var d Document
	err := s.d.Tx.ReadTx(actor.With(ctx, actor.System(actor.KindSystem)), func(ctx context.Context) error {
		var err error
		d, err = s.d.Store.DocumentByCode(ctx, NormalCode(code))
		return err
	})
	return d, err
}

// ---------- the Inbox ----------

// Waiting lists the requests waiting on the caller to issue them (no hold blocks them), oldest
// first (their Inbox, A-22).
func (s *Service) Waiting(ctx context.Context, limit int) ([]Row, error) {
	if _, err := user(ctx); err != nil {
		return nil, err
	}
	var out []Row
	err := s.d.Tx.ReadTx(ctx, func(ctx context.Context) error {
		if s.require(ctx, access.TranscriptIssue) != nil {
			return nil
		}
		st := StatusRequested
		rs, err := s.d.Store.List(ctx, Filter{Status: &st}, 500)
		if err != nil {
			return err
		}
		due, err := s.d.Store.ReissuesDue(ctx, 500) // free reissues after a grade change (A-21)
		if err != nil {
			return err
		}
		rs = append(rs, due...)
		var ids []uuid.UUID
		for _, r := range rs {
			held, err := s.d.Holds.Blocks(ctx, r.StudentID)
			if err != nil {
				return err
			}
			if !held {
				out = append(out, Row{Request: r})
				ids = append(ids, r.StudentID)
			}
		}
		students, err := s.d.Students.Students(ctx, ids)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Student = students[out[i].StudentID]
		}
		return nil
	})
	slices.SortFunc(out, func(x, y Row) int { return x.RequestedAt.Compare(y.RequestedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, err
}

// ---------- helpers ----------

func (s *Service) require(ctx context.Context, act access.Action) error {
	return access.Require(ctx, s.d.Access, act, access.Resource{Type: "document_request"})
}

func (s *Service) record(ctx context.Context, action audit.Action, event string, before *Request, after Request, reason string) error {
	var b any
	if before != nil {
		b = summaryOf(*before)
	}
	if err := audit.Record(ctx, action, "document_request", after.ID, b, summaryOf(after), reason); err != nil {
		return err
	}
	return outbox.Publish(ctx, changed(event, after), int64(after.Version))
}

// summaryOf is what the audit log keeps of a request (never a grade).
func summaryOf(r Request) map[string]any {
	return map[string]any{"status": r.Status, "kind": r.Kind, "copies": r.Copies, "language": r.Language, "reference": r.Reference,
		"documentId": r.DocumentID, "reissueDue": r.ReissueDue, "version": r.Version}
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
