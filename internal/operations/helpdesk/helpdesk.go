// Package helpdesk is M27 Requests & helpdesk, first slice (PRD Wave 3 M27, Student Flows S-25,
// Admin Flows A-36, State Machines 8.1, BR-OPS-001): a student raises a request in a category,
// with the context of the gate that sent them when there is one; the category routes it to an
// office (the role that answers, at the student's faculty or department or for the whole
// school), names who late requests go to and sets the response target the student sees. The
// office picks it up, replies, asks the student (the clock pauses), adds notes the student
// doesn't see and resolves it; the student answers, reopens it within the reopen period or
// confirms it. The head of the office reassigns late requests. Letters as verifiable PDFs
// (US-M27-07) and contributor offices come later; record corrections stay in M06 (S-04).
package helpdesk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/access"
	"unisys/internal/platform/apperr"
)

// ---------- categories ----------

// Office is who answers a category's requests.
type Office string

const (
	OfficeRegistry       Office = "registry"
	OfficeBursary        Office = "bursary"
	OfficeFaculty        Office = "faculty"
	OfficeDepartment     Office = "department"
	OfficeIT             Office = "it"
	OfficeFacilities     Office = "facilities"
	OfficeStudentAffairs Office = "student_affairs"
	OfficeLibrary        Office = "library"
	OfficeOther          Office = "other"
)

var Offices = []Office{OfficeRegistry, OfficeBursary, OfficeFaculty, OfficeDepartment, OfficeIT, OfficeFacilities, OfficeStudentAffairs,
	OfficeLibrary, OfficeOther}

func (o Office) Valid() bool { return slices.Contains(Offices, o) }

// Scope is which part of the office answers: the whole school's, or the student's faculty's or
// department's.
type Scope string

const (
	ScopeInstitution Scope = "institution"
	ScopeFaculty     Scope = "faculty"
	ScopeDepartment  Scope = "department"
)

func (s Scope) Valid() bool {
	return s == ScopeInstitution || s == ScopeFaculty || s == ScopeDepartment
}

// Gates a category can open from ("Need help?" on the gate's screen, US-M27-02).
var Gates = []string{"registration", "fees", "results", "transcripts", "records", "hall"}

const (
	MaxName       = 80
	MaxSubject    = 160
	MaxBody       = 4000
	MaxTargetDays = 60
	MaxReopenDays = 30
	MaxContext    = 12 // context lines a gate may send
	MaxLive       = 10 // requests a student may have open, in progress or waiting at once
	Day           = 24 * time.Hour
)

// Category is a kind of request students can raise, and how it is routed.
type Category struct {
	ID             uuid.UUID
	NameEN, NameFR string
	Office         Office
	HandlerRole    string // the role that answers
	HeadRole       string // who late requests go to
	Scope          Scope
	TargetDays     int
	ReopenDays     int
	Gate           string
	Position       int
	Active         bool
	Version        int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Name is the category's name in a language.
func (c Category) Name(lang string) string {
	if lang == "fr" && c.NameFR != "" || c.NameEN == "" {
		return c.NameFR
	}
	return c.NameEN
}

// CategoryInput is what the system administrator types for a category.
type CategoryInput struct {
	NameEN, NameFR string
	Office         Office
	HandlerRole    string
	HeadRole       string
	Scope          Scope
	TargetDays     int
	ReopenDays     int
	Gate           string
	Position       int
}

var (
	ErrNotFound       = apperr.NotFound("helpdesk.not_found")
	ErrStaleVersion   = apperr.Conflict(apperr.CodeConflict)
	ErrUnknownRole    = apperr.Invalid("helpdesk.unknown_role", nil)
	ErrGateTaken      = apperr.Conflict("helpdesk.gate_taken")
	ErrInactive       = apperr.Conflict("helpdesk.category_inactive")
	ErrNotStudent     = apperr.Forbidden()
	ErrReopenTooLate  = apperr.Conflict("helpdesk.reopen_closed")  // the reopen period is over
	ErrNotHolder      = apperr.Invalid("helpdesk.not_holder", nil) // reassigning to someone outside the office
	ErrUnknownStudent = apperr.NotFound("helpdesk.unknown_student")
	ErrSameCategory   = apperr.Invalid("helpdesk.same_category", nil)
	ErrTooManyLive    = &apperr.Error{Code: "helpdesk.too_many_live", Status: 409, Params: map[string]any{"max": MaxLive}}
)

// ErrorCodes are this package's error codes (the i18n catalogue has a message for each).
var ErrorCodes = []string{"helpdesk.not_found", "helpdesk.unknown_role", "helpdesk.gate_taken", "helpdesk.category_inactive",
	"helpdesk.reopen_closed", "helpdesk.not_holder", "helpdesk.unknown_student", "helpdesk.same_category", "helpdesk.wrong_status"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have Status, allowed ...Status) error {
	return &apperr.Error{Code: "helpdesk.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": allowed}}
}

