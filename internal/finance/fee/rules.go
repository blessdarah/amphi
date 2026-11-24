package fee

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"unisys/internal/platform/money"
)

// A structure's late-payment penalty and fee-hold settings (Paper P2-09 "Instalments and
// penalties", "Fee holds"). Both are snapshotted onto every invoice issued from it, so changing
// a structure never changes an issued invoice.

type PenaltyType string

const (
	PenaltyFlat    PenaltyType = "flat"    // Amount is whole XAF
	PenaltyPercent PenaltyType = "percent" // Amount is basis points of the late instalment
)

type PenaltyMode string

const (
	PenaltyPerInstalment PenaltyMode = "per_instalment" // each late instalment, once
	PenaltyOnce          PenaltyMode = "once"           // the first late instalment only
)

// Penalty is added to the invoice once per instalment (or once in all) when an instalment is
// AfterDays days late and still unpaid. Cap bounds all penalties on one invoice (0: none).
type Penalty struct {
	Amount    int64 // XAF, or basis points for percent
	Type      PenaltyType
	AfterDays int
	Mode      PenaltyMode
	Cap       money.XAF
}

// Calc is the penalty for an instalment with this much left to pay, given what penalties the
// invoice already carries: the cap is never passed.
func (p Penalty) Calc(remaining, already money.XAF) money.XAF {
	var a money.XAF
	switch p.Type {
	case PenaltyFlat:
		a = money.XAF(p.Amount)
	case PenaltyPercent:
		a = money.XAF(int64(remaining) * p.Amount / fullPercent)
	}
	if p.Cap > 0 {
		a = min(a, p.Cap-already)
	}
	return max(a, 0)
}

// Hold blocks: what a student on a fee hold can't do.
const (
	BlockRegistration = "registration"
	BlockResults      = "results"
	BlockTranscripts  = "transcripts"
	BlockExams        = "exams"
	BlockHall         = "hall"
)

var HoldBlocks = []string{BlockRegistration, BlockResults, BlockTranscripts, BlockExams, BlockHall}

// RoleBursar may always lift a fee hold by hand.
const RoleBursar = "bursar"

const (
	maxHoldReasons   = 10
	maxReasonLength  = 80
	maxLiftRoles     = 12
	maxGraceDays     = 365
	maxPenaltyDays   = 365
	maxPenaltyAmount = 100_000_000
)

// HoldSettings say when an overdue instalment puts a student on a fee hold and what it does.
// An instalment is overdue for holds once DueOn + GraceDays is past and the invoice's overdue
// amount is at least IgnoreBelow.
type HoldSettings struct {
	GraceDays   int
	IgnoreBelow money.XAF
	Blocks      []string // HoldBlocks
	LiftRoles   []string // role keys; always includes the Bursar
	Reasons     []string // reasons offered when lifting by hand
}

// DefaultHoldSettings are what a structure has until the Bursar changes them: no grace, block
// registration (BR-FIN-001), only the Bursar lifts.
func DefaultHoldSettings() HoldSettings {
	return HoldSettings{Blocks: []string{BlockRegistration}, LiftRoles: []string{RoleBursar}, Reasons: []string{}}
}

// StructureRules are a structure's penalty (nil: none) and hold settings.
type StructureRules struct {
	Penalty *Penalty
	Holds   HoldSettings
}

