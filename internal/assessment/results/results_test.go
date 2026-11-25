package results

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// lmd is the LMD defaults (A-08): A 80+ 4.0 · B+ 70 3.5 · B 60 3.0 · C+ 55 2.5 · C 50 2.0 ·
// D+ 45 1.5 · D 40 1.0 · F 0; pass at 50, D+ and D compensable at a GPA of 2.00 for up to 2
// courses; D+, D and F may resit.
func lmd() Policy {
	grades := []struct {
		letter string
		min    int
		point  float64
	}{{"A", 80, 4}, {"B+", 70, 3.5}, {"B", 60, 3}, {"C+", 55, 2.5}, {"C", 50, 2}, {"D+", 45, 1.5}, {"D", 40, 1}, {"F", 0, 0}}
	return Policy{
		Grade: func(tenths int) (Grade, bool) {
			mark := (tenths + 5) / 10 // half up
			for _, g := range grades {
				if mark >= g.min {
					out := Grade{Letter: g.letter, Point: g.point, Rounded: mark, Outcome: "passed"}
					switch {
					case mark >= 50:
					case g.letter == "D+" || g.letter == "D":
						out.Outcome, out.Resit = "compensable", true
					default:
						out.Outcome, out.Resit = "failed", true
					}
					return out, true
				}
			}
			return Grade{}, false
		},
		PassMark: 50, MinGPA: 2.0, MaxCourses: 2, RoundGPA: RoundTo(2, false),
	}
}

type fixture struct {
	students []Student
	lines    []Line
	courses  map[uuid.UUID]Course
	sheets   map[uuid.UUID]Sheet
}

// cohort is one student on courses of the given credits, with totals in whole marks (-1: excused).
func cohort(credits []int, marks []int) (fixture, Student) {
	st := Student{ID: uuid.New(), Matricule: "26SC0001", Name: "Ndi Clovis"}
	f := fixture{students: []Student{st}, courses: map[uuid.UUID]Course{}, sheets: map[uuid.UUID]Sheet{}}
	for i, cr := range credits {
		off := uuid.New()
		f.lines = append(f.lines, Line{StudentID: st.ID, OfferingID: off, Credits: cr})
		f.courses[off] = Course{OfferingID: off, CourseCode: string(rune('A'+i)) + "01", Credits: cr}
		sh := Sheet{SheetID: uuid.New(), OfferingID: off, Status: "approved", Totals: map[uuid.UUID]int{}, Excused: map[uuid.UUID]bool{}}
		if marks[i] < 0 {
			sh.Excused[st.ID] = true
		} else {
			sh.Totals[st.ID] = marks[i] * 10
		}
		f.sheets[off] = sh
	}
	return f, st
}

func one(t *testing.T, credits, marks []int, decisions ...Decision) StudentResult {
	t.Helper()
	f, _ := cohort(credits, marks)
	rs := Compute(lmd(), f.students, f.lines, f.courses, f.sheets, decisions)
	if len(rs) != 1 {
		t.Fatalf("results: %d", len(rs))
	}
	return rs[0]
}

func TestProposals(t *testing.T) {
	cases := []struct {
		name     string
		credits  []int
		marks    []int
		proposal Outcome
		earned   int
		gpa      float64
	}{
		{"all passed", []int{6, 6, 4}, []int{72, 55, 50}, OutcomePass, 16, 2.75},
		// D+ (1.5) carried: GPA (3.5×6 + 3×6 + 1.5×4) / 16 = 2.81 ≥ 2.00, one course ≤ 2.
		{"compensated", []int{6, 6, 4}, []int{72, 60, 47}, OutcomeCompensated, 16, 2.81},
		// D (1.0) twice with a GPA below 2.00: not carried, both may resit.
		{"resit", []int{6, 6, 4}, []int{52, 41, 42}, OutcomeResit, 6, 1.38},
		{"three compensable", []int{4, 4, 4, 4}, []int{90, 47, 46, 45}, OutcomeResit, 4, 2.13},
		{"deferred", []int{6, 6}, []int{72, -1}, OutcomeDeferred, 6, 3.5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := one(t, c.credits, c.marks)
			if r.Proposal != c.proposal || r.Outcome != c.proposal {
				t.Errorf("proposal %s outcome %s, want %s", r.Proposal, r.Outcome, c.proposal)
			}
			if r.Earned != c.earned {
				t.Errorf("earned %d, want %d", r.Earned, c.earned)
			}
			if r.GPA == nil || *r.GPA != c.gpa {
				t.Errorf("gpa %v, want %v", r.GPA, c.gpa)
			}
		})
	}
}

