package registration

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

var now = time.Date(2026, 9, 10, 9, 0, 0, 0, time.UTC)

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func ptr(n int) *int { return &n }

func offering(courseCode string, course uuid.UUID, group string, credits int, slots ...Slot) Offering {
	return Offering{ID: uuid.New(), CourseID: course, CourseCode: courseCode, Group: group, Credits: credits, Slots: slots,
		Status: OfferingApproved}
}

// a catalogue: CSC201 required (two groups), MAT201 required, CSC211 and CSC221 electives
type fixture struct {
	cat                                      Catalogue
	csc201a, csc201b, mat201, csc211, csc221 Offering
}

func newFixture() fixture {
	c201, m201, c211, c221 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f := fixture{
		csc201a: offering("CSC201", c201, "G1", 6, Slot{1, 8 * 60, 10 * 60}),
		csc201b: offering("CSC201", c201, "G2", 6, Slot{2, 8 * 60, 10 * 60}),
		mat201:  offering("MAT201", m201, "G1", 6, Slot{3, 8 * 60, 10 * 60}),
		csc211:  offering("CSC211", c211, "G1", 5, Slot{1, 9 * 60, 11 * 60}), // clashes with CSC201 G1
		csc221:  offering("CSC221", c221, "G1", 5, Slot{4, 14 * 60, 16 * 60}),
	}
	f.cat = Catalogue{Offerings: map[uuid.UUID]Offering{}, Kinds: map[uuid.UUID]LineKind{
		c201: LineRequired, m201: LineRequired, c211: LineElective, c221: LineElective}}
	for _, o := range []Offering{f.csc201a, f.csc201b, f.mat201, f.csc211, f.csc221} {
		f.cat.Offerings[o.ID] = o
	}
	return f
}

func draft(f fixture, min, max int) *Registration {
	r := &Registration{ID: uuid.New(), Status: StatusDraft, Credits: CreditRange{min, max}, Version: 1}
	r.Prefill(f.cat, now)
	return r
}

func TestPrefillTakesFirstGroupOfEachRequiredCourse(t *testing.T) {
	f := newFixture()
	r := draft(f, 12, 24)
	if len(r.Lines) != 2 || r.Total() != 12 {
		t.Fatalf("lines %+v", r.Lines)
	}
	for _, l := range r.Lines {
		if !l.Locked || l.Kind != LineRequired {
			t.Errorf("%+v", l)
		}
		if l.CourseID == f.csc201a.CourseID && l.OfferingID != f.csc201a.ID {
			t.Error("not the first group")
		}
	}
	if r.Prefill(f.cat, now) {
		t.Error("a second prefill changed something")
	}
}

func TestPrefillSkipsFullGroups(t *testing.T) {
	f := newFixture()
	full := f.cat.Offerings[f.csc201a.ID]
	full.Capacity, full.SeatsTaken = ptr(30), 30
	f.cat.Offerings[full.ID] = full
	r := draft(f, 0, 24)
	for _, l := range r.Lines {
		if l.OfferingID == full.ID {
			t.Error("prefilled a full group")
		}
	}
}

