package marks

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/platform/apperr"
)

func tp(t Tenths) *Tenths { return &t }

func TestParseTenths(t *testing.T) {
	for in, want := range map[string]Tenths{"7.5": 75, "7,5": 75, "8": 80, "0": 0, " 10.0 ": 100} {
		if got, ok := ParseTenths(in); !ok || got != want {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "7.55", "abc", "-1", "7.", ".5", "12/01/2026"} {
		if _, ok := ParseTenths(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	if Tenths(75).String() != "7.5" || Tenths(80).String() != "8" {
		t.Error("String")
	}
}

// A CSC 301 sheet like Paper P5-19: CA /30 (Test /10, TP /10, Project /10), exam /70.
func sheet() Sheet {
	now := time.Now()
	s := Sheet{ID: uuid.New(), CAWeight: 30, ExamWeight: 70, Status: StatusDraft, Version: 1}
	if err := s.SetItems([]Item{{Code: "test", Name: "Test", Max: 100}, {Code: "TP", Name: "TP", Max: 100}, {Code: "PROJ", Name: "Project", Max: 100}}, now); err != nil {
		panic(err)
	}
	return s
}

func TestEnterAndTotals(t *testing.T) {
	s := sheet()
	lect, a, b, c := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	reg := map[uuid.UUID]bool{a: true, b: true, c: true}
	now := time.Now()
	err := s.Enter([]Entry{
		{StudentID: a, Item: "test", Score: tp(75)}, {StudentID: a, Item: "TP", Score: tp(70)}, {StudentID: a, Item: "PROJ", Score: tp(65)},
		{StudentID: a, Item: Exam, Score: tp(415)},
		{StudentID: b, Item: "TEST", Score: tp(50)}, {StudentID: b, Item: "TP", Flag: FlagAbsent}, {StudentID: b, Item: "PROJ", Score: tp(60)},
		{StudentID: b, Item: Exam, Flag: FlagExcused},
		{StudentID: c, Item: "TEST", Score: tp(90)},
	}, reg, lect, now)
	if err != nil {
		t.Fatal(err)
	}
	rows := s.Rows([]Student{{ID: a}, {ID: b}, {ID: c}})
	if r := rows[0]; r.CA == nil || *r.CA != 210 || r.Total == nil || *r.Total != 625 { // 21.0 + 41.5 = 62.5
		t.Fatalf("a: %+v", r)
	}
	if r := rows[1]; !r.Excused || r.Total != nil || r.Missing != 0 {
		t.Fatalf("b (exam excused): %+v", r)
	}
	if r := rows[2]; r.Missing != 3 || r.Total != nil {
		t.Fatalf("c (3 blank): %+v", r)
	}
	if !s.Entered(lect) {
		t.Fatal("entrant not recorded")
	}
	// Out of range, not registered, unknown item: the whole batch is refused.
	for name, e := range map[string]Entry{
		"over the max":   {StudentID: a, Item: "TP", Score: tp(140)},
		"not registered": {StudentID: uuid.New(), Item: "TP", Score: tp(10)},
		"no such item":   {StudentID: a, Item: "QUIZ", Score: tp(10)},
		"exam over 70":   {StudentID: a, Item: Exam, Score: tp(701)},
	} {
		if err := s.Enter([]Entry{{StudentID: c, Item: "TP", Score: tp(10)}, e}, reg, lect, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Clearing a cell makes it blank again.
	_ = s.Enter([]Entry{{StudentID: c, Item: "TEST"}}, reg, lect, now)
	if r := s.Rows([]Student{{ID: c}})[0]; r.Missing != 4 {
		t.Fatalf("cleared: %+v", r)
	}
	// Removing an item takes its marks with it.
	_ = s.SetItems([]Item{{Code: "TEST", Name: "Test", Max: 300}}, now)
	if r := s.Rows([]Student{{ID: a}})[0]; r.CA == nil || *r.CA != 75 {
		t.Fatalf("after removing TP and PROJ: %+v", r)
	}
}

func TestProblemsAndChain(t *testing.T) {
	s := sheet()
	lect, hod, dean, a := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now()
	reg := map[uuid.UUID]bool{a: true}
	_ = s.SetItems([]Item{{Code: "TEST", Name: "Test", Max: 100}}, now) // 10 of 30
	_ = s.Enter([]Entry{{StudentID: a, Item: "TEST", Score: tp(80)}}, reg, lect, now)
	ps := s.Problems(s.Rows([]Student{{ID: a}}))
	if len(ps) != 2 || ps[0].Code != "ca_items_total" || ps[1].Code != "missing_marks" {
		t.Fatalf("problems: %+v", ps)
	}
	if _, err := s.Submit(lect, ps, false, now); apperr.As(err).Code != "marks.checks_failed" {
		t.Fatalf("submitted with problems: %v", err)
	}
	_ = s.SetItems([]Item{{Code: "TEST", Name: "Test", Max: 300}}, now)
	_ = s.Enter([]Entry{{StudentID: a, Item: "TEST", Score: tp(240)}, {StudentID: a, Item: Exam, Score: tp(500)}}, reg, lect, now)
	if ps := s.Problems(s.Rows([]Student{{ID: a}})); len(ps) != 0 {
		t.Fatalf("still: %+v", ps)
	}
	if _, err := s.Submit(lect, nil, false, now); err != nil || s.Status != StatusAtHOD {
		t.Fatalf("submit: %v %s", err, s.Status)
	}
	if err := s.Enter([]Entry{{StudentID: a, Item: "TEST", Score: tp(10)}}, reg, lect, now); err != ErrLocked {
		t.Fatalf("edited after submit: %v", err)
	}
	if _, err := s.Approve(lect, "", now); err != ErrOwnMarks {
		t.Fatalf("lecturer approved own marks: %v", err)
	}
	if _, err := s.Return(hod, " ", now); err == nil {
		t.Fatal("returned without a comment")
	}
	if d, err := s.Return(hod, "Check script 12", now); err != nil || s.Status != StatusDraft || d.Stage != StageHOD || s.ReturnComment != "Check script 12" {
		t.Fatalf("return: %v %+v", err, s)
	}
	_, _ = s.Submit(lect, nil, false, now)
	if _, err := s.Approve(hod, "", now); err != nil || s.Status != StatusAtDean {
		t.Fatalf("HOD: %v %s", err, s.Status)
	}
	if _, err := s.Approve(dean, "", now); err != nil || s.Status != StatusApproved || s.ApprovedAt == nil {
		t.Fatalf("Dean: %v %s", err, s.Status)
	}
	if _, err := s.Return(dean, "late", now); err == nil {
		t.Fatal("returned after approval")
	}

	// The HOD who taught the group: straight to the Dean, and they can't approve it.
	s2 := sheet()
	_ = s2.SetItems([]Item{{Code: "TEST", Name: "Test", Max: 300}}, now)
	_ = s2.Enter([]Entry{{StudentID: a, Item: "TEST", Score: tp(240)}, {StudentID: a, Item: Exam, Score: tp(500)}}, reg, hod, now)
	ds, err := s2.Submit(hod, nil, true, now)
	if err != nil || s2.Status != StatusAtDean || len(ds) != 2 || ds[1].Outcome != OutcomeRouted {
		t.Fatalf("routed: %v %s %+v", err, s2.Status, ds)
	}
	if _, err := s2.Approve(hod, "", now); err != ErrOwnMarks {
		t.Fatalf("HOD approved own marks: %v", err)
	}
}
