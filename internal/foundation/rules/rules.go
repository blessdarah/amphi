// Package rules is A-08's academic rules: the numbers results depend on (Admin Flows A-08,
// Paper P1-08, BR-ASSESS-001, 003 to 006). Five sections: the grade scale, the CA / exam
// weights, pass and compensation, GPA and standing, and resits. A university-wide version sets
// all five; a faculty may override weights, pass and compensation, and resits. Every change
// applies from an academic year and needs the Vice-Chancellor's approval (version.go), so
// published results never change. Pure rules live in this file and version.go.
package rules

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// Section is one card of the rules page.
type Section string

const (
	SectionScale    Section = "grade_scale"
	SectionWeights  Section = "weights"
	SectionPass     Section = "pass"
	SectionStanding Section = "standing"
	SectionResits   Section = "resits"
)

// Sections in page order.
var Sections = []Section{SectionScale, SectionWeights, SectionPass, SectionStanding, SectionResits}

// Overridable: a faculty may set its own (Paper P1-08 faculty override drawer). The grade
// scale and GPA are university-wide only: one transcript, one GPA.
func (s Section) Overridable() bool {
	return s == SectionWeights || s == SectionPass || s == SectionResits
}

// Rounding turns a computed mark into the whole mark that is graded, or a GPA into its decimals.
type Rounding string

const (
	RoundHalfUp   Rounding = "half_up"  // 54.5 → 55
	RoundTruncate Rounding = "truncate" // 54.9 → 54
)

// Grade is one band of the scale: marks Min to Max (whole marks out of 100, both included).
type Grade struct {
	Letter   string  `json:"letter"`
	Min      int     `json:"min"`
	Max      int     `json:"max"`
	Point    float64 `json:"point"` // grade points, e.g. 3.5
	RemarkEN string  `json:"remarkEn"`
	RemarkFR string  `json:"remarkFr"`
}

// Scale maps a course mark to a grade.
type Scale struct {
	Grades   []Grade  `json:"grades"` // highest first
	Rounding Rounding `json:"rounding"`
}

// Weights: how CA and the exam combine into a course mark out of 100 (BR-ASSESS-001). A course
// may set its own weighting (M03); this is the default.
type Weights struct {
	CA   int `json:"ca"`
	Exam int `json:"exam"`
}

// Pass: when a course is passed, and when a weak grade can be carried (BR-ASSESS-003, 004).
type Pass struct {
	PassMark    int      `json:"passMark"`    // the lowest mark of a passing grade
	Compensable []string `json:"compensable"` // grades below the pass mark that can be compensated; none: no compensation
	MinGPA      float64  `json:"minGpa"`      // ... when the semester GPA is at least this
	MaxCourses  int      `json:"maxCourses"`  // ... for at most this many courses a semester
}

// CGPAPolicy: which attempt of a course counts in the cumulative GPA.
type CGPAPolicy string

const (
	CGPABestAttempt   CGPAPolicy = "best_attempt"
	CGPALatestAttempt CGPAPolicy = "latest_attempt"
)

// Standing: how GPAs are computed, and when a student is on probation (BR-ASSESS-006).
type Standing struct {
	Decimals       int        `json:"decimals"` // GPAs are shown to this many decimals
	Rounding       Rounding   `json:"rounding"`
	CGPA           CGPAPolicy `json:"cgpa"`
	ProbationBelow float64    `json:"probationBelow"` // a CGPA below this puts the student on probation
	WithdrawAfter  int        `json:"withdrawAfter"`  // consecutive probations before withdrawal; 0: never
}

// ResitMark: what a resit replaces.
type ResitMark string

const (
	ResitReplacesExam ResitMark = "replace_exam" // CA is carried over; the resit takes the exam's place
	ResitReplacesMark ResitMark = "replace_mark" // the resit mark is the course mark
)

// Resits: who can resit a course and what it gives (BR-ASSESS-005).
type Resits struct {
	Grades    []string  `json:"grades"`    // grades that may resit
	RequireCA bool      `json:"requireCa"` // only with the CA submitted
	Cap       string    `json:"cap"`       // the highest grade a resit can give; "": no cap
	Fee       int64     `json:"fee"`       // per course, in the school's currency; 0: free
	Mark      ResitMark `json:"mark"`
}