func TestRepeatWhenAGradeCannotResit(t *testing.T) {
	p := lmd()
	grade := p.Grade
	p.Grade = func(tenths int) (Grade, bool) {
		g, ok := grade(tenths)
		if g.Letter == "F" {
			g.Resit = false
		}
		return g, ok
	}
	f, _ := cohort([]int{6, 6}, []int{70, 20})
	r := Compute(p, f.students, f.lines, f.courses, f.sheets, nil)[0]
	if r.Proposal != OutcomeRepeat {
		t.Errorf("proposal %s, want repeat", r.Proposal)
	}
}

func TestBorderline(t *testing.T) {
	// 48 is two below the pass mark, and not carried by compensation (GPA 1.75).
	if r := one(t, []int{6, 6}, []int{52, 48}); !slices.Contains(r.Borderline, NearPass) {
		t.Errorf("48: %v", r.Borderline)
	}
	if r := one(t, []int{6, 6}, []int{70, 48}); slices.Contains(r.Borderline, NearPass) {
		t.Errorf("48 carried by compensation is not borderline: %v", r.Borderline)
	}
	if r := one(t, []int{6, 6}, []int{52, 45}); slices.Contains(r.Borderline, NearPass) {
		t.Errorf("45 is not near: %v", r.Borderline)
	}
	// (2×6 + 1.5×6) / 12 = 1.75: below 2.00 by more than 0.10, not borderline.
	if r := one(t, []int{6, 6}, []int{50, 45}); slices.Contains(r.Borderline, NearGPA) {
		t.Errorf("1.75 is not near: %v", r.Borderline)
	}
	// C+ 5 cr, D+ 6 cr: (12.5 + 9) / 11 = 1.95, within 0.10 of 2.00.
	if r := one(t, []int{5, 6}, []int{55, 45}); !slices.Contains(r.Borderline, NearGPA) || r.Proposal != OutcomeResit {
		t.Errorf("1.95: %v %s", r.Borderline, r.Proposal)
	}
	// Three compensable courses where two are allowed, with the GPA high enough.
	if r := one(t, []int{4, 4, 4, 4}, []int{90, 47, 46, 45}); !slices.Contains(r.Borderline, OverLimit) {
		t.Errorf("over limit: %v", r.Borderline)
	}
}

func TestDecisionsOverrideTheProposal(t *testing.T) {
	f, st := cohort([]int{6, 6}, []int{52, 48})
	by := uuid.New()
	rs := Compute(lmd(), f.students, f.lines, f.courses, f.sheets, []Decision{{StudentID: st.ID, Outcome: OutcomePass, Reason: "condoned", By: by}})
	r := rs[0]
	if r.Proposal != OutcomeResit || r.Outcome != OutcomePass || r.Reason != "condoned" || r.DecidedBy == nil || *r.DecidedBy != by {
		t.Errorf("%+v", r)
	}
	// Raw marks are unchanged by a decision (BR-ASSESS-013).
	for _, c := range r.Courses {
		if c.CourseCode == "B01" && (c.Total == nil || *c.Total != 480 || c.Outcome != CourseFailed) {
			t.Errorf("course: %+v", c)
		}
	}
}

