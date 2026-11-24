package fee

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
	"unisys/internal/platform/money"
)

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

var (
	testYear = StructureYear{ID: uuid.New(), Code: "2027/28", StartsOn: ymd(2027, 9, 1), EndsOn: ymd(2028, 7, 31)}
	testProg = StructureProgramme{ID: uuid.New(), Code: "BSC-CSC", Levels: 3, Active: true}
	testNow  = ymd(2027, 6, 1)
)

func draft(t *testing.T) Structure {
	t.Helper()
	s, err := NewStructure(uuid.New(), testYear, testProg, 200, "regular", 1,
		[]StructureItem{{"medical", 50000}, {"tuition", 300000}},
		[]StructureInstalment{{BasisPoints: 3333, DueOn: ymd(2027, 10, 15), BlocksRegistration: true}, {BasisPoints: 6667, DueOn: ymd(2028, 1, 15)}},
		testNow, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}

func TestNewStructureRules(t *testing.T) {
	items := []StructureItem{{"tuition", 1}}
	cases := []struct {
		name     string
		prog     StructureProgramme
		level    int
		category string
		items    []StructureItem
		today    time.Time
		want     string
	}{
		{"level above the programme", testProg, 400, "regular", items, testNow, "request.invalid"},
		{"level not a hundred", testProg, 150, "regular", items, testNow, "request.invalid"},
		{"bad category", testProg, 100, "Regular!", items, testNow, "request.invalid"},
		{"unknown item", testProg, 100, "regular", []StructureItem{{"parking", 1}}, testNow, "request.invalid"},
		{"item twice", testProg, 100, "regular", []StructureItem{{"lab", 1}, {"lab", 2}}, testNow, "request.invalid"},
		{"negative amount", testProg, 100, "regular", []StructureItem{{"lab", -1}}, testNow, "request.invalid"},
		{"programme not active", StructureProgramme{Levels: 3}, 100, "regular", items, testNow, "fee.programme_not_active"},
		{"year over", testProg, 100, "regular", items, ymd(2028, 8, 1), "fee.year_closed"},
	}
	for _, c := range cases {
		_, err := NewStructure(uuid.New(), testYear, c.prog, c.level, c.category, 1, c.items, nil, c.today, testNow)
		if code(err) != c.want {
			t.Errorf("%s: got %v want %s", c.name, err, c.want)
		}
	}
}

func TestPublishChecks(t *testing.T) {
	by := uuid.New()
	for name, change := range map[string]func(*Structure){
		"total_positive":        func(s *Structure) { s.Items = []StructureItem{{"tuition", 0}} },
		"instalments_total_100": func(s *Structure) { s.Instalments[1].BasisPoints = 6666 },
		"due_dates_in_year":     func(s *Structure) { s.Instalments[1].DueOn = ymd(2028, 8, 1) },
		"due_dates_in_order":    func(s *Structure) { s.Instalments[1].DueOn = s.Instalments[0].DueOn },
	} {
		s := draft(t)
		change(&s)
		err := s.Publish(testYear, by, testNow, testNow)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Code != "fee.structure_incomplete" || e.Params["failed"].([]string)[0] != name {
			t.Errorf("%s: %v", name, err)
		}
		if s.Status != StructureDraft {
			t.Errorf("%s: published anyway", name)
		}
	}
	s := draft(t)
	if err := s.Publish(testYear, by, testNow, testNow); err != nil || s.Status != StructurePublished || s.Version != 2 {
		t.Fatalf("publish: %v %+v", err, s)
	}
	if _, err := s.SetContents(nil, nil, testNow); !errors.Is(err, ErrStructureImmutable) {
		t.Fatalf("published edit: %v", err)
	}
}

func TestSetContentsNoChangeKeepsVersion(t *testing.T) {
	s := draft(t)
	changed, err := s.SetContents(s.Items, s.Instalments, testNow)
	if err != nil || changed || s.Version != 1 {
		t.Fatalf("no change: %v %v %d", changed, err, s.Version)
	}
	changed, err = s.SetContents([]StructureItem{{"tuition", 1}}, s.Instalments, testNow)
	if err != nil || !changed || s.Version != 2 {
		t.Fatalf("change: %v %v %d", changed, err, s.Version)
	}
}

func TestSplitInstalmentsAddsUpToTheTotal(t *testing.T) {
	s := draft(t)
	var sum money.XAF
	parts := s.SplitInstalments()
	for _, p := range parts {
		sum += p.Amount
	}
	if sum != s.Total() || parts[0].Amount != 116655 || parts[1].Amount != 233345 {
		t.Fatalf("split: %+v", parts)
	}
}

func TestVersionsAndCopiesDontShareContents(t *testing.T) {
	s := draft(t)
	if _, err := s.NextVersion(uuid.New(), 2, testNow); !errors.Is(err, ErrStructureStatus) {
		t.Fatalf("version of a draft: %v", err)
	}
	if err := s.Publish(testYear, uuid.New(), testNow, testNow); err != nil {
		t.Fatal(err)
	}
	next, err := s.NextVersion(uuid.New(), 2, testNow)
	if err != nil || next.Status != StructureDraft || next.Number != 2 || next.PublishedAt != nil {
		t.Fatalf("next: %v %+v", err, next)
	}
	next.Items[0].Amount = 1
	if s.Items[0].Amount == 1 {
		t.Fatal("the new version changed the published one")
	}
	to := StructureYear{ID: uuid.New(), StartsOn: ymd(2028, 9, 1), EndsOn: ymd(2029, 7, 31)}
	c := s.CopyToYear(uuid.New(), testYear, to, testNow)
	if c.YearID != to.ID || c.Number != 1 || !c.Instalments[0].DueOn.Equal(ymd(2028, 10, 15)) || !s.Instalments[0].DueOn.Equal(ymd(2027, 10, 15)) {
		t.Fatalf("copy: %+v", c)
	}
}

func TestPhaseOn(t *testing.T) {
	s := draft(t)
	if p := s.PhaseOn(testYear, testNow); p != PhaseDraft {
		t.Fatal(p)
	}
	s.Status = StructurePublished
	for today, want := range map[time.Time]Phase{ymd(2027, 8, 31): PhaseApproved, ymd(2027, 9, 1): PhaseActive,
		ymd(2028, 7, 31): PhaseActive, ymd(2028, 8, 1): PhaseClosed} {
		if p := s.PhaseOn(testYear, today); p != want {
			t.Errorf("%s: %s want %s", today.Format(time.DateOnly), p, want)
		}
	}
}