func tooLong(s string, n int) bool { return len([]rune(s)) > n }

// NewCategory checks a category. known says whether a role key is in the roles catalogue.
func NewCategory(in CategoryInput, known func(string) bool, now time.Time) (Category, error) {
	c := Category{Active: true, Version: 1, CreatedAt: now, UpdatedAt: now}
	return c, c.apply(in, known)
}

// Edit changes a category; requests already raised keep their target.
func (c *Category) Edit(in CategoryInput, known func(string) bool, now time.Time) error {
	if err := c.apply(in, known); err != nil {
		return err
	}
	c.UpdatedAt = now
	c.Version++
	return nil
}

func (c *Category) apply(in CategoryInput, known func(string) bool) error {
	en, fr := strings.TrimSpace(in.NameEN), strings.TrimSpace(in.NameFR)
	switch {
	case en == "" && fr == "":
		return invalid("name", "required")
	case tooLong(en, MaxName) || tooLong(fr, MaxName):
		return invalid("name", "max")
	case !in.Office.Valid():
		return invalid("office", "enum")
	case !in.Scope.Valid():
		return invalid("scope", "enum")
	case in.TargetDays < 1 || in.TargetDays > MaxTargetDays:
		return invalid("targetDays", "range")
	case in.ReopenDays < 0 || in.ReopenDays > MaxReopenDays:
		return invalid("reopenDays", "range")
	case in.Gate != "" && !slices.Contains(Gates, in.Gate):
		return invalid("gate", "enum")
	case in.HandlerRole == "" || !known(in.HandlerRole) || in.HeadRole == "" || !known(in.HeadRole):
		return ErrUnknownRole
	}
	if en == "" {
		en = fr
	}
	if fr == "" {
		fr = en
	}
	c.NameEN, c.NameFR, c.Office, c.HandlerRole, c.HeadRole, c.Scope = en, fr, in.Office, in.HandlerRole, in.HeadRole, in.Scope
	c.TargetDays, c.ReopenDays, c.Gate, c.Position = in.TargetDays, in.ReopenDays, in.Gate, in.Position
	return nil
}

// Archive stops students choosing the category; its requests carry on.
func (c *Category) Archive(now time.Time) {
	c.Active, c.UpdatedAt = false, now
	c.Version++
}

// Restore offers the category again.
func (c *Category) Restore(now time.Time) {
	c.Active, c.UpdatedAt = true, now
	c.Version++
}

// Role is how far a staff member stands on a request of the category: Handles (they answer it)
// and Heads (late requests go to them).
type Role struct{ Handles, Heads bool }

// RoleOn is how far the assignments reach a request of the category: a role named on the
// category, held at the whole school, or at the student's faculty (faculty and department
// scope) or department (department scope). all: the caller stands for every role (superadmin,
// system).
func (c Category) RoleOn(as []access.Assignment, all bool, r Request) Role {
	if all {
		return Role{Handles: true, Heads: true}
	}
	var out Role
	for _, a := range as {
		if !c.reaches(a, r) {
			continue
		}
		if string(a.Role) == c.HandlerRole {
			out.Handles = true
		}
		if string(a.Role) == c.HeadRole {
			out.Heads = true
		}
	}
	return out
}

func (c Category) reaches(a access.Assignment, r Request) bool {
	switch a.Scope {
	case access.ScopeInstitution:
		return true
	case access.ScopeFaculty:
		return c.Scope != ScopeInstitution && a.ScopeID != nil && *a.ScopeID == r.FacultyID
	case access.ScopeDepartment:
		return c.Scope == ScopeDepartment && a.ScopeID != nil && *a.ScopeID == r.DepartmentID
	}
	return false
}

// ---------- requests (State Machines 8.1) ----------

// Status of a request. Late isn't stored: open or in progress past the target. Closed is also
// read from the dates: resolved, and the reopen period over (StatusAt).
type Status string

const (
	StatusOpen       Status = "open"        // raised, nobody has picked it up
	StatusInProgress Status = "in_progress" // the office is on it
	StatusWaiting    Status = "waiting"     // the office asked the student: the clock pauses
	StatusResolved   Status = "resolved"    // answered; the student may reopen it for a while
	StatusClosed     Status = "closed"
	StatusWithdrawn  Status = "withdrawn"
)

