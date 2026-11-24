package admission

import (
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status is an application's place in State Machines §3.2 (LLD M05 §1).
type Status string

const (
	StatusDraft       Status = "draft"
	StatusSubmitted   Status = "submitted"
	StatusInVetting   Status = "in_vetting"
	StatusNeedsInfo   Status = "needs_info"
	StatusShortlisted Status = "shortlisted"
	StatusWaitlisted  Status = "waitlisted"
	StatusNotAdmitted Status = "not_admitted"
	StatusAdmitted    Status = "admitted"
	StatusWithdrawn   Status = "withdrawn"
)

// Decided: the officer has decided (shortlist, waitlist, not admit).
func (s Status) Decided() bool {
	return s == StatusShortlisted || s == StatusWaitlisted || s == StatusNotAdmitted
}

// Open: still waiting on the officer (blocks sending the faculty's list).
func (s Status) Open() bool {
	return s == StatusSubmitted || s == StatusInVetting || s == StatusNeedsInfo
}

// Personal is who the applicant says they are.
type Personal struct {
	FamilyName   string
	GivenNames   string
	DateOfBirth  *time.Time
	PlaceOfBirth string
	Sex          string // "", female, male
	Nationality  string
	Email        string
	Phone        string
}

func (p Personal) check() (Personal, error) {
	p.FamilyName, p.GivenNames = strings.TrimSpace(p.FamilyName), strings.TrimSpace(p.GivenNames)
	p.PlaceOfBirth, p.Nationality = strings.TrimSpace(p.PlaceOfBirth), strings.TrimSpace(p.Nationality)
	p.Email, p.Phone, p.Sex = strings.TrimSpace(p.Email), strings.TrimSpace(p.Phone), strings.ToLower(strings.TrimSpace(p.Sex))
	switch {
	case len(p.FamilyName) > 100 || len(p.GivenNames) > 100:
		return p, invalid("name", "at most 100 characters")
	case p.Sex != "" && p.Sex != "female" && p.Sex != "male":
		return p, invalid("sex", "female or male")
	case len(p.PlaceOfBirth) > 100 || len(p.Nationality) > 60:
		return p, invalid("placeOfBirth", "at most 100 characters")
	case len(p.Phone) > 20:
		return p, invalid("phone", "at most 20 characters")
	case p.Email != "" && !validEmail(p.Email):
		return p, invalid("email", "an email address")
	}
	return p, nil
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

// complete: what submitting needs.
func (p Personal) complete() bool {
	return p.FamilyName != "" && p.GivenNames != "" && p.DateOfBirth != nil && p.Email != ""
}

// Subject is one exam subject and its grade.
type Subject struct {
	Name  string `json:"name"`
	Grade string `json:"grade"`
}

// ExamResults are the applicant's school-leaving results (GCE A level, Baccalauréat …).
type ExamResults struct {
	Kind     string    `json:"kind"` // gce, bac, other
	Series   string    `json:"series,omitempty"`
	Session  string    `json:"session,omitempty"` // e.g. 2026
	Centre   string    `json:"centre,omitempty"`
	Subjects []Subject `json:"subjects"`
	Average  *float64  `json:"average,omitempty"`
}

func (e ExamResults) check() (ExamResults, error) {
	e.Kind, e.Series, e.Session, e.Centre = strings.TrimSpace(e.Kind), strings.TrimSpace(e.Series), strings.TrimSpace(e.Session), strings.TrimSpace(e.Centre)
	switch {
	case e.Kind != "gce" && e.Kind != "bac" && e.Kind != "other":
		return e, invalid("kind", "gce, bac or other")
	case len(e.Subjects) > 20:
		return e, invalid("subjects", "at most 20")
	case e.Average != nil && (*e.Average < 0 || *e.Average > 100):
		return e, invalid("average", "0 to 100")
	}
	if e.Subjects == nil {
		e.Subjects = []Subject{}
	}
	for n := range e.Subjects {
		s := &e.Subjects[n]
		s.Name, s.Grade = strings.TrimSpace(s.Name), strings.TrimSpace(s.Grade)
		if s.Name == "" || len(s.Name) > 80 || len(s.Grade) > 10 {
			return e, invalid("subjects", "a name (at most 80 characters) and a grade (at most 10)")
		}
	}
	return e, nil
}

// DocStatus is a document's review.
type DocStatus string

const (
	DocUploaded DocStatus = "uploaded"
	DocVerified DocStatus = "verified"
	DocRejected DocStatus = "rejected"
)

// Document is an uploaded document and its review.
type Document struct {
	Key        string
	FileID     uuid.UUID
	Status     DocStatus
	Reason     string     // why it was rejected
	Deadline   *time.Time // a clearer copy is due by then
	ReviewedBy *uuid.UUID
	ReviewedAt *time.Time
	UploadedAt time.Time
}

// Outcome is an officer's decision.
type Outcome string

const (
	OutcomeShortlist Outcome = "shortlist"
	OutcomeWaitlist  Outcome = "waitlist"
	OutcomeNotAdmit  Outcome = "not_admit"
)

// Application is one person's application to one intake (APP-2026-04187).
type Application struct {
	ID       uuid.UUID
	IntakeID uuid.UUID
	Number   string
	PersonID uuid.UUID
	UserID   uuid.UUID
	Status   Status
	Personal
	Exam      *ExamResults
	Choices   []uuid.UUID // programmes, 1st choice first
	Route     *Route      // the choices' route (all of one family)
	Documents []Document

	Score       *float64
	ScoreNote   string
	Flagged     bool
	FlagReason  string
	FeeRef      string
	FeePaidOn   *time.Time
	FeeRecorder *uuid.UUID

	DecisionProgrammeID *uuid.UUID // shortlisted or waitlisted for this programme
	DecisionReason      string
	DecidedBy           *uuid.UUID
	DecidedAt           *time.Time
	InfoDeadline        *time.Time
	LetterSentAt        *time.Time
	SubmittedAt         *time.Time
	WithdrawnAt         *time.Time

	Version   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Number renders APP-2026-04187.
func Number(year int, n int64) string { return fmt.Sprintf("APP-%d-%05d", year, n) }

// NewApplication is a draft, prefilled with what the applicant gave at sign-up.
func NewApplication(id, intake uuid.UUID, number string, person, user uuid.UUID, p Personal, now time.Time) Application {
	return Application{ID: id, IntakeID: intake, Number: number, PersonID: person, UserID: user, Status: StatusDraft, Personal: p,
		Choices: []uuid.UUID{}, Documents: []Document{}, Version: 1, CreatedAt: now, UpdatedAt: now}
}

func (a *Application) touch(now time.Time) { a.Version, a.UpdatedAt = a.Version+1, now }

func (a Application) editable() error {
	if a.Status != StatusDraft {
		return ErrNotEditable
	}
	return nil
}

// SavePersonal replaces the personal details of a draft.
func (a *Application) SavePersonal(p Personal, now time.Time) error {
	if err := a.editable(); err != nil {
		return err
	}
	p, err := p.check()
	if err != nil {
		return err
	}
	a.Personal = p
	a.touch(now)
	return nil
}

// SetChoices sets a draft's programme choices: 1 to the intake's max_choices, each one of the
// intake's programmes once, all of one route family.
func (a *Application) SetChoices(in Intake, choices []uuid.UUID, now time.Time) error {
	if err := a.editable(); err != nil {
		return err
	}
	route, err := CheckChoices(in, choices)
	if err != nil {
		return err
	}
	a.Choices, a.Route = slices.Clone(choices), &route
	a.touch(now)
	return nil
}

// CheckChoices is the choices rule; it returns the route of the 1st choice.
func CheckChoices(in Intake, choices []uuid.UUID) (Route, error) {
	if len(choices) == 0 || len(choices) > in.MaxChoices {
		return "", ErrChoiceCount(in.MaxChoices)
	}
	var route Route
	seen := map[uuid.UUID]bool{}
	for n, id := range choices {
		p, ok := in.Programme(id)
		if !ok {
			return "", ErrNotInIntake
		}
		if seen[id] {
			return "", ErrDuplicateChoice
		}
		seen[id] = true
		if n == 0 {
			route = p.Route
		} else if p.Route.Family() != route.Family() {
			return "", ErrRouteConflict
		}
	}
	return route, nil
}

// SetExam records a draft's exam results.
func (a *Application) SetExam(e ExamResults, now time.Time) error {
	if err := a.editable(); err != nil {
		return err
	}
	e, err := e.check()
	if err != nil {
		return err
	}
	a.Exam = &e
	a.touch(now)
	return nil
}

// Document is the uploaded document with this key.
func (a Application) Document(key string) (Document, bool) {
	for _, d := range a.Documents {
		if d.Key == key {
			return d, true
		}
	}
	return Document{}, false
}

func (a *Application) putDocument(d Document) {
	for n := range a.Documents {
		if a.Documents[n].Key == d.Key {
			a.Documents[n] = d
			return
		}
	}
	a.Documents = append(a.Documents, d)
}

// Upload attaches a file for one of the intake's documents: to a draft, or as the clearer copy
// asked for (needs_info: once no rejected document is left, the application goes back to
// vetting). It reports whether the application went back to vetting.
func (a *Application) Upload(spec DocumentSpec, file uuid.UUID, now time.Time) (bool, error) {
	switch a.Status {
	case StatusDraft:
	case StatusNeedsInfo:
		d, ok := a.Document(spec.Key)
		if !ok || d.Status != DocRejected {
			return false, ErrNotEditable
		}
	default:
		return false, ErrNotEditable
	}
	a.putDocument(Document{Key: spec.Key, FileID: file, Status: DocUploaded, UploadedAt: now})
	back := false
	if a.Status == StatusNeedsInfo && !a.anyRejected() {
		a.Status, a.InfoDeadline, back = StatusInVetting, nil, true
	}
	a.touch(now)
	return back, nil
}

func (a Application) anyRejected() bool {
	return slices.ContainsFunc(a.Documents, func(d Document) bool { return d.Status == DocRejected })
}

// RemoveDocument takes a document off a draft.
func (a *Application) RemoveDocument(key string, now time.Time) error {
	if err := a.editable(); err != nil {
		return err
	}
	n := slices.IndexFunc(a.Documents, func(d Document) bool { return d.Key == key })
	if n < 0 {
		return ErrDocumentNotFound
	}
	a.Documents = slices.Delete(a.Documents, n, n+1)
	a.touch(now)
	return nil
}

// Missing lists what still stops a draft being submitted.
func (a Application) Missing(in Intake) []string {
	var out []string
	if !a.complete() {
		out = append(out, "personal")
	}
	if len(a.Choices) == 0 {
		out = append(out, "choices")
	}
	if a.Exam == nil {
		out = append(out, "exam")
	}
	for _, d := range in.Documents {
		if _, ok := a.Document(d.Key); d.Required && !ok {
			out = append(out, "document:"+d.Key)
		}
	}
	return out
}

// Submit sends a complete draft. With no form fee it goes straight to vetting.
func (a *Application) Submit(in Intake, now time.Time) error {
	if err := a.editable(); err != nil {
		return err
	}
	if _, err := CheckChoices(in, a.Choices); err != nil {
		return err
	}
	if m := a.Missing(in); len(m) > 0 {
		return ErrIncomplete(m)
	}
	a.Status, a.SubmittedAt = StatusSubmitted, &now
	if in.FormFee.IsZero() {
		a.Status = StatusInVetting
	}
	a.touch(now)
	return nil
}

// Withdraw: the applicant gives up, before any decision.
func (a *Application) Withdraw(now time.Time) error {
	switch a.Status {
	case StatusDraft, StatusSubmitted, StatusInVetting, StatusNeedsInfo:
	default:
		return wrongStatus(a.Status, []Status{StatusDraft, StatusSubmitted, StatusInVetting, StatusNeedsInfo})
	}
	a.Status, a.WithdrawnAt = StatusWithdrawn, &now
	a.touch(now)
	return nil
}

// FeeSettled: the form fee is recorded, or the intake has none.
func (a Application) FeeSettled(in Intake) bool { return a.FeePaidOn != nil || in.FormFee.IsZero() }

// RecordFee: an officer records the form fee as paid. A submitted application goes to vetting.
func (a *Application) RecordFee(ref string, paidOn time.Time, by uuid.UUID, now time.Time) error {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 60 {
		return invalid("reference", "1 to 60 characters")
	}
	if a.Status == StatusDraft || a.Status == StatusWithdrawn {
		return wrongStatus(a.Status, "submitted or later")
	}
	if a.FeePaidOn != nil {
		return ErrFeeRecorded
	}
	a.FeeRef, a.FeePaidOn, a.FeeRecorder = ref, &paidOn, &by
	if a.Status == StatusSubmitted {
		a.Status = StatusInVetting
	}
	a.touch(now)
	return nil
}

// vetting: documents and scores are reviewed in vetting (and needs_info), with the fee recorded.
func (a Application) vetting(in Intake) error {
	if a.Status != StatusInVetting && a.Status != StatusNeedsInfo {
		return wrongStatus(a.Status, []Status{StatusInVetting, StatusNeedsInfo})
	}
	if !a.FeeSettled(in) {
		return ErrFeeNotRecorded
	}
	return nil
}

// VerifyDocument accepts an uploaded document.
func (a *Application) VerifyDocument(in Intake, key string, by uuid.UUID, now time.Time) error {
	if err := a.vetting(in); err != nil {
		return err
	}
	d, ok := a.Document(key)
	if !ok {
		return ErrDocumentNotFound
	}
	if d.Status != DocUploaded {
		return wrongStatus(d.Status, DocUploaded)
	}
	d.Status, d.Reason, d.Deadline, d.ReviewedBy, d.ReviewedAt = DocVerified, "", nil, &by, &now
	a.putDocument(d)
	a.touch(now)
	return nil
}

// RejectDocument asks for a clearer copy by a deadline: the application needs info until then.
func (a *Application) RejectDocument(in Intake, key, reason string, deadline time.Time, by uuid.UUID, now time.Time) error {
	if err := a.vetting(in); err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 500 {
		return invalid("reason", "1 to 500 characters")
	}
	if !deadline.After(now) {
		return invalid("deadline", "later than now")
	}
	d, ok := a.Document(key)
	if !ok {
		return ErrDocumentNotFound
	}
	if d.Status == DocRejected {
		return wrongStatus(d.Status, []DocStatus{DocUploaded, DocVerified})
	}
	d.Status, d.Reason, d.Deadline, d.ReviewedBy, d.ReviewedAt = DocRejected, reason, &deadline, &by, &now
	a.putDocument(d)
	if a.InfoDeadline == nil || deadline.After(*a.InfoDeadline) {
		a.InfoDeadline = &deadline
	}
	a.Status = StatusNeedsInfo
	a.touch(now)
	return nil
}

// ExpireInfo: the clearer copy didn't come by the deadline (the job).
func (a *Application) ExpireInfo(now time.Time) bool {
	if a.Status != StatusNeedsInfo || a.InfoDeadline == nil || !now.After(*a.InfoDeadline) {
		return false
	}
	a.Status, a.DecisionReason, a.DecidedAt, a.DecidedBy, a.DecisionProgrammeID = StatusNotAdmitted, ReasonDocuments, &now, nil, nil
	a.touch(now)
	return true
}

// ReasonDocuments is the decision reason the needs-info job writes.
const ReasonDocuments = "documents"

// ReasonArchived is the reason written to waitlisted applications when the intake is archived.
const ReasonArchived = "intake_archived"

// scorable: a score may be set while vetting or decided, until the faculty's list is sent.
func (a Application) scorable(in Intake) error {
	if a.Status != StatusInVetting && a.Status != StatusNeedsInfo && !a.Status.Decided() {
		return wrongStatus(a.Status, "in vetting or decided")
	}
	if !a.FeeSettled(in) {
		return ErrFeeNotRecorded
	}
	return nil
}

// SetScore records the selection score, 0 to 100.
func (a *Application) SetScore(in Intake, score float64, note string, now time.Time) error {
	if err := a.scorable(in); err != nil {
		return err
	}
	if score < 0 || score > 100 {
		return invalid("score", "0 to 100")
	}
	note = strings.TrimSpace(note)
	if len(note) > 500 {
		return invalid("note", "at most 500 characters")
	}
	s := float64(int64(score*100+0.5)) / 100
	a.Score, a.ScoreNote = &s, note
	a.touch(now)
	return nil
}

// Flag marks an application for a second look; Unflag clears it.
func (a *Application) Flag(reason string, now time.Time) error {
	if a.Status == StatusDraft {
		return wrongStatus(a.Status, "submitted or later")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 500 {
		return invalid("reason", "1 to 500 characters")
	}
	a.Flagged, a.FlagReason = true, reason
	a.touch(now)
	return nil
}

func (a *Application) Unflag(now time.Time) error {
	if !a.Flagged {
		return nil
	}
	a.Flagged, a.FlagReason = false, ""
	a.touch(now)
	return nil
}

// Decide shortlists or waitlists the application for one of its programmes (default: the 1st
// choice), or doesn't admit it (a reason is required). Shortlisting and waitlisting need the
// fee, a score and every document verified; not admitting needs none of them (a fee never
// paid is a reason). A decision changes freely until the faculty's list is sent (the service
// checks the list).
func (a *Application) Decide(in Intake, o Outcome, programme *uuid.UUID, reason string, by uuid.UUID, now time.Time) error {
	switch a.Status {
	case StatusSubmitted, StatusInVetting, StatusNeedsInfo, StatusShortlisted, StatusWaitlisted, StatusNotAdmitted:
	default:
		return wrongStatus(a.Status, "submitted, in vetting or decided")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return invalid("reason", "at most 500 characters")
	}
	switch o {
	case OutcomeNotAdmit:
		if reason == "" {
			return ErrReasonRequired
		}
		a.Status, a.DecisionProgrammeID = StatusNotAdmitted, nil
	case OutcomeShortlist, OutcomeWaitlist:
		if a.Status == StatusSubmitted || !a.FeeSettled(in) {
			return ErrFeeNotRecorded
		}
		if a.Status == StatusNeedsInfo || a.anyRejected() || len(a.Documents) == 0 && hasRequired(in) {
			return ErrDocumentsNotVerified
		}
		for _, d := range a.Documents {
			if d.Status != DocVerified {
				return ErrDocumentsNotVerified
			}
		}
		if a.Score == nil {
			return ErrNoScore
		}
		p := a.Choices[0]
		if programme != nil {
			if !slices.Contains(a.Choices, *programme) {
				return ErrNotAChoice
			}
			p = *programme
		}
		a.DecisionProgrammeID = &p
		a.Status = StatusShortlisted
		if o == OutcomeWaitlist {
			a.Status = StatusWaitlisted
		}
	default:
		return invalid("outcome", "shortlist, waitlist or not_admit")
	}
	a.DecisionReason, a.DecidedBy, a.DecidedAt, a.InfoDeadline = reason, &by, &now, nil
	a.touch(now)
	return nil
}

func hasRequired(in Intake) bool {
	return slices.ContainsFunc(in.Documents, func(d DocumentSpec) bool { return d.Required })
}

// Reopen undoes a decision (before the list is sent): back to vetting.
func (a *Application) Reopen(now time.Time) error {
	if !a.Status.Decided() {
		return wrongStatus(a.Status, []Status{StatusShortlisted, StatusWaitlisted, StatusNotAdmitted})
	}
	a.Status, a.DecisionProgrammeID, a.DecisionReason, a.DecidedBy, a.DecidedAt = StatusInVetting, nil, "", nil, nil
	a.touch(now)
	return nil
}

// Admit: an offer was made (letters for the shortlisted, a waitlist offer for the waitlisted).
func (a *Application) Admit(now time.Time) error {
	if a.Status != StatusShortlisted && a.Status != StatusWaitlisted {
		return wrongStatus(a.Status, []Status{StatusShortlisted, StatusWaitlisted})
	}
	a.Status = StatusAdmitted
	a.touch(now)
	return nil
}

// EndWaitlist: the intake was archived with the application still waitlisted.
func (a *Application) EndWaitlist(now time.Time) bool {
	if a.Status != StatusWaitlisted {
		return false
	}
	a.Status, a.DecisionReason, a.DecidedAt, a.DecidedBy = StatusNotAdmitted, ReasonArchived, &now, nil
	a.touch(now)
	return true
}

// Faculties of the programmes an application touches: its choices (the Dean reads and decides
// applications with a choice in the faculty).
func (a Application) Touches(facultyOf map[uuid.UUID]uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, p := range a.Choices {
		if f, ok := facultyOf[p]; ok && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// RankWaitlist orders waitlisted applications for a programme: highest score first, ties by the
// earlier submission (LLD M05 §1).
func RankWaitlist(apps []Application) []Application {
	out := slices.Clone(apps)
	slices.SortStableFunc(out, func(x, y Application) int {
		sx, sy := score(x), score(y)
		switch {
		case sx > sy:
			return -1
		case sx < sy:
			return 1
		}
		tx, ty := submitted(x), submitted(y)
		return tx.Compare(ty)
	})
	return out
}

func score(a Application) float64 {
	if a.Score == nil {
		return -1
	}
	return *a.Score
}

func submitted(a Application) time.Time {
	if a.SubmittedAt == nil {
		return time.Time{}
	}
	return *a.SubmittedAt
}