// Rules is what one version sets. A nil section is not set by it: a university version must
// set all five before it is submitted; an override sets only the ones it changes.
type Rules struct {
	Scale    *Scale    `json:"scale,omitempty"`
	Weights  *Weights  `json:"weights,omitempty"`
	Pass     *Pass     `json:"pass,omitempty"`
	Standing *Standing `json:"standing,omitempty"`
	Resits   *Resits   `json:"resits,omitempty"`
}

// Has reports whether r sets the section.
func (r Rules) Has(s Section) bool {
	switch s {
	case SectionScale:
		return r.Scale != nil
	case SectionWeights:
		return r.Weights != nil
	case SectionPass:
		return r.Pass != nil
	case SectionStanding:
		return r.Standing != nil
	case SectionResits:
		return r.Resits != nil
	}
	return false
}

// Present lists the sections r sets, in page order.
func (r Rules) Present() []Section {
	var out []Section
	for _, s := range Sections {
		if r.Has(s) {
			out = append(out, s)
		}
	}
	return out
}

// Same reports whether a and b set the section identically (both unset counts as the same).
func Same(a, b Rules, s Section) bool {
	switch s {
	case SectionScale:
		return eq(a.Scale, b.Scale, func(x, y Scale) bool {
			return x.Rounding == y.Rounding && slices.Equal(x.Grades, y.Grades)
		})
	case SectionWeights:
		return eq(a.Weights, b.Weights, func(x, y Weights) bool { return x == y })
	case SectionPass:
		return eq(a.Pass, b.Pass, func(x, y Pass) bool {
			return x.PassMark == y.PassMark && x.MinGPA == y.MinGPA && x.MaxCourses == y.MaxCourses &&
				slices.Equal(x.Compensable, y.Compensable)
		})
	case SectionStanding:
		return eq(a.Standing, b.Standing, func(x, y Standing) bool { return x == y })
	case SectionResits:
		return eq(a.Resits, b.Resits, func(x, y Resits) bool {
			return x.RequireCA == y.RequireCA && x.Cap == y.Cap && x.Fee == y.Fee && x.Mark == y.Mark &&
				slices.Equal(x.Grades, y.Grades)
		})
	}
	return true
}

func eq[T any](a, b *T, same func(T, T) bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return same(*a, *b)
}

// Diff lists the sections that differ between from and to, in page order.
func Diff(from, to Rules) []Section {
	var out []Section
	for _, s := range Sections {
		if !Same(from, to, s) {
			out = append(out, s)
		}
	}
	return out
}

// Merge is what applies in a faculty: the university's rules with the override's sections on top.
func Merge(university, override Rules) Rules {
	out := university
	if override.Weights != nil {
		out.Weights = override.Weights
	}
	if override.Pass != nil {
		out.Pass = override.Pass
	}
	if override.Resits != nil {
		out.Resits = override.Resits
	}
	return out
}

// ---------- shape: refused when a draft is saved ----------

const (
	MaxGrades  = 15
	MaxRemark  = 60
	MaxPoint   = 5.0
	MaxFee     = 1_000_000_000
	MaxMinGPA  = MaxPoint
	MaxCourses = 20
	MaxWithdr  = 10
	MaxDecimal = 3
)

var letterRe = regexp.MustCompile(`^[A-Z][+-]?$`)

// Normalise trims and upper-cases what people type, so the same rules compare equal.
func (r *Rules) Normalise() {
	if r.Scale != nil {
		s := *r.Scale
		s.Grades = slices.Clone(s.Grades)
		for i := range s.Grades {
			g := &s.Grades[i]
			g.Letter = strings.ToUpper(strings.TrimSpace(g.Letter))
			g.RemarkEN, g.RemarkFR = strings.TrimSpace(g.RemarkEN), strings.TrimSpace(g.RemarkFR)
			g.Point = round2(g.Point)
		}
		// Highest marks first, as the page shows them.
		slices.SortStableFunc(s.Grades, func(a, b Grade) int { return b.Min - a.Min })
		r.Scale = &s
	}
	if r.Pass != nil {
		p := *r.Pass
		p.Compensable = letters(p.Compensable)
		p.MinGPA = round2(p.MinGPA)
		r.Pass = &p
	}
	if r.Standing != nil {
		s := *r.Standing
		s.ProbationBelow = round2(s.ProbationBelow)
		r.Standing = &s
	}
	if r.Resits != nil {
		x := *r.Resits
		x.Grades = letters(x.Grades)
		x.Cap = strings.ToUpper(strings.TrimSpace(x.Cap))
		r.Resits = &x
	}
}

