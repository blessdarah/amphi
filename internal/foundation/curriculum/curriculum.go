// Package curriculum is M02's curriculum versions: for one programme, the courses its
// students take level by level and semester by semester, and the approval chain that makes
// them binding (PRD Wave 0 §M02 "Curriculum version", Admin Flows A-07, State Machines §2.5,
// BR-FND-008 to 011). Pure rules live in this file; the BR-FND-011 checks in checks.go.
package curriculum

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

// Status is where a version is in its life (State Machines §2.5). Active and superseded
// aren't stored: see Phase.
type Status string

const (
	StatusDraft      Status = "draft"        // the department is building it
	StatusAtViceDean Status = "at_vice_dean" // submitted: the faculty's Vice-Dean for programmes reviews it
	StatusAtDean     Status = "at_dean"      // forwarded: the Dean approves it at the faculty board
	StatusAtSenate   Status = "at_senate"    // the DVC teaching approves it for senate
	StatusReturned   Status = "returned"     // sent back with comments; editable again
	StatusApproved   Status = "approved"     // locked for good (BR-FND-008)
)

// Editable: contents and details can change only before submission or after a return.
func (s Status) Editable() bool { return s == StatusDraft || s == StatusReturned }

// InReview: waiting on an approver.
func (s Status) InReview() bool {
	return s == StatusAtViceDean || s == StatusAtDean || s == StatusAtSenate
}

// Stage is one step of the chain (BR-FND-010), named after who decides it.
type Stage string

const (
	StageDepartment Stage = "department" // the HOD (or Vice-Dean) submits
	StageViceDean   Stage = "vice_dean"
	StageDean       Stage = "dean"
	StageSenate     Stage = "senate"
	StageOnboarding Stage = "onboarding" // recorded as approved while the institution is being set up
)

// TODO(M02): the number of stages is configurable per institution (BR-FND-010); the chain is
// fixed at Vice-Dean → Dean → senate for now.

// StageOf is the stage a version in review waits on.
func StageOf(s Status) Stage {
	switch s {
	case StatusAtViceDean:
		return StageViceDean
	case StatusAtDean:
		return StageDean
	case StatusAtSenate:
		return StageSenate
	}
	return ""
}

// next is where approving each stage leads.
var next = map[Status]Status{StatusAtViceDean: StatusAtDean, StatusAtDean: StatusAtSenate, StatusAtSenate: StatusApproved}

// Phase is what an approved version means today, from its intake year: approved (for a
// later intake), active (the newest one already in force) or superseded. "" for the rest.
type Phase string

const (
	PhaseApproved   Phase = "approved"
	PhaseActive     Phase = "active"
	PhaseSuperseded Phase = "superseded"
)

// PhaseOf works out the phase of an approved version: approvedYears are the from_years of
// every approved version of the same programme; currentYear is this intake year.
func PhaseOf(v Version, approvedYears []int, currentYear int) Phase {
	if v.Status != StatusApproved {
		return ""
	}
	if v.FromYear > currentYear {
		return PhaseApproved
	}
	for _, y := range approvedYears {
		if y > v.FromYear && y <= currentYear {
			return PhaseSuperseded
		}
	}
	return PhaseActive
}

type Kind string

const (
	KindCore     Kind = "core"
	KindElective Kind = "elective"
)

// SemestersPerLevel: every level has two semesters. TODO: trimesters (PRD open question).
const SemestersPerLevel = 2

// Group is an elective group: students take at least MinCredits from its courses.
type Group struct {
	Code           string
	Level          int
	Semester       int
	Option         string // "" = every student of the level
	NameEN, NameFR string
	MinCredits     int
}

// Entry is one course in the version. CourseCode and Credits are copied from the course bank
// when the contents are saved, so a later change to the course doesn't alter the version
// (BR-FND-013).
type Entry struct {
	CourseID   uuid.UUID
	CourseCode string
	Credits    int
	Level      int
	Semester   int
	Option     string // "" = every student of the level
	Kind       Kind
	Group      string // elective entries only
}