// normalise checks the rules and puts them in a stable form. roleExists says whether a role key
// is in the catalogue.
func (r StructureRules) normalise(roleExists func(string) bool) (StructureRules, error) {
	if p := r.Penalty; p != nil {
		switch {
		case p.Type != PenaltyFlat && p.Type != PenaltyPercent:
			return r, invalidStructure("penalty.type", "flat or percent")
		case p.Amount <= 0 || p.Amount > maxPenaltyAmount:
			return r, invalidStructure("penalty.amount", "more than 0")
		case p.Type == PenaltyPercent && p.Amount > fullPercent:
			return r, invalidStructure("penalty.amount", "at most 100 %")
		case p.AfterDays < 0 || p.AfterDays > maxPenaltyDays:
			return r, invalidStructure("penalty.afterDays", "0 to 365")
		case p.Mode != PenaltyPerInstalment && p.Mode != PenaltyOnce:
			return r, invalidStructure("penalty.mode", "per_instalment or once")
		case p.Cap < 0:
			return r, invalidStructure("penalty.cap", "0 or more")
		case p.Type == PenaltyFlat && p.Cap > 0 && p.Cap < money.XAF(p.Amount):
			return r, invalidStructure("penalty.cap", "at least one penalty")
		}
		cp := *p
		r.Penalty = &cp
	}
	h := r.Holds
	switch {
	case h.GraceDays < 0 || h.GraceDays > maxGraceDays:
		return r, invalidStructure("holds.graceDays", "0 to 365")
	case h.IgnoreBelow < 0:
		return r, invalidStructure("holds.ignoreBelow", "0 or more")
	case len(h.Blocks) == 0:
		return r, invalidStructure("holds.blocks", "at least one")
	case len(h.Reasons) > maxHoldReasons:
		return r, invalidStructure("holds.reasons", "at most 10")
	case len(h.LiftRoles) > maxLiftRoles:
		return r, invalidStructure("holds.liftRoles", "at most 12")
	}
	blocks := make([]string, 0, len(h.Blocks))
	for _, b := range h.Blocks {
		if !slices.Contains(HoldBlocks, b) {
			return r, invalidStructure("holds.blocks", "registration, results, transcripts, exams or hall")
		}
		if !slices.Contains(blocks, b) {
			blocks = append(blocks, b)
		}
	}
	slices.SortFunc(blocks, func(a, b string) int { return slices.Index(HoldBlocks, a) - slices.Index(HoldBlocks, b) })
	roles := []string{RoleBursar}
	for _, k := range h.LiftRoles {
		if k == RoleBursar || slices.Contains(roles, k) {
			continue
		}
		if roleExists == nil || !roleExists(k) {
			return r, invalidStructure("holds.liftRoles", "roles of the catalogue")
		}
		roles = append(roles, k)
	}
	slices.Sort(roles[1:])
	reasons := make([]string, 0, len(h.Reasons))
	for _, s := range h.Reasons {
		s = strings.TrimSpace(s)
		if s == "" || utf8.RuneCountInString(s) > maxReasonLength {
			return r, invalidStructure("holds.reasons", "1 to 80 characters each")
		}
		if !slices.Contains(reasons, s) {
			reasons = append(reasons, s)
		}
	}
	r.Holds = HoldSettings{GraceDays: h.GraceDays, IgnoreBelow: h.IgnoreBelow, Blocks: blocks, LiftRoles: roles, Reasons: reasons}
	return r, nil
}

func (r StructureRules) equal(o StructureRules) bool {
	if (r.Penalty == nil) != (o.Penalty == nil) || (r.Penalty != nil && *r.Penalty != *o.Penalty) {
		return false
	}
	a, b := r.Holds, o.Holds
	return a.GraceDays == b.GraceDays && a.IgnoreBelow == b.IgnoreBelow && slices.Equal(a.Blocks, b.Blocks) &&
		slices.Equal(a.LiftRoles, b.LiftRoles) && slices.Equal(a.Reasons, b.Reasons)
}

func (r StructureRules) clone() StructureRules {
	out := StructureRules{Holds: HoldSettings{GraceDays: r.Holds.GraceDays, IgnoreBelow: r.Holds.IgnoreBelow,
		Blocks: slices.Clone(r.Holds.Blocks), LiftRoles: slices.Clone(r.Holds.LiftRoles), Reasons: slices.Clone(r.Holds.Reasons)}}
	if r.Penalty != nil {
		p := *r.Penalty
		out.Penalty = &p
	}
	return out
}

// SetRules replaces a draft's penalty and hold settings. It reports whether anything changed.
func (s *Structure) SetRules(r StructureRules, roleExists func(string) bool, now time.Time) (bool, error) {
	if s.Status != StructureDraft {
		return false, ErrStructureImmutable
	}
	n, err := r.normalise(roleExists)
	if err != nil {
		return false, err
	}
	if n.equal(s.Rules) {
		return false, nil
	}
	s.Rules, s.Version, s.UpdatedAt = n, s.Version+1, now
	return true, nil
}
