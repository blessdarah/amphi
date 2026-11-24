package rules

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

func codes(ps []Problem) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return out
}

func TestLMDDefaultsPassEveryCheck(t *testing.T) {
	r := LMDDefaults()
	r.Normalise()
	if err := r.Validate(false); err != nil {
		t.Fatal(err)
	}
	if ps := Check(r, nil); len(ps) != 0 {
		t.Fatalf("defaults have problems: %v", ps)
	}
}

// Paper P1-08 grade scale · validation errors: C+ starts at 56 (gap 54–55) and C ends at 53
// (no, 53 leaves 54 uncovered), D+ ends at 50 (overlap with C at 50).
func TestScaleGapsAndOverlaps(t *testing.T) {
	r := LMDDefaults()
	g := r.Scale.Grades
	g[3].Min = 56 // C+ 56–59
	g[4].Max = 53 // C 50–53
	g[5].Max = 50 // D+ 45–50
	ps := Check(r, nil)
	want := []Problem{
		{Section: SectionScale, Code: "scale.overlap", Params: map[string]any{"from": 50, "to": 50, "grades": []string{"C", "D+"}}},
		{Section: SectionScale, Code: "scale.gap", Params: map[string]any{"from": 54, "to": 55}},
		{Section: SectionPass, Code: "pass.compensable_passes", Params: map[string]any{"grade": "D+"}}, // D+ now reaches 50
	}
	if !reflect.DeepEqual(ps, want) {
		t.Fatalf("got %#v", ps)
	}
}