// Decision is one step in the approval history.
type Decision struct {
	ID        uuid.UUID
	Stage     Stage
	Outcome   Outcome
	By        *uuid.UUID
	At        time.Time
	Comment   string
	Reference string // faculty board minute, senate resolution
}

type Outcome string

const (
	OutcomeSubmitted Outcome = "submitted"
	OutcomeForwarded Outcome = "forwarded"
	OutcomeReturned  Outcome = "returned"
	OutcomeApproved  Outcome = "approved"
)

type Version struct {
	ID           uuid.UUID
	ProgrammeID  uuid.UUID
	DepartmentID uuid.UUID // the programme's owning department
	Number       int       // v1, v2 … per programme
	FromYear     int       // first intake year: 2027 = 2027/28
	Notes        string
	Status       Status
	CopiedFrom   *uuid.UUID
	SubmittedBy  *uuid.UUID
	SubmittedAt  *time.Time
	ApprovedAt   *time.Time
	Groups       []Group
	Entries      []Entry
	Decisions    []Decision // oldest first
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Label is how people name a version: "v3 (2027)".
func (v Version) Label() string {
	return "v" + strconv.Itoa(v.Number) + " (" + strconv.Itoa(v.FromYear) + ")"
}

// Programme is what a version needs to know about its programme (M02 programme part).
type Programme struct {
	ID                 uuid.UUID
	DepartmentID       uuid.UUID
	Code               string
	Status             string // draft, active, closed, retired
	Levels             int
	TotalCredits       int
	MinSemesterCredits *int // nil: no lower bound set yet (academic rules, A-08)
	MaxSemesterCredits *int
	Options            []Option
}

type Option struct {
	Code      string
	FromLevel int
}

// Course is what a version needs to know about a course (M03).
type Course struct {
	ID      uuid.UUID
	Code    string
	Credits int
	Active  bool // retired and deleted courses are not
}

// ---------- errors ----------

var (
	ErrNotFound         = apperr.NotFound("curriculum.not_found")
	ErrStaleVersion     = apperr.Conflict(apperr.CodeConflict)
	ErrLocked           = apperr.Conflict("curriculum.locked")             // BR-FND-008: not editable in this status
	ErrYearTaken        = apperr.Conflict("curriculum.year_taken")         // a version for this intake year exists
	ErrProgrammeClosed  = apperr.Conflict("curriculum.programme_not_open") // closed or retired programme
	ErrOwnSubmission    = &apperr.Error{Code: "curriculum.own_submission", Status: 403}
	ErrAlreadyDecided   = &apperr.Error{Code: "curriculum.already_decided", Status: 403}
	ErrUnknownProgramme = apperr.Invalid("curriculum.unknown_programme", nil)
)

// ErrorCodes are the i18n keys this package can return (checked at start-up).
var ErrorCodes = []string{"curriculum.not_found", "curriculum.locked", "curriculum.year_taken",
	"curriculum.programme_not_open", "curriculum.own_submission", "curriculum.already_decided",
	"curriculum.unknown_programme", "curriculum.unknown_course", "curriculum.wrong_status",
	"curriculum.checks_failed", "curriculum.not_deletable"}

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have Status, need ...Status) error {
	return &apperr.Error{Code: "curriculum.wrong_status", Status: 409,
		Params: map[string]any{"status": have, "allowed": need}}
}

func unknownCourse(id uuid.UUID) error {
	return apperr.Invalid("curriculum.unknown_course", map[string]any{"courseId": id})
}

// ---------- rules ----------

const (
	MinYear, MaxYear = 2000, 2100
	MaxNotes         = 2000
	MaxEntries       = 300
	MaxGroups        = 60
	MaxComment       = 2000
	MaxReference     = 200
)