func TestAddChecksEachRule(t *testing.T) {
	f := newFixture()
	cases := []struct {
		name string
		add  Offering
		want string
	}{
		{"elective", f.csc221, ""},
		{"clash", f.csc211, "registration.clash"},
		{"not in my catalogue", offering("PHY101", uuid.New(), "G1", 4), "registration.offering_not_open"},
		{"same group twice", f.mat201, "registration.course_already_added"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := draft(f, 0, 30)
			o := c.add
			if _, ok := f.cat.Offerings[o.ID]; !ok && c.want != "registration.offering_not_open" {
				t.Fatal("bad fixture")
			}
			if got := code(r.Add(o, f.cat, now)); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestAddAnotherGroupSwitchesAndKeepsTheLock(t *testing.T) {
	f := newFixture()
	r := draft(f, 0, 30)
	if err := r.Add(f.csc211, f.cat, now); code(err) != "registration.clash" {
		t.Fatalf("CSC211 should clash with CSC201 G1: %v", err)
	}
	if err := r.Add(f.csc201b, f.cat, now); err != nil {
		t.Fatal(err)
	}
	i := r.lineFor(f.csc201a.CourseID)
	if r.Lines[i].OfferingID != f.csc201b.ID || !r.Lines[i].Locked {
		t.Errorf("%+v", r.Lines[i])
	}
	if err := r.Add(f.csc211, f.cat, now); err != nil {
		t.Errorf("no clash once CSC201 moved to G2: %v", err)
	}
}

func TestLockedLinesStay(t *testing.T) {
	f := newFixture()
	r := draft(f, 0, 30)
	if got := code(r.Remove(f.mat201.ID, f.cat, now)); got != "registration.line_locked" {
		t.Errorf("got %q", got)
	}
	_ = r.Add(f.csc221, f.cat, now)
	if err := r.Remove(f.csc221.ID, f.cat, now); err != nil {
		t.Errorf("an elective goes: %v", err)
	}
}

func TestSubmitCreditBoundaries(t *testing.T) {
	f := newFixture() // required: 12 credits; CSC221 adds 5
	for _, c := range []struct {
		min, max int
		want     string
	}{{13, 30, "registration.credits_out_of_range"}, {12, 30, ""}, {12, 12, ""}, {0, 11, "registration.credits_out_of_range"}} {
		r := draft(f, c.min, c.max)
		if got := code(r.Submit(f.cat, "REG-1", now)); got != c.want {
			t.Errorf("min %d max %d: got %q, want %q", c.min, c.max, got, c.want)
		}
	}
}

func TestSubmitRecheckesTheWholeSet(t *testing.T) {
	f := newFixture()
	r := draft(f, 0, 30)
	_ = r.Add(f.csc221, f.cat, now)
	// the timetable changed after the line was added: CSC221 now sits on MAT201's slot
	moved := f.cat.Offerings[f.csc221.ID]
	moved.Slots = []Slot{{3, 9 * 60, 11 * 60}}
	f.cat.Offerings[moved.ID] = moved
	if got := code(r.Submit(f.cat, "REG-1", now)); got != "registration.clash" {
		t.Errorf("got %q", got)
	}
	// and a withdrawn offering is refused
	delete(f.cat.Offerings, moved.ID)
	if got := code(r.Submit(f.cat, "REG-1", now)); got != "registration.offering_not_open" {
		t.Errorf("got %q", got)
	}
}

func TestSubmitOnce(t *testing.T) {
	f := newFixture()
	r := draft(f, 0, 30)
	if err := r.Submit(f.cat, "REG-1", now); err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusRegistered || r.Reference != "REG-1" || r.RegisteredAt == nil {
		t.Errorf("%+v", r)
	}
	if got := code(r.Submit(f.cat, "REG-2", now)); got != "registration.already_registered" {
		t.Errorf("got %q", got)
	}
	if got := code(r.Add(f.csc221, f.cat, now)); got != "registration.use_add_drop" {
		t.Errorf("got %q", got)
	}
}

func TestAddDrop(t *testing.T) {
	f := newFixture()
	registered := func() *Registration {
		r := draft(f, 12, 18)
		_ = r.Add(f.csc221, f.cat, now)
		if err := r.Submit(f.cat, "REG-1", now); err != nil {
			t.Fatal(err)
		}
		return r
	}
	t.Run("drop an elective", func(t *testing.T) {
		r := registered()
		ch, err := r.AddDrop(nil, []uuid.UUID{f.csc221.ID}, f.cat, now)
		if err != nil || len(ch.Dropped) != 1 || ch.CreditsAfter != 12 {
			t.Errorf("%+v %v", ch, err)
		}
	})
	t.Run("a required course can't go", func(t *testing.T) {
		r := registered()
		if _, err := r.AddDrop(nil, []uuid.UUID{f.mat201.ID}, f.cat, now); code(err) != "registration.line_locked" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("switch a required course's group", func(t *testing.T) {
		r := registered()
		ch, err := r.AddDrop([]uuid.UUID{f.csc201b.ID}, []uuid.UUID{f.csc201a.ID}, f.cat, now)
		if err != nil || len(ch.Added) != 1 || len(ch.Dropped) != 1 {
			t.Fatalf("%+v %v", ch, err)
		}
		if l := r.Lines[r.lineFor(f.csc201b.CourseID)]; !l.Locked || l.OfferingID != f.csc201b.ID {
			t.Errorf("%+v", l)
		}
	})
	t.Run("another group without dropping the first", func(t *testing.T) {
		r := registered()
		if _, err := r.AddDrop([]uuid.UUID{f.csc201b.ID}, nil, f.cat, now); code(err) != "registration.course_already_added" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("the resulting set must fit the credits", func(t *testing.T) {
		r := registered()
		r.Credits.Max = 17
		if _, err := r.AddDrop(nil, []uuid.UUID{f.csc221.ID}, f.cat, now); err != nil {
			t.Errorf("12 credits is in 12–17: %v", err)
		}
		r = registered()
		r.Credits.Min = 13
		if _, err := r.AddDrop(nil, []uuid.UUID{f.csc221.ID}, f.cat, now); code(err) != "registration.credits_out_of_range" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("a full group", func(t *testing.T) {
		r := registered()
		full := f.cat.Offerings[f.csc201b.ID]
		full.Capacity, full.SeatsTaken = ptr(1), 1
		cat := Catalogue{Offerings: map[uuid.UUID]Offering{}, Kinds: f.cat.Kinds}
		for k, v := range f.cat.Offerings {
			cat.Offerings[k] = v
		}
		cat.Offerings[full.ID] = full
		if _, err := r.AddDrop([]uuid.UUID{full.ID}, []uuid.UUID{f.csc201a.ID}, cat, now); code(err) != "registration.offering_full" {
			t.Errorf("got %v", err)
		}
	})
	t.Run("before submit", func(t *testing.T) {
		r := draft(f, 0, 30)
		if _, err := r.AddDrop(nil, nil, f.cat, now); !errors.Is(err, ErrNotRegistered) {
			t.Errorf("got %v", err)
		}
	})
}

func TestOfferingLifecycle(t *testing.T) {
	c := CourseInfo{ID: uuid.New(), DepartmentID: uuid.New(), Code: "CSC201", Credits: 6, Active: true}
	if _, err := NewOffering(uuid.New(), uuid.New(), CourseInfo{Active: false}, OfferingInput{Group: "G1"}, now); !errors.Is(err, ErrCourseNotActive) {
		t.Errorf("retired course: %v", err)
	}
	if _, err := NewOffering(uuid.New(), uuid.New(), c, OfferingInput{Group: "g 1"}, now); err == nil {
		t.Error("bad group code")
	}
	if _, err := NewOffering(uuid.New(), uuid.New(), c, OfferingInput{Group: "G1",
		Slots: []Slot{{1, 8 * 60, 10 * 60}, {1, 9 * 60, 11 * 60}}}, now); err == nil {
		t.Error("overlapping slots of one offering")
	}
	o, err := NewOffering(uuid.New(), uuid.New(), c, OfferingInput{Group: "G1", Capacity: ptr(40), Slots: []Slot{{1, 8 * 60, 10 * 60}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	hod, dean := uuid.New(), uuid.New()
	if got := code(o.Submit(hod, now)); got != "offering.no_lecturer" {
		t.Errorf("submit without a lecturer: %q", got)
	}
	if err := o.Edit(OfferingInput{Group: "G1", Capacity: ptr(40), Lecturers: []uuid.UUID{uuid.New()}, Slots: o.Slots}, now); err != nil {
		t.Fatal(err)
	}
	if err := o.Submit(hod, now); err != nil {
		t.Fatal(err)
	}
	if err := o.Edit(OfferingInput{Group: "G1"}, now); err == nil {
		t.Error("edited while with the Dean")
	}
	if err := o.Decide(false, dean, "", now); err == nil {
		t.Error("returned without a comment")
	}
	if err := o.Decide(false, dean, "Split into two groups", now); err != nil || o.Status != OfferingReturned {
		t.Fatalf("%v %s", err, o.Status)
	}
	_ = o.Submit(hod, now)
	if err := o.Decide(true, dean, "", now); err != nil || o.Status != OfferingApproved {
		t.Fatalf("%v %s", err, o.Status)
	}
	o.SeatsTaken = 35
	if err := o.Edit(OfferingInput{Group: "G1", Capacity: ptr(30), Lecturers: o.Lecturers, Slots: o.Slots}, now); code(err) != "offering.capacity_below_taken" {
		t.Errorf("capacity below taken: %v", err)
	}
	if err := o.Edit(OfferingInput{Group: "G1", Capacity: ptr(60), Lecturers: o.Lecturers, Slots: nil}, now); !errors.Is(err, ErrOfferingPublished) {
		t.Errorf("slots changed once approved: %v", err)
	}
	if err := o.Edit(OfferingInput{Group: "G1", Capacity: ptr(60), Lecturers: o.Lecturers, Slots: o.Slots}, now); err != nil {
		t.Errorf("capacity up once approved: %v", err)
	}
	if got := code(o.Withdraw(now)); got != "offering.has_students" {
		t.Errorf("withdraw with students: %q", got)
	}
	o.SeatsTaken = 0
	if err := o.Withdraw(now); err != nil || o.Status != OfferingWithdrawn {
		t.Errorf("%v", err)
	}
}

func TestPickSemesterAndPhases(t *testing.T) {
	d := func(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
	s1 := Semester{ID: uuid.New(), Number: 1, Registration: &Period{d(9, 1), d(9, 30)}, AddDrop: &Period{d(10, 1), d(10, 14)}}
	s2 := Semester{ID: uuid.New(), Number: 2, Registration: &Period{d(12, 1), d(12, 20)}}
	sems := []Semester{s2, s1}
	for _, c := range []struct {
		day   time.Time
		want  uuid.UUID
		phase Phase
	}{
		{d(8, 20), s1.ID, PhaseNotYet},
		{d(9, 15), s1.ID, PhaseRegistration},
		{d(10, 5), s1.ID, PhaseAddDrop},
		{d(11, 1), s2.ID, PhaseNotYet},
		{d(12, 10), s2.ID, PhaseRegistration},
		{d(12, 28), s2.ID, PhaseClosed},
	} {
		got, ok := PickSemester(sems, c.day)
		if !ok || got.ID != c.want || got.PhaseOn(c.day) != c.phase {
			t.Errorf("%s: got %v %s", c.day.Format(time.DateOnly), got.Number, got.PhaseOn(c.day))
		}
	}
	if _, ok := PickSemester([]Semester{{ID: uuid.New()}}, d(9, 1)); ok {
		t.Error("picked a semester with no registration window")
	}
}

func TestExceptionDecisions(t *testing.T) {
	today := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)
	e, err := NewException(uuid.New(), uuid.New(), uuid.New(), uuid.New(), ExceptionLate, "I was in hospital", nil, uuid.New(), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Decide(true, "", nil, today, uuid.New(), now); err == nil {
		t.Error("late approval without a last day")
	}
	yesterday := today.AddDate(0, 0, -1)
	if err := e.Decide(true, "", &yesterday, today, uuid.New(), now); err == nil {
		t.Error("last day in the past")
	}
	if err := e.Decide(true, "", &today, today, uuid.New(), now); err != nil || e.Status != ExceptionApproved {
		t.Fatalf("%v", err)
	}
	if !errors.Is(e.Decide(false, "no", nil, today, uuid.New(), now), ErrExceptionDecided) {
		t.Error("decided twice")
	}
	if _, err := NewException(uuid.New(), uuid.New(), uuid.New(), uuid.New(), ExceptionOverCredit, "Final year", nil, uuid.New(), now); err == nil {
		t.Error("over-credit without credits")
	}
	o, _ := NewException(uuid.New(), uuid.New(), uuid.New(), uuid.New(), ExceptionOverCredit, "Final year", ptr(40), uuid.New(), now)
	if err := o.Decide(false, "", nil, today, uuid.New(), now); err == nil {
		t.Error("refused without a note")
	}
}

func TestReference(t *testing.T) {
	if got := reference(Semester{YearCode: "2026/27", Number: 1}, 412); got != "REG-2026S1-000412" {
		t.Errorf("got %s", got)
	}
	if LevelYear(200) != 2 || CurriculumSemester(3) != 1 || CurriculumSemester(2) != 2 {
		t.Error("level or semester mapping")
	}
}
