// Package admission is M05 Admissions (LLD M05): intakes, applications and their vetting, the
// faculty admission lists the Dean approves, offers and the hand-off to M06's ready list.
package admission

import (
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

// IntakeStatus is an intake's place in State Machines §3.1 (as built: draft → open → closed →
// archived; deciding and filling are what happens to its applications while it is closed).
type IntakeStatus string

const (
	IntakeDraft    IntakeStatus = "draft"
	IntakeOpen     IntakeStatus = "open"
	IntakeClosed   IntakeStatus = "closed"
	IntakeArchived IntakeStatus = "archived"
)

// Route is how a programme selects: on file (marks), a written concours, or on file with an interview.
type Route string

const (
	RouteOnFile          Route = "on_file"
	RouteConcours        Route = "concours"
	RouteOnFileInterview Route = "on_file_interview"
)

func (r Route) Valid() bool {
	return r == RouteOnFile || r == RouteConcours || r == RouteOnFileInterview
}

// Family groups routes an application may mix: a concours programme can't share an application
// with on-file ones (Paper "Concours conflict").
func (r Route) Family() string {
	if r == RouteConcours {
		return "concours"
	}
	return "on_file"
}

// DocumentSpec is a document applicants upload, e.g. the birth certificate.
type DocumentSpec struct {
	Key      string `json:"key"`
	LabelEN  string `json:"labelEn"`
	LabelFR  string `json:"labelFr"`
	Required bool   `json:"required"`
}

// IntakeProgramme is one programme the intake admits to, with its places.
type IntakeProgramme struct {
	ProgrammeID   uuid.UUID
	Places        int
	Route         Route
	RequirementEN string
	RequirementFR string
	ExamOn        *time.Time
}

// IntakeInput is what an officer sets on an intake.
type IntakeInput struct {
	Code           string
	NameEN, NameFR string
	AcademicYearID uuid.UUID
	OpensOn        time.Time
	ClosesOn       time.Time
	ListDueOn      time.Time
	LettersBy      time.Time
	AcceptBy       time.Time
	WaitlistHours  int // 0: the default, 72
	MaxChoices     int // 0: the default, 3
	FormFee        money.XAF
	AcceptanceFee  money.XAF
}

// Intake is an admission campaign ("2026/27 · Main intake", INT-2627-MAIN).
type Intake struct {
	ID uuid.UUID
	IntakeInput
	Documents  []DocumentSpec
	Programmes []IntakeProgramme
	Status     IntakeStatus
	CreatedBy  uuid.UUID
	Version    int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Defaults (LLD M05 §5).
const (
	DefaultWaitlistHours = 72
	DefaultMaxChoices    = 3
)

var (
	codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{1,39}$`)
	keyPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
)

func invalid(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

func wrongStatus(have, need any) error {
	return &apperr.Error{Code: "admission.wrong_status", Status: 409, Params: map[string]any{"status": have, "allowed": need}}
}

// Check normalises and checks the input.
func (in IntakeInput) Check() (IntakeInput, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.NameEN, in.NameFR = strings.TrimSpace(in.NameEN), strings.TrimSpace(in.NameFR)
	if in.WaitlistHours == 0 {
		in.WaitlistHours = DefaultWaitlistHours
	}
	if in.MaxChoices == 0 {
		in.MaxChoices = DefaultMaxChoices
	}
	switch {
	case !codePattern.MatchString(in.Code):
		return in, invalid("code", "2 to 40 capital letters, digits or dashes")
	case in.NameEN == "" || len(in.NameEN) > 120:
		return in, invalid("nameEn", "1 to 120 characters")
	case in.NameFR == "" || len(in.NameFR) > 120:
		return in, invalid("nameFr", "1 to 120 characters")
	case in.AcademicYearID == uuid.Nil:
		return in, invalid("academicYearId", "an academic year")
	case in.WaitlistHours < 1 || in.WaitlistHours > 720:
		return in, invalid("waitlistHours", "1 to 720")
	case in.MaxChoices < 1 || in.MaxChoices > 3:
		return in, invalid("maxChoices", "1 to 3")
	case in.FormFee.IsNegative():
		return in, invalid("formFee", "0 or more")
	case in.AcceptanceFee.IsNegative():
		return in, invalid("acceptanceFee", "0 or more")
	}
	return in, in.checkDates()
}

// checkDates: opens_on < closes_on ≤ list_due_on ≤ letters_by ≤ accept_by.
func (in IntakeInput) checkDates() error {
	switch {
	case !in.OpensOn.Before(in.ClosesOn):
		return invalid("closesOn", "after the opening day")
	case in.ListDueOn.Before(in.ClosesOn):
		return invalid("listDueOn", "on or after the closing day")
	case in.LettersBy.Before(in.ListDueOn):
		return invalid("lettersBy", "on or after the list's due day")
	case in.AcceptBy.Before(in.LettersBy):
		return invalid("acceptBy", "on or after the letters' day")
	}
	return nil
}

// NewIntake is a draft intake.
func NewIntake(id uuid.UUID, in IntakeInput, by uuid.UUID, now time.Time) (Intake, error) {
	in, err := in.Check()
	if err != nil {
		return Intake{}, err
	}
	return Intake{ID: id, IntakeInput: in, Documents: []DocumentSpec{}, Status: IntakeDraft, CreatedBy: by, Version: 1,
		CreatedAt: now, UpdatedAt: now}, nil
}

// Update changes a draft in full. Once open only the dates may move, and only later.
func (i *Intake) Update(in IntakeInput, now time.Time) error {
	in, err := in.Check()
	if err != nil {
		return err
	}
	switch i.Status {
	case IntakeDraft:
	case IntakeOpen:
		if in.Code != i.Code || in.NameEN != i.NameEN || in.NameFR != i.NameFR || in.AcademicYearID != i.AcademicYearID ||
			in.WaitlistHours != i.WaitlistHours || in.MaxChoices != i.MaxChoices || in.FormFee != i.FormFee || in.AcceptanceFee != i.AcceptanceFee {
			return ErrIntakeLocked
		}
		if !in.OpensOn.Equal(i.OpensOn) || in.ClosesOn.Before(i.ClosesOn) || in.ListDueOn.Before(i.ListDueOn) ||
			in.LettersBy.Before(i.LettersBy) || in.AcceptBy.Before(i.AcceptBy) {
			return ErrDatesEarlier
		}
	default:
		return ErrIntakeLocked
	}
	i.IntakeInput, i.Version, i.UpdatedAt = in, i.Version+1, now
	return nil
}

// SetProgrammes replaces a draft's programmes.
func (i *Intake) SetProgrammes(ps []IntakeProgramme, now time.Time) error {
	if i.Status != IntakeDraft {
		return ErrIntakeLocked
	}
	seen := map[uuid.UUID]bool{}
	for n := range ps {
		p := &ps[n]
		p.RequirementEN, p.RequirementFR = strings.TrimSpace(p.RequirementEN), strings.TrimSpace(p.RequirementFR)
		switch {
		case p.ProgrammeID == uuid.Nil || seen[p.ProgrammeID]:
			return invalid("programmes", "each programme once")
		case p.Places <= 0:
			return invalid("places", "more than 0")
		case !p.Route.Valid():
			return invalid("route", "on_file, concours or on_file_interview")
		case len(p.RequirementEN) > 500 || len(p.RequirementFR) > 500:
			return invalid("requirement", "at most 500 characters")
		}
		seen[p.ProgrammeID] = true
	}
	i.Programmes, i.Version, i.UpdatedAt = ps, i.Version+1, now
	return nil
}

// SetDocuments replaces a draft's documents.
func (i *Intake) SetDocuments(ds []DocumentSpec, now time.Time) error {
	if i.Status != IntakeDraft {
		return ErrIntakeLocked
	}
	seen := map[string]bool{}
	for n := range ds {
		d := &ds[n]
		d.Key, d.LabelEN, d.LabelFR = strings.TrimSpace(d.Key), strings.TrimSpace(d.LabelEN), strings.TrimSpace(d.LabelFR)
		switch {
		case !keyPattern.MatchString(d.Key) || seen[d.Key]:
			return invalid("key", "lower-case letters, digits and _, each key once")
		case d.LabelEN == "" || d.LabelFR == "" || len(d.LabelEN) > 120 || len(d.LabelFR) > 120:
			return invalid("label", "1 to 120 characters in English and French")
		}
		seen[d.Key] = true
	}
	if len(ds) > 20 {
		return invalid("documents", "at most 20")
	}
	i.Documents, i.Version, i.UpdatedAt = ds, i.Version+1, now
	return nil
}

// Open starts taking applications: at least one programme, dates in order, fees set.
func (i *Intake) Open(now time.Time) error {
	if i.Status != IntakeDraft {
		return wrongStatus(i.Status, IntakeDraft)
	}
	if len(i.Programmes) == 0 {
		return ErrNoProgrammes
	}
	if err := i.checkDates(); err != nil {
		return err
	}
	i.Status, i.Version, i.UpdatedAt = IntakeOpen, i.Version+1, now
	return nil
}

// Close stops taking applications (by hand, or the job on the day after closes_on).
func (i *Intake) Close(now time.Time) error {
	if i.Status != IntakeOpen {
		return wrongStatus(i.Status, IntakeOpen)
	}
	i.Status, i.Version, i.UpdatedAt = IntakeClosed, i.Version+1, now
	return nil
}

// Archive ends a closed intake; its waitlists end with it.
func (i *Intake) Archive(now time.Time) error {
	if i.Status != IntakeClosed {
		return wrongStatus(i.Status, IntakeClosed)
	}
	i.Status, i.Version, i.UpdatedAt = IntakeArchived, i.Version+1, now
	return nil
}

// CanDelete: only a draft is deleted.
func (i Intake) CanDelete() error {
	if i.Status != IntakeDraft {
		return wrongStatus(i.Status, IntakeDraft)
	}
	return nil
}

// Programme is one of the intake's programmes.
func (i Intake) Programme(id uuid.UUID) (IntakeProgramme, bool) {
	for _, p := range i.Programmes {
		if p.ProgrammeID == id {
			return p, true
		}
	}
	return IntakeProgramme{}, false
}

// Document is one of the intake's documents.
func (i Intake) Document(key string) (DocumentSpec, bool) {
	for _, d := range i.Documents {
		if d.Key == key {
			return d, true
		}
	}
	return DocumentSpec{}, false
}

// Accepting: applicants may start, change and submit applications today (the intake is open
// and today is between its opening and closing days).
func (i Intake) Accepting(today time.Time) bool {
	return i.Status == IntakeOpen && !today.Before(i.OpensOn) && !today.After(i.ClosesOn)
}

// Year is the year in application numbers: the year the intake opens.
func (i Intake) Year() int { return i.OpensOn.Year() }

// ProgrammeIDs lists the intake's programmes.
func (i Intake) ProgrammeIDs() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(i.Programmes))
	for _, p := range i.Programmes {
		out = append(out, p.ProgrammeID)
	}
	return out
}