func letters(in []string) []string {
	out := make([]string, 0, len(in))
	for _, l := range in {
		l = strings.ToUpper(strings.TrimSpace(l))
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// Validate refuses what can't be a rule at all (a mark of 120, an unknown rounding). Coverage,
// order and consistency are checks (Check): a draft may be incomplete. faculty: this is an
// override, which can set only the overridable sections.
func (r Rules) Validate(faculty bool) error {
	if faculty {
		for _, s := range r.Present() {
			if !s.Overridable() {
				return invalid("rules."+string(s), "university-wide only: a faculty can override weights, pass and resits")
			}
		}
	}
	if s := r.Scale; s != nil {
		if len(s.Grades) > MaxGrades {
			return invalid("rules.scale.grades", "at most 15 grades")
		}
		for _, g := range s.Grades {
			switch {
			case !letterRe.MatchString(g.Letter):
				return invalid("rules.scale.grades.letter", "a capital letter, optionally followed by + or -")
			case g.Min < 0 || g.Max > 100 || g.Min > g.Max:
				return invalid("rules.scale.grades.min", "whole marks from 0 to 100, min not above max")
			case g.Point < 0 || g.Point > MaxPoint:
				return invalid("rules.scale.grades.point", "0 to 5")
			case len([]rune(g.RemarkEN)) > MaxRemark || len([]rune(g.RemarkFR)) > MaxRemark:
				return invalid("rules.scale.grades.remark", "at most 60 characters")
			}
		}
		if !rounding(s.Rounding) {
			return invalid("rules.scale.rounding", "half_up or truncate")
		}
	}
	if w := r.Weights; w != nil && (w.CA < 0 || w.CA > 100 || w.Exam < 0 || w.Exam > 100) {
		return invalid("rules.weights", "percentages from 0 to 100")
	}
	if p := r.Pass; p != nil {
		switch {
		case p.PassMark < 0 || p.PassMark > 100:
			return invalid("rules.pass.passMark", "a mark from 0 to 100")
		case p.MinGPA < 0 || p.MinGPA > MaxMinGPA:
			return invalid("rules.pass.minGpa", "0 to 5")
		case p.MaxCourses < 0 || p.MaxCourses > MaxCourses:
			return invalid("rules.pass.maxCourses", "0 to 20")
		case len(p.Compensable) > MaxGrades:
			return invalid("rules.pass.compensable", "at most 15 grades")
		}
	}
	if s := r.Standing; s != nil {
		switch {
		case s.Decimals < 0 || s.Decimals > MaxDecimal:
			return invalid("rules.standing.decimals", "0 to 3")
		case !rounding(s.Rounding):
			return invalid("rules.standing.rounding", "half_up or truncate")
		case s.CGPA != CGPABestAttempt && s.CGPA != CGPALatestAttempt:
			return invalid("rules.standing.cgpa", "best_attempt or latest_attempt")
		case s.ProbationBelow < 0 || s.ProbationBelow > MaxPoint:
			return invalid("rules.standing.probationBelow", "0 to 5")
		case s.WithdrawAfter < 0 || s.WithdrawAfter > MaxWithdr:
			return invalid("rules.standing.withdrawAfter", "0 to 10")
		}
	}
	if x := r.Resits; x != nil {
		switch {
		case len(x.Grades) > MaxGrades:
			return invalid("rules.resits.grades", "at most 15 grades")
		case x.Fee < 0 || x.Fee > MaxFee:
			return invalid("rules.resits.fee", "0 or more")
		case x.Mark != ResitReplacesExam && x.Mark != ResitReplacesMark:
			return invalid("rules.resits.mark", "replace_exam or replace_mark")
		}
	}
	return nil
}

func rounding(r Rounding) bool { return r == RoundHalfUp || r == RoundTruncate }

// ---------- checks: what stops a version being submitted ----------

// Problem is one reason a version can't be submitted yet. Params name the marks or grades,
// so the page can say "Gap: marks 54 and 55 are not mapped to any grade".
type Problem struct {
	Section Section        `json:"section"`
	Code    string         `json:"code"`
	Params  map[string]any `json:"params,omitempty"`
}

// Check lists every problem, in page order. base is the university rules an override sits on
// (its grades are the ones the override's letters must name); nil for a university version.
func Check(r Rules, base *Rules) []Problem {
	var out []Problem
	add := func(s Section, code string, params map[string]any) {
		out = append(out, Problem{Section: s, Code: code, Params: params})
	}
	scale := r.Scale
	if base != nil {
		scale = base.Scale
		if len(r.Present()) == 0 {
			add("", "override.empty", nil)
		}
	} else {
		for _, s := range Sections {
			if !r.Has(s) {
				add(s, "section.missing", nil)
			}
		}
	}
	if base == nil && r.Scale != nil {
		out = append(out, checkScale(*r.Scale)...)
	}
	if w := r.Weights; w != nil && w.CA+w.Exam != 100 {
		add(SectionWeights, "weights.sum", map[string]any{"ca": w.CA, "exam": w.Exam})
	}
	known := map[string]Grade{}
	if scale != nil {
		for _, g := range scale.Grades {
			known[g.Letter] = g
		}
	}
	// Letters name grades of the scale; with no scale yet, section.missing says enough.
	if p := r.Pass; p != nil && scale != nil {
		boundary := false
		for _, g := range scale.Grades {
			boundary = boundary || g.Min == p.PassMark
		}
		if !boundary {
			add(SectionPass, "pass.not_boundary", map[string]any{"mark": p.PassMark})
		}
		for _, l := range p.Compensable {
			g, ok := known[l]
			switch {
			case !ok:
				add(SectionPass, "pass.unknown_grade", map[string]any{"grade": l})
			case g.Max >= p.PassMark:
				add(SectionPass, "pass.compensable_passes", map[string]any{"grade": l})
			}
		}
		if len(p.Compensable) > 0 && p.MaxCourses == 0 {
			add(SectionPass, "pass.no_courses", nil)
		}
	}
	if x := r.Resits; x != nil && scale != nil {
		pass := passMark(r, base)
		for _, l := range x.Grades {
			g, ok := known[l]
			switch {
			case !ok:
				add(SectionResits, "resits.unknown_grade", map[string]any{"grade": l})
			case pass != nil && g.Min >= *pass:
				add(SectionResits, "resits.passing_grade", map[string]any{"grade": l})
			}
		}
		if x.Cap != "" {
			g, ok := known[x.Cap]
			switch {
			case !ok:
				add(SectionResits, "resits.unknown_grade", map[string]any{"grade": x.Cap})
			case pass != nil && g.Min < *pass:
				add(SectionResits, "resits.cap_fails", map[string]any{"grade": x.Cap})
			}
		}
	}
	if s := r.Standing; s != nil && scale != nil && len(scale.Grades) > 0 && s.ProbationBelow > scale.Grades[0].Point {
		add(SectionStanding, "standing.probation_above_scale", map[string]any{"gpa": s.ProbationBelow})
	}
	return out
}

// passMark is the pass mark in force for r: its own, else the base's.
func passMark(r Rules, base *Rules) *int {
	if r.Pass != nil {
		return &r.Pass.PassMark
	}
	if base != nil && base.Pass != nil {
		return &base.Pass.PassMark
	}
	return nil
}

// checkScale: the grades cover 0 to 100 with no gaps or overlaps, each letter once, and a
// higher grade never earns fewer points (Paper P1-08 grade scale · validation errors).
func checkScale(s Scale) []Problem {
	var out []Problem
	add := func(code string, params map[string]any) {
		out = append(out, Problem{Section: SectionScale, Code: code, Params: params})
	}
	if len(s.Grades) < 2 {
		add("scale.too_few", nil)
	}
	seen := map[string]bool{}
	for _, g := range s.Grades {
		if seen[g.Letter] {
			add("scale.duplicate_letter", map[string]any{"grade": g.Letter})
		}
		seen[g.Letter] = true
	}
	// Each mark 0..100: which grades hold it. Report runs of uncovered marks as one gap, and
	// each overlapping mark range once per pair of grades.
	var holders [101][]string
	for _, g := range s.Grades {
		for m := max(g.Min, 0); m <= min(g.Max, 100); m++ {
			holders[m] = append(holders[m], g.Letter)
		}
	}
	for m := 0; m <= 100; {
		switch {
		case len(holders[m]) == 0:
			end := m
			for end < 100 && len(holders[end+1]) == 0 {
				end++
			}
			add("scale.gap", map[string]any{"from": m, "to": end})
			m = end + 1
		case len(holders[m]) > 1:
			end := m
			for end < 100 && slices.Equal(holders[end+1], holders[m]) {
				end++
			}
			add("scale.overlap", map[string]any{"from": m, "to": end, "grades": holders[m]})
			m = end + 1
		default:
			m++
		}
	}
	byMin := slices.Clone(s.Grades)
	slices.SortStableFunc(byMin, func(a, b Grade) int { return a.Min - b.Min })
	for i := 1; i < len(byMin); i++ {
		if byMin[i].Point < byMin[i-1].Point {
			add("scale.points_order", map[string]any{"grade": byMin[i].Letter})
		}
	}
	return out
}

// ---------- grading a mark ----------

// Outcome of one course mark under the rules.
type Outcome string

const (
	OutcomePassed      Outcome = "passed"
	OutcomeCompensable Outcome = "compensable" // failed, but can be compensated (BR-ASSESS-004)
	OutcomeFailed      Outcome = "failed"
)

// Result is a mark graded: rounded to a whole mark, its grade (nil when no grade holds it) and
// what it means for the course (empty without a pass section). The live preview on the grade
// scale page shows exactly this.
type Result struct {
	Mark    float64
	Rounded int
	Grade   *Grade
	Outcome Outcome
	Resit   bool // the grade may resit
}

// Grade grades a course mark out of 100 (0 to 100).
func (r Rules) Grade(mark float64) Result {
	res := Result{Mark: mark}
	if r.Scale == nil {
		return res
	}
	res.Rounded = Round(mark, r.Scale.Rounding)
	for i, g := range r.Scale.Grades {
		if res.Rounded >= g.Min && res.Rounded <= g.Max {
			res.Grade = &r.Scale.Grades[i]
			break
		}
	}
	if p := r.Pass; p != nil {
		switch {
		case res.Rounded >= p.PassMark:
			res.Outcome = OutcomePassed
		case res.Grade != nil && slices.Contains(p.Compensable, res.Grade.Letter):
			res.Outcome = OutcomeCompensable
		default:
			res.Outcome = OutcomeFailed
		}
	}
	if x := r.Resits; x != nil && res.Grade != nil {
		res.Resit = slices.Contains(x.Grades, res.Grade.Letter)
	}
	return res
}

// Round makes a whole mark. The small epsilon keeps 54.5 at 54.5 after float arithmetic
// (CA×0.3 + exam×0.7), so half-up gives 55 and truncate 54.
func Round(mark float64, r Rounding) int {
	const eps = 1e-9
	if r == RoundTruncate {
		return int(math.Floor(mark + eps))
	}
	return int(math.Floor(mark + 0.5 + eps))
}

// ---------- LMD defaults ----------

// LMDDefaults are the rules most Cameroonian universities use under the LMD system (Paper
// P1-08 "Start with LMD defaults"): an 8-grade scale on 4.0 points, CA 30 / exam 70, pass at
// 50 (C), D and D+ compensable with a semester GPA of 2.00 for up to 2 courses, probation below
// a CGPA of 2.00, and resits capped at C.
func LMDDefaults() Rules {
	return Rules{
		Scale: &Scale{Rounding: RoundHalfUp, Grades: []Grade{
			{Letter: "A", Min: 80, Max: 100, Point: 4.0, RemarkEN: "Excellent", RemarkFR: "Excellent"},
			{Letter: "B+", Min: 70, Max: 79, Point: 3.5, RemarkEN: "Very good", RemarkFR: "Très bien"},
			{Letter: "B", Min: 60, Max: 69, Point: 3.0, RemarkEN: "Good", RemarkFR: "Bien"},
			{Letter: "C+", Min: 55, Max: 59, Point: 2.5, RemarkEN: "Fairly good", RemarkFR: "Assez bien"},
			{Letter: "C", Min: 50, Max: 54, Point: 2.0, RemarkEN: "Average", RemarkFR: "Passable"},
			{Letter: "D+", Min: 45, Max: 49, Point: 1.5, RemarkEN: "Weak", RemarkFR: "Faible"},
			{Letter: "D", Min: 40, Max: 44, Point: 1.0, RemarkEN: "Poor", RemarkFR: "Médiocre"},
			{Letter: "F", Min: 0, Max: 39, Point: 0.0, RemarkEN: "Fail", RemarkFR: "Échec"},
		}},
		Weights:  &Weights{CA: 30, Exam: 70},
		Pass:     &Pass{PassMark: 50, Compensable: []string{"D+", "D"}, MinGPA: 2.0, MaxCourses: 2},
		Standing: &Standing{Decimals: 2, Rounding: RoundHalfUp, CGPA: CGPABestAttempt, ProbationBelow: 2.0, WithdrawAfter: 2},
		Resits:   &Resits{Grades: []string{"D+", "D", "F"}, RequireCA: true, Cap: "C", Fee: 10_000, Mark: ResitReplacesExam},
	}
}
