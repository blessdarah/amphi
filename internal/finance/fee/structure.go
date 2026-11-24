package fee

import (
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

// A fee structure says what a student owes for a year, by programme, level and category
// (A-09, US-M17-01). Draft → published → superseded. A published structure never changes: a
// change is a new version, used by invoices issued after it. Invoices keep their own snapshot.

type StructureStatus string

const (
	StructureDraft      StructureStatus = "draft"
	StructurePublished  StructureStatus = "published"
	StructureSuperseded StructureStatus = "superseded"
)

// Phase is what a structure means today (State Machines §1.2). Approved, active and closed
// are a published structure seen against its academic year, so they are not stored.
type Phase string

const (
	PhaseDraft      Phase = "draft"
	PhaseApproved   Phase = "approved" // published, its year hasn't started
	PhaseActive     Phase = "active"
	PhaseClosed     Phase = "closed" // its year has ended
	PhaseSuperseded Phase = "superseded"
)

// ItemCodes are the fee items of the matrix (A-09). Each has an i18n label, fee.item.<code>.
var ItemCodes = []string{"registration", "tuition", "faculty_dues", "lab", "insurance", "id_card", "medical", "sports", "library"}

const (
	fullPercent    = 10000 // basis points
	MaxInstalments = 12
	maxLevels      = 9
)

var categoryPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

type StructureItem struct {
	Code   string
	Amount money.XAF
}

type StructureInstalment struct {
	Seq                int
	BasisPoints        int       // 1/100 of a percent: 4050 = 40.50 %. Never a float
	DueOn              time.Time // civil date, midnight UTC
	BlocksRegistration bool      // BR-FIN-001: this instalment triggers the hold
}

type Structure struct {
	ID          uuid.UUID
	YearID      uuid.UUID
	ProgrammeID uuid.UUID
	Level       int // 100, 200 …
	Category    string
	Number      int // v1, v2 … within the year, programme, level and category
	Status      StructureStatus
	Items       []StructureItem
	Instalments []StructureInstalment
	Version     int // optimistic lock
	CreatedAt   time.Time
	UpdatedAt   time.Time
	PublishedAt *time.Time
	PublishedBy *uuid.UUID
}

// StructureYear is the academic year a structure belongs to.
type StructureYear struct {
	ID       uuid.UUID
	Code     string
	StartsOn time.Time
	EndsOn   time.Time
}

// StructureProgramme is fee's view of a programme.
type StructureProgramme struct {
	ID             uuid.UUID
	DepartmentID   uuid.UUID // owning department: a Dean reads their faculty's fees
	Code           string
	NameEN, NameFR string
	Levels         int
	Active         bool
}

var (
	ErrStructureNotFound  = apperr.NotFound("fee.structure_not_found")
	ErrStructureExists    = apperr.Conflict("fee.structure_exists")
	ErrStructureImmutable = apperr.Conflict("fee.structure_published_immutable")
	ErrStructureStatus    = apperr.Conflict("fee.structure_wrong_status")
	ErrStructureStale     = apperr.Conflict(apperr.CodeConflict)
	ErrUnknownYear        = apperr.NotFound("fee.unknown_year")
	ErrUnknownProgramme   = apperr.NotFound("fee.unknown_programme")
	ErrProgrammeNotActive = apperr.Conflict("fee.programme_not_active")
	ErrYearClosed         = apperr.Conflict("fee.year_closed")
)

// StructureErrorCodes are the i18n keys these rules can return (checked at start-up).
var StructureErrorCodes = []string{"fee.structure_not_found", "fee.structure_exists", "fee.structure_published_immutable",
	"fee.structure_wrong_status", "fee.structure_incomplete", "fee.unknown_year", "fee.unknown_programme",
	"fee.programme_not_active", "fee.year_closed"}

func invalidStructure(field, rule string) error {
	return apperr.Invalid(apperr.CodeBadRequest, map[string]any{"field": field, "rule": rule})
}

// NewStructure starts a draft. It may be incomplete; Checks says what publishing still needs.
func NewStructure(id uuid.UUID, year StructureYear, p StructureProgramme, level int, category string, number int,
	items []StructureItem, instalments []StructureInstalment, today, now time.Time) (Structure, error) {
	if !today.Before(year.EndsOn.AddDate(0, 0, 1)) {
		return Structure{}, ErrYearClosed
	}
	if !p.Active {
		return Structure{}, ErrProgrammeNotActive
	}
	if level%100 != 0 || level < 100 || level > p.Levels*100 || level > maxLevels*100 {
		return Structure{}, invalidStructure("level", "a level of the programme: 100, 200 …")
	}
	if !categoryPattern.MatchString(category) {
		return Structure{}, invalidStructure("category", "2 to 40 lowercase letters, digits or _")
	}
	s := Structure{ID: id, YearID: year.ID, ProgrammeID: p.ID, Level: level, Category: category, Number: number,
		Status: StructureDraft, Version: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.setContents(items, instalments); err != nil {
		return Structure{}, err
	}
	return s, nil
}

// SetContents replaces a draft's items and instalments. It reports whether anything changed.
func (s *Structure) SetContents(items []StructureItem, instalments []StructureInstalment, now time.Time) (bool, error) {
	if s.Status != StructureDraft {
		return false, ErrStructureImmutable
	}
	before := *s
	if err := s.setContents(items, instalments); err != nil {
		*s = before
		return false, err
	}
	if slices.Equal(before.Items, s.Items) && instalmentsEqual(before.Instalments, s.Instalments) {
		return false, nil
	}
	s.Version, s.UpdatedAt = s.Version+1, now
	return true, nil
}

func (s *Structure) setContents(items []StructureItem, instalments []StructureInstalment) error {
	seen := map[string]bool{}
	outItems := make([]StructureItem, 0, len(items))
	for _, it := range items {
		switch {
		case !slices.Contains(ItemCodes, it.Code):
			return invalidStructure("items.code", "a known fee item")
		case seen[it.Code]:
			return invalidStructure("items.code", "each item once")
		case it.Amount < 0:
			return invalidStructure("items.amount", "0 or more")
		}
		seen[it.Code] = true
		outItems = append(outItems, it)
	}
	slices.SortFunc(outItems, func(a, b StructureItem) int { return slices.Index(ItemCodes, a.Code) - slices.Index(ItemCodes, b.Code) })
	if len(instalments) > MaxInstalments {
		return invalidStructure("instalments", "at most 12")
	}
	outInst := make([]StructureInstalment, 0, len(instalments))
	for i, in := range instalments {
		if in.BasisPoints <= 0 || in.BasisPoints > fullPercent {
			return invalidStructure("instalments.percent", "more than 0, at most 100")
		}
		in.Seq = i + 1 // the order given is the order paid
		outInst = append(outInst, in)
	}
	s.Items, s.Instalments = outItems, outInst
	return nil
}

func instalmentsEqual(a, b []StructureInstalment) bool {
	return slices.EqualFunc(a, b, func(x, y StructureInstalment) bool {
		return x.Seq == y.Seq && x.BasisPoints == y.BasisPoints && x.DueOn.Equal(y.DueOn) &&
			x.BlocksRegistration == y.BlocksRegistration
	})
}

// Total is what a student on this structure owes before any waiver.
func (s Structure) Total() money.XAF {
	var t money.XAF
	for _, it := range s.Items {
		t = t.Add(it.Amount)
	}
	return t
}

// Check is one condition for publishing.
type Check struct {
	Code string
	OK   bool
}

// Checks are what publishing needs (LLD M17 §1): something to pay, instalments that total
// 100 %, and due dates in order inside the academic year.
func (s Structure) Checks(year StructureYear) []Check {
	sum, inYear, ordered := 0, len(s.Instalments) > 0, true
	for i, in := range s.Instalments {
		sum += in.BasisPoints
		if in.DueOn.Before(year.StartsOn) || in.DueOn.After(year.EndsOn) {
			inYear = false
		}
		if i > 0 && !in.DueOn.After(s.Instalments[i-1].DueOn) {
			ordered = false
		}
	}
	return []Check{
		{"total_positive", s.Total() > 0},
		{"instalments_total_100", sum == fullPercent},
		{"due_dates_in_year", inYear},
		{"due_dates_in_order", ordered},
	}
}

// Publish makes a draft the structure in force. The caller supersedes the one before it.
func (s *Structure) Publish(year StructureYear, by uuid.UUID, today, now time.Time) error {
	if s.Status != StructureDraft {
		return ErrStructureStatus
	}
	if today.After(year.EndsOn) {
		return ErrYearClosed
	}
	var failed []string
	for _, c := range s.Checks(year) {
		if !c.OK {
			failed = append(failed, c.Code)
		}
	}
	if len(failed) > 0 {
		return apperr.Invalid("fee.structure_incomplete", map[string]any{"failed": failed})
	}
	s.Status, s.PublishedAt, s.PublishedBy = StructurePublished, &now, &by
	s.Version, s.UpdatedAt = s.Version+1, now
	return nil
}

// Supersede retires a published structure when the next version is published.
func (s *Structure) Supersede(now time.Time) error {
	if s.Status != StructurePublished {
		return ErrStructureStatus
	}
	s.Status, s.Version, s.UpdatedAt = StructureSuperseded, s.Version+1, now
	return nil
}

// NextVersion is a new draft copied from a published structure.
func (s Structure) NextVersion(id uuid.UUID, number int, now time.Time) (Structure, error) {
	if s.Status != StructurePublished {
		return Structure{}, ErrStructureStatus
	}
	next := s
	next.ID, next.Number, next.Status, next.Version = id, number, StructureDraft, 1
	next.CreatedAt, next.UpdatedAt, next.PublishedAt, next.PublishedBy = now, now, nil, nil
	next.Items, next.Instalments = slices.Clone(s.Items), slices.Clone(s.Instalments)
	return next, nil
}

// CopyToYear is a new v1 draft for another year, each due date moved by the years between them.
func (s Structure) CopyToYear(id uuid.UUID, from, to StructureYear, now time.Time) Structure {
	years := to.StartsOn.Year() - from.StartsOn.Year()
	next := s
	next.ID, next.YearID, next.Number, next.Status, next.Version = id, to.ID, 1, StructureDraft, 1
	next.CreatedAt, next.UpdatedAt, next.PublishedAt, next.PublishedBy = now, now, nil, nil
	next.Items = slices.Clone(s.Items)
	next.Instalments = slices.Clone(s.Instalments)
	for i := range next.Instalments {
		next.Instalments[i].DueOn = next.Instalments[i].DueOn.AddDate(years, 0, 0)
	}
	return next
}

// PhaseOn is what the structure means on a given day.
func (s Structure) PhaseOn(year StructureYear, today time.Time) Phase {
	switch {
	case s.Status == StructureDraft:
		return PhaseDraft
	case s.Status == StructureSuperseded:
		return PhaseSuperseded
	case today.After(year.EndsOn):
		return PhaseClosed
	case today.Before(year.StartsOn):
		return PhaseApproved
	}
	return PhaseActive
}

// SampleInstalment is one instalment of a sample invoice.
type SampleInstalment struct {
	Seq                int
	Amount             money.XAF
	DueOn              time.Time
	BlocksRegistration bool
}

// SplitInstalments turns percentages into whole francs. Each is rounded down and, when they
// total 100 %, the last takes what is left, so the amounts always add up to the total.
func (s Structure) SplitInstalments() []SampleInstalment {
	total, sum := int64(s.Total()), 0
	out := make([]SampleInstalment, 0, len(s.Instalments))
	var given int64
	for _, in := range s.Instalments {
		a := total / fullPercent * int64(in.BasisPoints)
		a += total % fullPercent * int64(in.BasisPoints) / fullPercent
		given += a
		sum += in.BasisPoints
		out = append(out, SampleInstalment{Seq: in.Seq, Amount: money.XAF(a), DueOn: in.DueOn, BlocksRegistration: in.BlocksRegistration})
	}
	if sum == fullPercent && len(out) > 0 {
		out[len(out)-1].Amount += money.XAF(total - given)
	}
	return out
}