var groupCode = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,11}$`)

// New starts a version of a programme that is still taking students (draft or active).
// copy, if given, is the version whose contents it starts from (Admin Flows A-07: "copy
// from v2025 or blank"); course codes and credits are refreshed when contents are next saved.
func New(id uuid.UUID, p Programme, number, fromYear int, notes string, copy *Version, now time.Time) (Version, error) {
	if p.Status != "draft" && p.Status != "active" {
		return Version{}, ErrProgrammeClosed
	}
	v := Version{ID: id, ProgrammeID: p.ID, DepartmentID: p.DepartmentID, Number: number, Status: StatusDraft,
		Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := v.setDetails(&fromYear, &notes); err != nil {
		return Version{}, err
	}
	if copy != nil {
		v.CopiedFrom = &copy.ID
		v.Groups = slices.Clone(copy.Groups)
		v.Entries = slices.Clone(copy.Entries)
	}
	return v, nil
}

func (v *Version) setDetails(fromYear *int, notes *string) error {
	if fromYear != nil {
		if *fromYear < MinYear || *fromYear > MaxYear {
			return invalid("fromYear", "a year between 2000 and 2100")
		}
		v.FromYear = *fromYear
	}
	if notes != nil {
		n := strings.TrimSpace(*notes)
		if len([]rune(n)) > MaxNotes {
			return invalid("notes", "at most 2000 characters")
		}
		v.Notes = n
	}
	return nil
}

// Edit changes the intake year or the notes, while the version is editable.
func (v *Version) Edit(fromYear *int, notes *string, now time.Time) error {
	if !v.Status.Editable() {
		return ErrLocked
	}
	n := *v
	if err := n.setDetails(fromYear, notes); err != nil {
		return err
	}
	n.Version, n.UpdatedAt = v.Version+1, now
	*v = n
	return nil
}

// SetContents replaces the groups and entries (the builder saves the whole version at once).
// Every course must exist in the course bank (courses, by id); its code and credits are
// copied in. A retired course can stay in a draft, but the checks flag it (BR-FND-011).
// Shape errors (levels, semesters, options, groups) are refused here; credit totals are not:
// a draft may be incomplete, and Checks lists what still stops it being submitted.
func (v *Version) SetContents(p Programme, groups []Group, entries []Entry, courses map[uuid.UUID]Course, now time.Time) error {
	if !v.Status.Editable() {
		return ErrLocked
	}
	if len(groups) > MaxGroups {
		return invalid("groups", "at most 60 groups")
	}
	if len(entries) > MaxEntries {
		return invalid("entries", "at most 300 courses")
	}
	options := map[string]int{} // code → from level
	for _, o := range p.Options {
		options[o.Code] = o.FromLevel
	}
	place := func(field string, level, semester int, option string) error {
		if level < 1 || level > p.Levels {
			return invalid(field+".level", "1 to the programme's number of levels")
		}
		if semester < 1 || semester > SemestersPerLevel {
			return invalid(field+".semester", "1 or 2")
		}
		if option != "" {
			from, ok := options[option]
			if !ok {
				return invalid(field+".option", "one of the programme's options")
			}
			if level < from {
				return invalid(field+".option", "only from the level the option is chosen")
			}
		}
		return nil
	}

	gs := make([]Group, 0, len(groups))
	byCode := map[string]Group{}
	for i, g := range groups {
		f := "groups[" + strconv.Itoa(i) + "]"
		g.Code = strings.ToUpper(strings.TrimSpace(g.Code))
		g.Option = strings.ToUpper(strings.TrimSpace(g.Option))
		g.NameEN, g.NameFR = strings.TrimSpace(g.NameEN), strings.TrimSpace(g.NameFR)
		if !groupCode.MatchString(g.Code) {
			return invalid(f+".code", "1 to 12 letters, digits or hyphens, starting with a letter")
		}
		if _, dup := byCode[g.Code]; dup {
			return invalid(f+".code", "unique in the version")
		}
		if err := place(f, g.Level, g.Semester, g.Option); err != nil {
			return err
		}
		if g.NameEN == "" || g.NameFR == "" || len([]rune(g.NameEN)) > 200 || len([]rune(g.NameFR)) > 200 {
			return invalid(f+".name", "names in English and French, 1 to 200 characters")
		}
		if g.MinCredits < 1 || g.MinCredits > 60 {
			return invalid(f+".minCredits", "1 to 60")
		}
		byCode[g.Code] = g
		gs = append(gs, g)
	}

	es := make([]Entry, 0, len(entries))
	type key struct {
		course uuid.UUID
		option string
	}
	seen := map[key]bool{}
	for i, e := range entries {
		f := "entries[" + strconv.Itoa(i) + "]"
		e.Option = strings.ToUpper(strings.TrimSpace(e.Option))
		e.Group = strings.ToUpper(strings.TrimSpace(e.Group))
		c, ok := courses[e.CourseID]
		if !ok {
			return unknownCourse(e.CourseID)
		}
		if err := place(f, e.Level, e.Semester, e.Option); err != nil {
			return err
		}
		if seen[key{e.CourseID, e.Option}] {
			return invalid(f+".courseId", "each course once per option")
		}
		seen[key{e.CourseID, e.Option}] = true
		switch e.Kind {
		case KindCore:
			if e.Group != "" {
				return invalid(f+".group", "only for elective courses")
			}
		case KindElective:
			g, ok := byCode[e.Group]
			if !ok {
				return invalid(f+".group", "one of the version's groups")
			}
			if g.Level != e.Level || g.Semester != e.Semester || (g.Option != "" && g.Option != e.Option) {
				return invalid(f+".group", "a group of the same level, semester and option")
			}
		default:
			return invalid(f+".kind", "core or elective")
		}
		e.CourseCode, e.Credits = c.Code, c.Credits
		es = append(es, e)
	}
	n := *v
	n.Groups, n.Entries = gs, es
	n.Version, n.UpdatedAt = v.Version+1, now
	*v = n
	return nil
}

// Submit sends the version up the chain (State Machines §2.5). It must pass every check
// (BR-FND-011). While the institution is being set up, its curricula were approved long ago,
// so the version is recorded as approved at once (BR-FND-016 applied to curricula).
func (v *Version) Submit(by uuid.UUID, problems []Problem, onboarding bool, now time.Time) (Decision, error) {
	if !v.Status.Editable() {
		return Decision{}, wrongStatus(v.Status, StatusDraft, StatusReturned)
	}
	if len(problems) > 0 {
		return Decision{}, &apperr.Error{Code: "curriculum.checks_failed", Status: 422,
			Params: map[string]any{"problems": problems}}
	}
	n := *v
	n.SubmittedBy, n.SubmittedAt = &by, &now
	d := Decision{Stage: StageDepartment, Outcome: OutcomeSubmitted, By: &by, At: now}
	if onboarding {
		n.Status, n.ApprovedAt = StatusApproved, &now
		d.Stage, d.Outcome = StageOnboarding, OutcomeApproved
	} else {
		n.Status = StatusAtViceDean
	}
	n.Version, n.UpdatedAt = v.Version+1, now
	*v = n
	return d, nil
}

// Approve is the current stage's yes: the Vice-Dean forwards to the Dean, the Dean approves
// at the faculty board, the DVC teaching approves for senate, which locks it (BR-FND-008).
// Separation of duties: whoever submitted it can't decide it, and nobody decides two stages
// of the same submission (Admin Flows pattern 15).
func (v *Version) Approve(by uuid.UUID, comment, reference string, now time.Time) (Decision, error) {
	stage, err := v.decidable(by)
	if err != nil {
		return Decision{}, err
	}
	d, err := decision(stage, OutcomeApproved, by, comment, reference, now)
	if err != nil {
		return Decision{}, err
	}
	if stage == StageViceDean {
		d.Outcome = OutcomeForwarded
	}
	n := *v
	n.Status = next[v.Status]
	if n.Status == StatusApproved {
		n.ApprovedAt = &now
	}
	n.Version, n.UpdatedAt = v.Version+1, now
	*v = n
	return d, nil
}

// Return sends it back to the department with comments, from any stage.
func (v *Version) Return(by uuid.UUID, comment, reference string, now time.Time) (Decision, error) {
	stage, err := v.decidable(by)
	if err != nil {
		return Decision{}, err
	}
	if strings.TrimSpace(comment) == "" {
		return Decision{}, invalid("comment", "required when returning")
	}
	d, err := decision(stage, OutcomeReturned, by, comment, reference, now)
	if err != nil {
		return Decision{}, err
	}
	n := *v
	n.Status = StatusReturned
	n.Version, n.UpdatedAt = v.Version+1, now
	*v = n
	return d, nil
}

func decision(stage Stage, o Outcome, by uuid.UUID, comment, reference string, now time.Time) (Decision, error) {
	comment, reference = strings.TrimSpace(comment), strings.TrimSpace(reference)
	if len([]rune(comment)) > MaxComment {
		return Decision{}, invalid("comment", "at most 2000 characters")
	}
	if len([]rune(reference)) > MaxReference {
		return Decision{}, invalid("reference", "at most 200 characters")
	}
	return Decision{Stage: stage, Outcome: o, By: &by, At: now, Comment: comment, Reference: reference}, nil
}

func (v Version) decidable(by uuid.UUID) (Stage, error) {
	if !v.Status.InReview() {
		return "", wrongStatus(v.Status, StatusAtViceDean, StatusAtDean, StatusAtSenate)
	}
	if v.SubmittedBy != nil && *v.SubmittedBy == by {
		return "", ErrOwnSubmission
	}
	for _, d := range v.round() {
		if d.By != nil && *d.By == by && d.Outcome != OutcomeSubmitted {
			return "", ErrAlreadyDecided
		}
	}
	return StageOf(v.Status), nil
}

// round is the decisions since the last submission.
func (v Version) round() []Decision {
	for i := len(v.Decisions) - 1; i >= 0; i-- {
		if v.Decisions[i].Outcome == OutcomeSubmitted {
			return v.Decisions[i:]
		}
	}
	return nil
}

// CanDelete: only a version that was never approved, and isn't waiting on an approver.
func (v Version) CanDelete() error {
	if !v.Status.Editable() {
		return &apperr.Error{Code: "curriculum.not_deletable", Status: 409, Params: map[string]any{"status": v.Status}}
	}
	return nil
}

// ---------- diff (approvers see what changed, Admin Flows A-07) ----------

type EntryChange struct {
	Before, After Entry
}

type Diff struct {
	Added   []Entry
	Removed []Entry
	Changed []EntryChange // same course and option, moved or with other credits, kind or group
}

// Compare lists what changed from base to v, per course and option.
func Compare(base, v Version) Diff {
	type key struct {
		course uuid.UUID
		option string
	}
	old := map[key]Entry{}
	for _, e := range base.Entries {
		old[key{e.CourseID, e.Option}] = e
	}
	d := Diff{Added: []Entry{}, Removed: []Entry{}, Changed: []EntryChange{}}
	for _, e := range v.Entries {
		k := key{e.CourseID, e.Option}
		b, ok := old[k]
		switch {
		case !ok:
			d.Added = append(d.Added, e)
		case b != e:
			d.Changed = append(d.Changed, EntryChange{Before: b, After: e})
		}
		delete(old, k)
	}
	for _, e := range base.Entries { // keep the base order
		if _, gone := old[key{e.CourseID, e.Option}]; gone {
			d.Removed = append(d.Removed, e)
		}
	}
	return d
}