// Request is a student's request to an office.
type Request struct {
	ID, StudentID, CategoryID uuid.UUID
	Reference                 string
	Subject                   string
	FacultyID, DepartmentID   uuid.UUID
	Status                    Status
	OwnerID                   *uuid.UUID
	Context                   map[string]string
	RaisedBy                  uuid.UUID
	RaisedAt                  time.Time
	TargetAt                  time.Time
	PausedAt                  *time.Time
	FirstReplyAt              *time.Time
	ResolvedAt                *time.Time
	ClosedAt                  *time.Time
	Version                   int
}

// StatusAt is the status people see at now: resolved reads as closed once the reopen period
// is over.
func (r Request) StatusAt(c Category, now time.Time) Status {
	if r.Status == StatusResolved && r.ResolvedAt != nil && !now.Before(r.ResolvedAt.Add(time.Duration(c.ReopenDays)*Day)) {
		return StatusClosed
	}
	return r.Status
}

// Late: waiting on the office past its target (BR-OPS-001); the head of the office sees it.
func (r Request) Late(now time.Time) bool {
	return (r.Status == StatusOpen || r.Status == StatusInProgress) && now.After(r.TargetAt)
}

// Live: the office still owes something (open, in progress, or waiting on the student).
func (r Request) Live() bool {
	return r.Status == StatusOpen || r.Status == StatusInProgress || r.Status == StatusWaiting
}

// ReopensUntil is when a resolved request stops being reopenable.
func (r Request) ReopensUntil(c Category) *time.Time {
	if r.Status != StatusResolved || r.ResolvedAt == nil {
		return nil
	}
	t := r.ResolvedAt.Add(time.Duration(c.ReopenDays) * Day)
	return &t
}

// Message is a line of a request's thread: a message both sides see, a note only staff see, or
// an event (what happened).
type Message struct {
	ID, RequestID uuid.UUID
	Kind          MessageKind
	AuthorID      *uuid.UUID
	FromStaff     bool
	Body          string
	Event         string
	At            time.Time
}

// MessageKind of a thread line.
type MessageKind string

const (
	KindMessage MessageKind = "message"
	KindNote    MessageKind = "note"
	KindEvent   MessageKind = "event"
)

// Events written to the thread.
const (
	EventRaised     = "raised"
	EventPickedUp   = "picked_up"
	EventAsked      = "asked"
	EventAnswered   = "answered"
	EventResolved   = "resolved"
	EventReopened   = "reopened"
	EventConfirmed  = "confirmed"
	EventWithdrawn  = "withdrawn"
	EventReassigned = "reassigned"
	EventRerouted   = "rerouted"
)

// RaiseInput is what a student sends.
type RaiseInput struct {
	CategoryID uuid.UUID
	Subject    string
	Body       string
	Context    map[string]string // from a gate's "Need help?": gate, action, reason …
}

// NewRequest checks a request raised in c at now; its target is the category's.
func NewRequest(c Category, in RaiseInput, now time.Time) (Request, string, error) {
	subject, body := strings.TrimSpace(in.Subject), strings.TrimSpace(in.Body)
	switch {
	case !c.Active:
		return Request{}, "", ErrInactive
	case subject == "":
		return Request{}, "", invalid("subject", "required")
	case tooLong(subject, MaxSubject):
		return Request{}, "", invalid("subject", "max")
	case body == "":
		return Request{}, "", invalid("body", "required")
	case tooLong(body, MaxBody):
		return Request{}, "", invalid("body", "max")
	case len(in.Context) > MaxContext:
		return Request{}, "", invalid("context", "max")
	}
	ctx := map[string]string{}
	for k, v := range in.Context {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k != "" && v != "" && !tooLong(k, 40) && !tooLong(v, 200) {
			ctx[k] = v
		}
	}
	return Request{CategoryID: c.ID, Subject: subject, Status: StatusOpen, Context: ctx, RaisedAt: now,
		TargetAt: now.Add(time.Duration(c.TargetDays) * Day), Version: 1}, body, nil
}

// Reference makes a reference: HLP-2026-000731.
func Reference(year, n int) string { return fmt.Sprintf("HLP-%d-%06d", year, n) }

// checkBody checks a message.
func checkBody(body string, required bool) (string, error) {
	body = strings.TrimSpace(body)
	switch {
	case required && body == "":
		return "", invalid("body", "required")
	case tooLong(body, MaxBody):
		return "", invalid("body", "max")
	}
	return body, nil
}

