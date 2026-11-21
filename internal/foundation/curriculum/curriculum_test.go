package curriculum

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)

func asAppErr(t *testing.T, err error) *apperr.Error {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) {
		t.Fatalf("want an apperr, got %v", err)
	}
	return e
}

func intp(n int) *int { return &n }

// A 2-level programme, 60 credits, 12 to 18 per semester, option AI from level 2.
func prog() Programme {
	return Programme{ID: uuid.New(), DepartmentID: uuid.New(), Code: "BSC-T", Status: "active", Levels: 2, TotalCredits: 60,
		MinSemesterCredits: intp(12), MaxSemesterCredits: intp(18), Options: []Option{{Code: "AI", FromLevel: 2}}}
}

type bank map[uuid.UUID]Course

func (b bank) add(code string, credits int, active bool) uuid.UUID {
	id := uuid.New()
	b[id] = Course{ID: id, Code: code, Credits: credits, Active: active}
	return id
}

func draft(t *testing.T, p Programme) Version {
	t.Helper()
	v, err := New(uuid.New(), p, 1, 2027, " First version ", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNew(t *testing.T) {
	p := prog()
	v := draft(t, p)
	if v.Status != StatusDraft || v.Version != 1 || v.FromYear != 2027 || v.Notes != "First version" ||
		v.DepartmentID != p.DepartmentID || v.Label() != "v1 (2027)" {
		t.Fatalf("new: %+v", v)
	}
	for _, st := range []string{"closed", "retired"} {
		p.Status = st
		if _, err := New(uuid.New(), p, 1, 2027, "", nil, now); !errors.Is(err, ErrProgrammeClosed) {
			t.Fatalf("%s programme: %v", st, err)
		}
	}
	p.Status = "draft"
	if _, err := New(uuid.New(), p, 1, 1999, "", nil, now); asAppErr(t, err).Params["field"] != "fromYear" {
		t.Fatalf("year: %v", err)
	}
	src := draft(t, prog())
	src.Entries = []Entry{{CourseID: uuid.New(), Level: 1, Semester: 1, Kind: KindCore}}
	c, err := New(uuid.New(), p, 2, 2028, "", &src, now)
	if err != nil || len(c.Entries) != 1 || c.CopiedFrom == nil || *c.CopiedFrom != src.ID {
		t.Fatalf("copy: %+v %v", c, err)
	}
	c.Entries[0].Level = 2
	if src.Entries[0].Level != 1 {
		t.Fatal("a copy must not share entries with its source")
	}
}

func TestSetContents(t *testing.T) {
	p, b := prog(), bank{}
	a, x := b.add("CSC101", 6, true), b.add("CSC102", 4, true)
	v := draft(t, p)
	groups := []Group{{Code: " l1s1-a ", Level: 1, Semester: 1, NameEN: "Group A", NameFR: "Groupe A", MinCredits: 4}}
	entries := []Entry{
		{CourseID: a, Level: 1, Semester: 1, Kind: KindCore, CourseCode: "IGNORED", Credits: 99},
		{CourseID: x, Level: 1, Semester: 1, Kind: KindElective, Group: "L1S1-A"},
	}
	if err := v.SetContents(p, groups, entries, b, now); err != nil {
		t.Fatal(err)
	}
	if v.Version != 2 || v.Groups[0].Code != "L1S1-A" || v.Entries[0].CourseCode != "CSC101" || v.Entries[0].Credits != 6 {
		t.Fatalf("contents: %+v", v)
	}

	bad := map[string]struct {
		g []Group
		e []Entry
	}{
		"entries[0].level":     {nil, []Entry{{CourseID: a, Level: 3, Semester: 1, Kind: KindCore}}},
		"entries[0].semester":  {nil, []Entry{{CourseID: a, Level: 1, Semester: 3, Kind: KindCore}}},
		"entries[0].option":    {nil, []Entry{{CourseID: a, Level: 1, Semester: 1, Option: "AI", Kind: KindCore}}}, // AI from level 2
		"entries[1].courseId":  {nil, []Entry{{CourseID: a, Level: 1, Semester: 1, Kind: KindCore}, {CourseID: a, Level: 2, Semester: 1, Kind: KindCore}}},
		"entries[0].group":     {nil, []Entry{{CourseID: a, Level: 1, Semester: 1, Kind: KindElective, Group: "NONE"}}},
		"entries[0].kind":      {nil, []Entry{{CourseID: a, Level: 1, Semester: 1, Kind: "optional"}}},
		"groups[1].code":       {[]Group{groups[0], groups[0]}, nil},
		"groups[0].minCredits": {[]Group{{Code: "G", Level: 1, Semester: 1, NameEN: "G", NameFR: "G", MinCredits: 0}}, nil},
	}
	for field, c := range bad {
		w := draft(t, p)
		err := w.SetContents(p, c.g, c.e, b, now)
		if e := asAppErr(t, err); e.Code != "request.invalid" || e.Params["field"] != field {
			t.Errorf("%s: %+v", field, e)
		}
		if w.Version != 1 {
			t.Errorf("%s: a refused save must leave the version alone", field)
		}
	}
	// A core entry with a group, and an elective in a group of another semester.
	w := draft(t, p)
	if err := w.SetContents(p, groups, []Entry{{CourseID: x, Level: 1, Semester: 2, Kind: KindElective, Group: "L1S1-A"}}, b, now); asAppErr(t, err).Params["field"] != "entries[0].group" {
		t.Fatalf("group of another semester: %v", err)
	}
	// The same course for two options is allowed.
	w = draft(t, p)
	if err := w.SetContents(p, nil, []Entry{{CourseID: a, Level: 2, Semester: 1, Kind: KindCore}, {CourseID: a, Level: 2, Semester: 1, Option: "AI", Kind: KindCore}}, b, now); err != nil {
		t.Fatalf("course per option: %v", err)
	}
	if err := w.SetContents(p, nil, []Entry{{CourseID: uuid.New(), Level: 1, Semester: 1, Kind: KindCore}}, b, now); asAppErr(t, err).Code != "curriculum.unknown_course" {
		t.Fatalf("unknown course: %v", err)
	}
	// Locked once submitted.
	w.Status = StatusAtDean
	if err := w.SetContents(p, nil, nil, b, now); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked: %v", err)
	}
	if err := w.Edit(intp(2028), nil, now); !errors.Is(err, ErrLocked) {
		t.Fatalf("edit locked: %v", err)
	}
}

// complete builds a version that passes every check: per semester 12 to 18, 60 in all,
// on the common path at level 1 and on option AI at level 2.
func complete(t *testing.T) (Programme, Version, bank) {
	t.Helper()
	p, b := prog(), bank{}
	v := draft(t, p)
	es := []Entry{}
	core := func(level, sem int, option string, credits ...int) {
		for _, c := range credits {
			es = append(es, Entry{CourseID: b.add("C", c, true), Level: level, Semester: sem, Option: option, Kind: KindCore})
		}
	}
	core(1, 1, "", 6, 6, 3) // 15
	core(1, 2, "", 6, 6)    // 12 + group 3 = 15
	core(2, 1, "", 6)       // common part of level 2
	core(2, 1, "AI", 6, 3)  // AI: 15
	core(2, 2, "AI", 6, 6, 3)
	g := []Group{{Code: "L1S2", Level: 1, Semester: 2, NameEN: "Electives", NameFR: "Options", MinCredits: 3}}
	es = append(es, Entry{CourseID: b.add("E1", 3, true), Level: 1, Semester: 2, Kind: KindElective, Group: "L1S2"},
		Entry{CourseID: b.add("E2", 3, true), Level: 1, Semester: 2, Kind: KindElective, Group: "L1S2"})
	if err := v.SetContents(p, g, es, b, now); err != nil {
		t.Fatal(err)
	}
	return p, v, b
}

func TestCheckPasses(t *testing.T) {
	p, v, b := complete(t)
	r := Check(p, v, b)
	if !r.OK() {
		t.Fatalf("problems: %+v", r.Problems)
	}
	want := []SemesterCredits{{1, 1, "", 15}, {1, 2, "", 15}, {2, 1, "AI", 15}, {2, 2, "AI", 15}}
	if !reflect.DeepEqual(r.Semesters, want) {
		t.Fatalf("semesters %+v", r.Semesters)
	}
	if !reflect.DeepEqual(r.Totals, []PathTotal{{"AI", 60}}) {
		t.Fatalf("totals %+v", r.Totals)
	}
}

func TestCheckProblems(t *testing.T) {
	p, v, b := complete(t)
	// Retire a course, empty the group, overload L2S2 with a course that isn't in the bank.
	var retired uuid.UUID
	for i, e := range v.Entries {
		if e.Level == 1 && e.Semester == 1 && e.Credits == 3 {
			retired = e.CourseID
			c := b[retired]
			c.Active = false
			b[retired] = c
			v.Entries[i].Credits = 3
		}
	}
	keep := v.Entries[:0:0]
	for _, e := range v.Entries {
		if e.Kind != KindElective {
			keep = append(keep, e)
		}
	}
	v.Entries = append(keep, Entry{CourseID: uuid.New(), CourseCode: "X", Credits: 6, Level: 2, Semester: 2, Option: "AI", Kind: KindCore})
	r := Check(p, v, b)
	codes := map[string]Problem{}
	for _, pr := range r.Problems {
		codes[pr.Code] = pr
	}
	if pr := codes[ProblemSemesterAboveMax]; pr.Level != 2 || pr.Semester != 2 || pr.Option != "AI" || pr.Credits != 21 || pr.Limit != 18 {
		t.Errorf("above max: %+v", pr)
	}
	if pr := codes[ProblemTotalMismatch]; pr.Credits != 66 || pr.Limit != 60 {
		t.Errorf("total: %+v", pr)
	}
	flagged := false
	for _, pr := range r.Problems {
		flagged = flagged || (pr.Code == ProblemCourseNotActive && pr.CourseID == retired)
	}
	if !flagged {
		t.Errorf("retired course not flagged: %+v", r.Problems)
	}
	if pr := codes[ProblemGroupEmpty]; pr.Group != "L1S2" {
		t.Errorf("empty group: %+v", pr)
	}
	// A course missing from the bank (deleted) counts as not active: the unknown X above.
	n := 0
	for _, pr := range r.Problems {
		if pr.Code == ProblemCourseNotActive {
			n++
		}
	}
	if n != 2 {
		t.Errorf("not active: %d", n)
	}

	// An empty version: every semester empty, and the group check.
	empty := draft(t, p)
	empty.Groups = []Group{{Code: "G", Level: 1, Semester: 1, MinCredits: 9}}
	empty.Entries = []Entry{{CourseID: b.add("E", 3, true), Credits: 3, Level: 1, Semester: 1, Kind: KindElective, Group: "G"}}
	r = Check(p, empty, b)
	got := map[string]int{}
	for _, pr := range r.Problems {
		got[pr.Code]++
	}
	// L1S1 has the group's 9 (below min 12), L1S2, L2S1, L2S2 are empty, the total is off, G can't be satisfied.
	if got[ProblemSemesterBelowMin] != 1 || got[ProblemSemesterEmpty] != 3 || got[ProblemTotalMismatch] != 1 || got[ProblemGroupUnsatisfiable] != 1 {
		t.Fatalf("empty: %v", got)
	}
}

func TestChain(t *testing.T) {
	_, v, _ := complete(t)
	hod, vd, dean, dvc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	add := func(d Decision) { v.Decisions = append(v.Decisions, d) }

	if _, err := v.Submit(hod, []Problem{{Code: ProblemTotalMismatch}}, false, now); asAppErr(t, err).Code != "curriculum.checks_failed" {
		t.Fatalf("checks failed: %v", err)
	}
	d, err := v.Submit(hod, nil, false, now)
	if err != nil || v.Status != StatusAtViceDean || d.Outcome != OutcomeSubmitted || *v.SubmittedBy != hod {
		t.Fatalf("submit: %+v %v", v, err)
	}
	add(d)
	if _, err := v.Submit(hod, nil, false, now); asAppErr(t, err).Code != "curriculum.wrong_status" {
		t.Fatalf("submit twice: %v", err)
	}

	// The submitter can't decide any stage.
	if _, err := v.Approve(hod, "", "", now); !errors.Is(err, ErrOwnSubmission) {
		t.Fatalf("own: %v", err)
	}
	d, err = v.Approve(vd, "Looks right", "", now)
	if err != nil || v.Status != StatusAtDean || d.Stage != StageViceDean || d.Outcome != OutcomeForwarded {
		t.Fatalf("forward: %+v %+v %v", v.Status, d, err)
	}
	add(d)
	// Nobody decides two stages of one submission.
	if _, err := v.Approve(vd, "", "", now); !errors.Is(err, ErrAlreadyDecided) {
		t.Fatalf("twice: %v", err)
	}
	// Return needs a comment.
	if _, err := v.Return(dean, "  ", "", now); asAppErr(t, err).Params["field"] != "comment" {
		t.Fatalf("return without comment: %v", err)
	}
	d, err = v.Return(dean, "Move CSC102 to semester 2", "FB 2026/11", now)
	if err != nil || v.Status != StatusReturned || d.Stage != StageDean || d.Outcome != OutcomeReturned {
		t.Fatalf("return: %v %+v %v", v.Status, d, err)
	}
	add(d)

	// Resubmitted: a new round, so the Vice-Dean may decide again.
	d, _ = v.Submit(hod, nil, false, now)
	add(d)
	if d, err = v.Approve(vd, "", "", now); err != nil {
		t.Fatalf("new round: %v", err)
	}
	add(d)
	d, err = v.Approve(dean, "", "Faculty board 2026/12", now)
	if err != nil || v.Status != StatusAtSenate || d.Stage != StageDean || d.Reference != "Faculty board 2026/12" {
		t.Fatalf("dean: %v %+v %v", v.Status, d, err)
	}
	add(d)
	d, err = v.Approve(dvc, "", "Senate resolution 2027/03", now)
	if err != nil || v.Status != StatusApproved || v.ApprovedAt == nil || d.Stage != StageSenate {
		t.Fatalf("senate: %v %+v %v", v.Status, d, err)
	}
	if _, err := v.Approve(uuid.New(), "", "", now); asAppErr(t, err).Code != "curriculum.wrong_status" {
		t.Fatalf("after approval: %v", err)
	}
	if err := v.CanDelete(); asAppErr(t, err).Code != "curriculum.not_deletable" {
		t.Fatalf("delete approved: %v", err)
	}
}

func TestSubmitOnboarding(t *testing.T) {
	_, v, _ := complete(t)
	d, err := v.Submit(uuid.New(), nil, true, now)
	if err != nil || v.Status != StatusApproved || v.ApprovedAt == nil || d.Stage != StageOnboarding || d.Outcome != OutcomeApproved {
		t.Fatalf("onboarding: %+v %+v %v", v, d, err)
	}
}

func TestPhase(t *testing.T) {
	v := Version{Status: StatusApproved, FromYear: 2024}
	years := []int{2024, 2026, 2028}
	if PhaseOf(v, years, 2025) != PhaseActive {
		t.Fatal("2024 in force in 2025")
	}
	if PhaseOf(v, years, 2026) != PhaseSuperseded {
		t.Fatal("2026 takes over")
	}
	if PhaseOf(Version{Status: StatusApproved, FromYear: 2028}, years, 2026) != PhaseApproved {
		t.Fatal("2028 is for a later intake")
	}
	if PhaseOf(Version{Status: StatusDraft, FromYear: 2024}, years, 2026) != "" {
		t.Fatal("drafts have no phase")
	}
}

func TestCompare(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	base := Version{Entries: []Entry{
		{CourseID: a, Credits: 6, Level: 1, Semester: 1, Kind: KindCore},
		{CourseID: b, Credits: 6, Level: 1, Semester: 2, Kind: KindCore},
	}}
	v := Version{Entries: []Entry{
		{CourseID: a, Credits: 6, Level: 1, Semester: 2, Kind: KindCore}, // moved
		{CourseID: c, Credits: 4, Level: 2, Semester: 1, Kind: KindCore}, // new
	}}
	d := Compare(base, v)
	if len(d.Added) != 1 || d.Added[0].CourseID != c || len(d.Removed) != 1 || d.Removed[0].CourseID != b ||
		len(d.Changed) != 1 || d.Changed[0].Before.Semester != 1 || d.Changed[0].After.Semester != 2 {
		t.Fatalf("diff: %+v", d)
	}
	if d := Compare(v, v); len(d.Added)+len(d.Removed)+len(d.Changed) != 0 {
		t.Fatalf("same: %+v", d)
	}
}

func TestErrorCodesListed(t *testing.T) {
	codes := map[string]bool{}
	for _, c := range ErrorCodes {
		codes[c] = true
	}
	v := Version{Status: StatusApproved}
	errs := []error{ErrNotFound, ErrLocked, ErrYearTaken, ErrProgrammeClosed, ErrOwnSubmission, ErrAlreadyDecided,
		ErrUnknownProgramme, unknownCourse(uuid.New()), wrongStatus(StatusDraft), v.CanDelete()}
	_, err := (&Version{Status: StatusDraft}).Submit(uuid.New(), []Problem{{}}, false, now)
	errs = append(errs, err)
	for _, err := range errs {
		if c := string(asAppErr(t, err).Code); !codes[c] {
			t.Errorf("%s missing from ErrorCodes", c)
		}
	}
}
