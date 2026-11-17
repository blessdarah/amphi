package matricule

import (
	"errors"
	"testing"
)

func TestParseAndBuild(t *testing.T) {
	v := Values{Year: 2026, Faculty: "sc", Programme: "BSC-CSC", Seq: 412}
	cases := map[string]string{
		"{YY}{FAC}{SEQ:4}":            "26SC0412",
		" {yy}{fac}{seq:4} ":          "26SC0412", // normalised
		"UBA{YY}-{FAC}-{SEQ:5}":       "UBA26-SC-00412",
		"{YYYY}/{FAC}/{PROG}/{SEQ:3}": "2026/SC/BSC-CSC/412",
		"{FAC}.{YY}.{SEQ:8}":          "SC.26.00000412",
	}
	for in, want := range cases {
		f, err := Parse(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		got, err := f.Build(v)
		if err != nil || got != want {
			t.Fatalf("%q: got %q %v, want %q", in, got, err, want)
		}
	}
	if f, _ := Parse("{yy}{fac}{seq:4}"); f.String() != "{YY}{FAC}{SEQ:4}" || f.SeqWidth() != 4 {
		t.Fatalf("String/SeqWidth: %q %d", f.String(), f.SeqWidth())
	}
}

func TestParseRefuses(t *testing.T) {
	cases := map[string]string{
		"":    ProblemEmpty,
		"   ": ProblemEmpty,
		"{YY}{FAC}{SEQ:4}" + "ABCDEFGHIJKLMNOPQRSTUVWXYZ": ProblemTooLong,
		"{YY}{FAC}{SEQ:4}{X}":                             ProblemUnknownToken,
		"{YY}{FAC}{SEQ:4":                                 ProblemUnknownToken,
		"{YY}{FAC}{SEQ}":                                  ProblemUnknownToken,
		"{YY} {FAC}{SEQ:4}":                               ProblemBadLiteral,
		"{YY}_{FAC}{SEQ:4}":                               ProblemBadLiteral,
		"{YY}{FAC}{SEQ:2}":                                ProblemSeqWidth,
		"{YY}{FAC}{SEQ:9}":                                ProblemSeqWidth,
		"{YY}{FAC}":                                       ProblemSeqMissing,
		"{YY}{FAC}{SEQ:4}{SEQ:4}":                         ProblemSeqRepeated,
		"{FAC}{SEQ:4}":                                    ProblemYearMissing,
		"{YY}{YYYY}{FAC}{SEQ:4}":                          ProblemYearRepeated,
		"{YY}{PROG}{SEQ:4}":                               ProblemFacultyMissing,
	}
	for in, rule := range cases {
		_, err := Parse(in)
		var e *Error
		if !errors.As(err, &e) || e.Rule != rule {
			t.Errorf("%q: got %v, want %s", in, err, rule)
		}
	}
}

func TestBuildOverflow(t *testing.T) {
	f, _ := Parse("{YY}{FAC}{SEQ:4}")
	if got, err := f.Build(Values{Year: 2026, Faculty: "SC", Seq: 9999}); err != nil || got != "26SC9999" {
		t.Fatalf("last fitting: %q %v", got, err)
	}
	for _, n := range []int64{10000, -1} {
		var e *Error
		if _, err := f.Build(Values{Year: 2026, Faculty: "SC", Seq: n}); !errors.As(err, &e) || e.Rule != ProblemSeqOverflow {
			t.Fatalf("%d: %v", n, err)
		}
	}
}