// PickUp: a staff member takes the request (and is its owner from now).
func (r *Request) PickUp(by uuid.UUID, now time.Time) error {
	if r.Status != StatusOpen && r.Status != StatusInProgress {
		return wrongStatus(r.Status, StatusOpen, StatusInProgress)
	}
	r.Status, r.OwnerID = StatusInProgress, &by
	r.Version++
	return nil
}

// Answer: the office replies (ask: and waits on the student, the clock paused).
func (r *Request) Answer(by uuid.UUID, ask bool, now time.Time) error {
	if !r.Live() {
		return wrongStatus(r.Status, StatusOpen, StatusInProgress, StatusWaiting)
	}
	r.resume(now)
	if r.OwnerID == nil {
		r.OwnerID = &by
	}
	if r.FirstReplyAt == nil {
		r.FirstReplyAt = &now
	}
	r.Status = StatusInProgress
	if ask {
		r.Status, r.PausedAt = StatusWaiting, &now
	}
	r.Version++
	return nil
}

// resume ends a pause: the target moves on by the time waited.
func (r *Request) resume(now time.Time) {
	if r.PausedAt != nil {
		r.TargetAt = r.TargetAt.Add(now.Sub(*r.PausedAt))
		r.PausedAt = nil
	}
}

// StudentReply: the student writes; an answer to a question puts the request back with the
// office, the clock running again.
func (r *Request) StudentReply(now time.Time) (answered bool, err error) {
	if !r.Live() {
		return false, wrongStatus(r.Status, StatusOpen, StatusInProgress, StatusWaiting)
	}
	if r.Status == StatusWaiting {
		r.resume(now)
		r.Status = StatusInProgress
		answered = true
	}
	r.Version++
	return answered, nil
}

// Resolve: the office has answered or done what was asked.
func (r *Request) Resolve(by uuid.UUID, now time.Time) error {
	if !r.Live() {
		return wrongStatus(r.Status, StatusOpen, StatusInProgress, StatusWaiting)
	}
	r.resume(now)
	if r.OwnerID == nil {
		r.OwnerID = &by
	}
	if r.FirstReplyAt == nil {
		r.FirstReplyAt = &now
	}
	r.Status, r.ResolvedAt = StatusResolved, &now
	r.Version++
	return nil
}

// Reopen: the student says it isn't solved, within the reopen period.
func (r *Request) Reopen(c Category, now time.Time) error {
	switch r.StatusAt(c, now) {
	case StatusResolved:
	case StatusClosed:
		return ErrReopenTooLate
	default:
		return wrongStatus(r.Status, StatusResolved)
	}
	r.Status, r.ResolvedAt = StatusInProgress, nil
	r.Version++
	return nil
}

// Confirm: the student is satisfied; the request closes.
func (r *Request) Confirm(c Category, now time.Time) error {
	if r.StatusAt(c, now) != StatusResolved {
		return wrongStatus(r.Status, StatusResolved)
	}
	r.Status, r.ClosedAt = StatusClosed, &now
	r.Version++
	return nil
}

// Withdraw: the student no longer needs it.
func (r *Request) Withdraw(now time.Time) error {
	if !r.Live() {
		return wrongStatus(r.Status, StatusOpen, StatusInProgress, StatusWaiting)
	}
	r.PausedAt = nil
	r.Status, r.ClosedAt = StatusWithdrawn, &now
	r.Version++
	return nil
}

// Reassign: the head of the office (or a handler, to themselves) gives it to someone in it.
func (r *Request) Reassign(to uuid.UUID) error {
	if !r.Live() {
		return wrongStatus(r.Status, StatusOpen, StatusInProgress, StatusWaiting)
	}
	r.OwnerID = &to
	if r.Status == StatusOpen {
		r.Status = StatusInProgress
	}
	r.Version++
	return nil
}

// Reroute: the request was raised in the wrong category; it goes to the other office, nobody
// owns it yet, and its target is the new category's, counted from when it was raised.
func (r *Request) Reroute(to Category) error {
	if !r.Live() {
		return wrongStatus(r.Status, StatusOpen, StatusInProgress, StatusWaiting)
	}
	if to.ID == r.CategoryID {
		return ErrSameCategory
	}
	if !to.Active {
		return ErrInactive
	}
	r.PausedAt = nil
	r.CategoryID, r.OwnerID, r.Status = to.ID, nil, StatusOpen
	r.TargetAt = r.RaisedAt.Add(time.Duration(to.TargetDays) * Day)
	r.Version++
	return nil
}