func TestChecksAcrossSections(t *testing.T) {
	r := LMDDefaults()
	r.Weights.CA = 40                                                            // 40 + 70
	r.Pass.PassMark = 52                                                         // not where a grade starts
	r.Pass.Compensable = []string{"C", "E"}                                      // C passes; E doesn't exist
	r.Resits = &Resits{Grades: []string{"B"}, Cap: "D", Mark: ResitReplacesExam} // B passes; a D cap fails
	r.Scale.Grades[1].Point = 4.5                                                // B+ above A
	got := codes(Check(r, nil))
	want := []string{"scale.points_order", "weights.sum", "pass.not_boundary", "pass.compensable_passes",
		"pass.unknown_grade", "resits.passing_grade", "resits.cap_fails"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := codes(Check(Rules{Weights: &Weights{CA: 30, Exam: 70}}, nil)); !reflect.DeepEqual(got,
		[]string{"section.missing", "section.missing", "section.missing", "section.missing"}) {
		t.Fatalf("missing sections: %v", got)
	}
}

func TestOverrideIsCheckedAgainstTheUniversityScale(t *testing.T) {
	base := LMDDefaults()
	fhs := Rules{Pass: &Pass{PassMark: 60, MaxCourses: 0}} // FHS: pass at 60 (B), no compensation
	if ps := Check(fhs, &base); len(ps) != 0 {
		t.Fatalf("FHS override: %v", ps)
	}
	// With FHS passing at 60, C (50–54) is no longer a fail grade to resit... but a C+ cap now fails.
	fhs.Resits = &Resits{Grades: []string{"C"}, Cap: "C", Mark: ResitReplacesExam}
	if got := codes(Check(fhs, &base)); !reflect.DeepEqual(got, []string{"resits.cap_fails"}) {
		t.Fatalf("got %v", got)
	}
	if got := codes(Check(Rules{}, &base)); !reflect.DeepEqual(got, []string{"override.empty"}) {
		t.Fatalf("empty override: %v", got)
	}
	if err := (Rules{Scale: base.Scale}).Validate(true); err == nil {
		t.Fatal("a faculty overrode the grade scale")
	}
}

func TestGradeAMark(t *testing.T) {
	r := LMDDefaults()
	cases := []struct {
		mark    float64
		round   Rounding
		rounded int
		letter  string
		outcome Outcome
		resit   bool
	}{
		{54.5, RoundHalfUp, 55, "C+", OutcomePassed, false},
		{54.5, RoundTruncate, 54, "C", OutcomePassed, false},
		{49.9, RoundTruncate, 49, "D+", OutcomeCompensable, true},
		{39.4, RoundHalfUp, 39, "F", OutcomeFailed, true},
		{79.5, RoundHalfUp, 80, "A", OutcomePassed, false},
		{0.3*54 + 0.7*55, RoundHalfUp, 55, "C+", OutcomePassed, false}, // 54.7, float noise and all
	}
	for _, c := range cases {
		r.Scale.Rounding = c.round
		res := r.Grade(c.mark)
		if res.Rounded != c.rounded || res.Grade == nil || res.Grade.Letter != c.letter || res.Outcome != c.outcome || res.Resit != c.resit {
			t.Errorf("%v %s: %+v", c.mark, c.round, res)
		}
	}
	r.Scale.Grades[3].Min = 56 // a gap at 55
	r.Scale.Rounding = RoundHalfUp
	if res := r.Grade(54.5); res.Grade != nil || res.Rounded != 55 {
		t.Errorf("gap: %+v", res)
	}
}

func TestLifecycle(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	registrar, vc := uuid.New(), uuid.New()
	v, err := New(uuid.New(), nil, 2026, OriginDefaults, LMDDefaults(), nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Submit(registrar, "  ", nil, false, 0, 0, now); err == nil {
		t.Fatal("submitted without a reason once live")
	}
	if err := v.Submit(registrar, "x", []Problem{{Code: "weights.sum"}}, false, 0, 0, now); apperr.As(err).Code != "rules.checks_failed" {
		t.Fatalf("submitted with problems: %v", err)
	}
	if err := v.Submit(registrar, "Senate resolution 2026/14", nil, false, 0, 0, now); err != nil || v.Status != StatusPending {
		t.Fatalf("submit: %v %s", err, v.Status)
	}
	if err := v.SetRules(LMDDefaults(), now); err != ErrLocked {
		t.Fatalf("edited while pending: %v", err)
	}
	if err := v.Approve(registrar, "", 1, 0, now); err != ErrOwnProposal {
		t.Fatalf("approved own proposal: %v", err)
	}
	if err := v.Reject(vc, " ", now); err == nil {
		t.Fatal("rejected without saying why")
	}
	if err := v.Withdraw(now); err != nil || v.Status != StatusDraft || v.ProposedBy != nil {
		t.Fatalf("withdraw: %v %+v", err, v)
	}
	_ = v.Submit(registrar, "again", nil, false, 0, 0, now)
	if err := v.Approve(vc, "ok", 4, 0, now); err != nil || v.Label() != "v4" || v.Status != StatusApproved {
		t.Fatalf("approve: %v %s", err, v.Label())
	}
	if err := v.CanDelete(); err == nil {
		t.Fatal("deleted an approved version")
	}

	// Onboarding: approved at once, no decider, no reason needed.
	o, _ := New(uuid.New(), nil, 2026, OriginDefaults, LMDDefaults(), nil, now)
	if err := o.Submit(registrar, "", nil, true, 1, 0, now); err != nil || !o.Onboarding() || o.Label() != "v1" {
		t.Fatalf("onboarding: %v %+v", err, o)
	}
}

func TestResolveAndPhases(t *testing.T) {
	fhs := uuid.New()
	mk := func(f *uuid.UUID, year, n, m int, r Rules) Version {
		return Version{ID: uuid.New(), FacultyID: f, FromYear: year, Number: n, Minor: m, Status: StatusApproved, Rules: r}
	}
	v3 := mk(nil, 2024, 3, 0, LMDDefaults())
	r4 := LMDDefaults()
	r4.Pass.Compensable = []string{"D+"} // only the pass section changes
	v4 := mk(nil, 2025, 4, 0, r4)
	r5 := LMDDefaults()
	r5.Scale.Rounding = RoundTruncate
	r5.Pass.Compensable = []string{"D+"} // as v4: only the rounding changes
	v5 := mk(nil, 2027, 5, 0, r5)        // scheduled
	o1 := mk(&fhs, 2026, 4, 1, Rules{Pass: &Pass{PassMark: 60}})
	all := []Version{v5, o1, v4, v3}

	e := Resolve(all, nil, 2026)
	if e.Rules.Pass.Compensable[0] != "D+" || len(e.Rules.Pass.Compensable) != 1 {
		t.Fatalf("university 2026: %+v", e.Rules.Pass)
	}
	if s := e.Sources[SectionScale]; s.Label != "v4" || s.Since != 2024 {
		t.Errorf("scale unchanged since v3: %+v", s)
	}
	if s := e.Sources[SectionPass]; s.Since != 2025 {
		t.Errorf("pass changed in v4: %+v", s)
	}
	f := Resolve(all, &fhs, 2026)
	if f.Rules.Pass.PassMark != 60 || f.Sources[SectionPass].Label != "v4.1" || f.Sources[SectionScale].Label != "v4" {
		t.Errorf("FHS 2026: %+v %+v", f.Rules.Pass, f.Sources)
	}
	if e := Resolve(all, nil, 2023); len(e.Sources) != 0 {
		t.Errorf("before any rules: %+v", e)
	}

	years := []int{2024, 2025, 2027}
	for v, want := range map[*Version]Phase{&v3: PhaseSuperseded, &v4: PhaseInForce, &v5: PhaseScheduled} {
		if got := PhaseOf(*v, years, 2026); got != want {
			t.Errorf("%s: %s, want %s", v.Label(), got, want)
		}
	}
	if p, ok := Previous(all, v5); !ok || p.ID != v4.ID {
		t.Errorf("v5 replaces v4: %v", p.Label())
	}
	if got := Diff(v4.Rules, v5.Rules); !reflect.DeepEqual(got, []Section{SectionScale}) {
		t.Errorf("v5 changes: %v", got)
	}
	if EarliestYear(2026, true) != 2027 || EarliestYear(2026, false) != 2026 {
		t.Error("earliest year")
	}
}