func TestDecide(t *testing.T) {
	d := Deliberation{Status: StatusOpen}
	st, by, now := uuid.New(), uuid.New(), time.Now()
	if err := d.Decide(st, OutcomeResit, OutcomePass, "  ", by, now); err == nil {
		t.Error("an outcome apart from the proposal needs a reason")
	}
	if err := d.Decide(st, OutcomeResit, "promoted", "x", by, now); err == nil {
		t.Error("unknown outcome")
	}
	if err := d.Decide(st, OutcomeResit, OutcomePass, "condoned by the jury", by, now); err != nil || len(d.Decisions) != 1 {
		t.Fatalf("%v %v", err, d.Decisions)
	}
	if err := d.Decide(st, OutcomeResit, OutcomeResit, "", by, now); err != nil || len(d.Decisions) != 0 {
		t.Errorf("choosing the proposal clears the decision: %v %v", err, d.Decisions)
	}
	d.Status = StatusSigned
	if err := d.Decide(st, OutcomeResit, OutcomePass, "late", by, now); err == nil {
		t.Error("signed: no more decisions")
	}
}

func TestJury(t *testing.T) {
	today := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	p, m := uuid.New(), uuid.New()
	if _, err := NewJury(p, nil, today, today); err == nil {
		t.Error("ends today: refused")
	}
	if _, err := NewJury(uuid.Nil, nil, today.AddDate(0, 0, 3), today); err == nil {
		t.Error("no president")
	}
	ms, err := NewJury(p, []uuid.UUID{m, p, m}, today.AddDate(0, 0, 3), today)
	if err != nil || len(ms) != 2 || !ms[0].President || ms[1].UserID != m {
		t.Fatalf("%v %v", err, ms)
	}
	d := Deliberation{Members: ms, EndsOn: today.AddDate(0, 0, 3)}
	if !d.Sits(m, today.AddDate(0, 0, 3)) || d.Sits(m, today.AddDate(0, 0, 4)) || d.Sits(uuid.New(), today) {
		t.Error("membership ends after EndsOn (BR-ACCESS-004)")
	}
	if d.President() != p {
		t.Error("president")
	}
	var many []uuid.UUID
	for range MaxMembers {
		many = append(many, uuid.New())
	}
	if _, err := NewJury(p, many, today.AddDate(0, 0, 3), today); err == nil {
		t.Error("too many members")
	}
}

func TestSignAndPublish(t *testing.T) {
	d := Deliberation{Status: StatusOpen, Version: 3}
	by, now := uuid.New(), time.Now()
	if err := d.Publish(by, now); err == nil {
		t.Error("open: can't publish")
	}
	sheet := uuid.New()
	if err := d.Sign(by, " notes ", []StudentResult{{Courses: []CourseResult{{SheetID: sheet}, {SheetID: sheet}}}}, now); err != nil {
		t.Fatal(err)
	}
	if d.Status != StatusSigned || d.Minutes != "notes" || d.Version != 4 || !slices.Equal(d.Sheets(), []uuid.UUID{sheet}) {
		t.Errorf("%+v", d)
	}
	if err := d.Sign(by, "", nil, now); err == nil {
		t.Error("signed twice")
	}
	if err := d.Publish(by, now); err != nil || d.Status != StatusPublished || d.Version != 5 {
		t.Errorf("%v %+v", err, d)
	}
}

func TestReady(t *testing.T) {
	f, _ := cohort([]int{6, 6}, []int{70, 60})
	if r := Ready(f.lines, f.courses, f.sheets); !r.Ready() || r.Approved != 2 {
		t.Errorf("%+v", r)
	}
	for id, sh := range f.sheets {
		sh.Status = "at_dean"
		f.sheets[id] = sh
		break
	}
	if r := Ready(f.lines, f.courses, f.sheets); r.Ready() || r.Approved != 1 {
		t.Errorf("one at the Dean: %+v", r)
	}
	if r := Ready(f.lines, f.courses, map[uuid.UUID]Sheet{}); r.Ready() || r.Courses[0].Status != "not_started" {
		t.Errorf("no sheets: %+v", r)
	}
	if (Readiness{}).Ready() {
		t.Error("no courses: not ready")
	}
}
