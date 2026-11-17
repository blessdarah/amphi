// Package matricule parses an institution's matricule format and builds matricules from it
// (PRD Wave 0 M01 A, US-M01-02, BR-FND-007; LLD M06 §1). It is pure: the format is checked
// once, when the registrar saves it, and M06 generates matricules from the parsed Format.
//
// A format is literal characters and tokens:
//
//	{YY}     two-digit year of entry        26
//	{YYYY}   four-digit year of entry       2026
//	{FAC}    faculty or school code         SC
//	{PROG}   programme code                 BSC-CSC
//	{SEQ:n}  sequence, zero-padded to n     0412 for {SEQ:4}
//
// e.g. {YY}{FAC}{SEQ:4} → 26SC0412, UBa{YY}-{FAC}-{SEQ:5} → UBA26-SC-00412.
package matricule

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Limits on a format.
const (
	MaxFormatLength = 40
	MinSeqWidth     = 3
	MaxSeqWidth     = 8
)

// Problem codes, returned in Error.Rule (and as params.rule by the institution package).
const (
	ProblemEmpty          = "empty"
	ProblemTooLong        = "too_long"
	ProblemUnknownToken   = "unknown_token" // {FOO}, or an unclosed {
	ProblemBadLiteral     = "bad_literal"   // a character outside A–Z, 0–9, - / .
	ProblemSeqWidth       = "seq_width"     // {SEQ:n} with n outside 3–8
	ProblemSeqMissing     = "seq_missing"   // exactly one {SEQ:n} is needed
	ProblemSeqRepeated    = "seq_repeated"
	ProblemYearMissing    = "year_missing" // exactly one of {YY} or {YYYY}
	ProblemYearRepeated   = "year_repeated"
	ProblemFacultyMissing = "faculty_missing" // sequences are kept per year and faculty
	ProblemSeqOverflow    = "seq_overflow"    // Build: the number doesn't fit in n digits
)

// Error says what is wrong with a format, or why a matricule can't be built.
type Error struct {
	Rule  string
	Token string // the offending token or character, when there is one
}

func (e *Error) Error() string {
	if e.Token != "" {
		return fmt.Sprintf("matricule format: %s (%s)", e.Rule, e.Token)
	}
	return "matricule format: " + e.Rule
}

type kind int

const (
	literal kind = iota
	year2
	year4
	faculty
	programme
	seq
)

type part struct {
	kind  kind
	text  string // literal text
	width int    // seq width
}

// Format is a parsed, valid matricule format.
type Format struct {
	source string
	parts  []part
}

// String is the format as saved, e.g. "{YY}{FAC}{SEQ:4}".
func (f Format) String() string { return f.source }

// SeqWidth is the number of digits of the sequence.
func (f Format) SeqWidth() int {
	for _, p := range f.parts {
		if p.kind == seq {
			return p.width
		}
	}
	return 0
}

var (
	tokenPattern   = regexp.MustCompile(`^\{(YY|YYYY|FAC|PROG|SEQ:([0-9]+))\}`)
	literalPattern = regexp.MustCompile(`^[A-Z0-9/.\-]`)
)

// Normalise trims the format and upper-cases it, so "{yy}{fac}{seq:4}" is accepted.
func Normalise(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// Parse checks a format (after Normalise). Every matricule built from it must be unique,
// and M06 keeps one sequence per year of entry and faculty (matricule_sequences), so a
// format needs exactly one year token, the faculty code and exactly one sequence.
func Parse(s string) (Format, error) {
	s = Normalise(s)
	if s == "" {
		return Format{}, &Error{Rule: ProblemEmpty}
	}
	if len(s) > MaxFormatLength {
		return Format{}, &Error{Rule: ProblemTooLong}
	}
	f := Format{source: s}
	years, seqs, facs := 0, 0, 0
	for rest := s; rest != ""; {
		if rest[0] == '{' {
			m := tokenPattern.FindStringSubmatch(rest)
			if m == nil {
				end := strings.IndexByte(rest, '}')
				if end < 0 {
					end = len(rest) - 1
				}
				return Format{}, &Error{Rule: ProblemUnknownToken, Token: rest[:end+1]}
			}
			switch m[1] {
			case "YY":
				f.parts, years = append(f.parts, part{kind: year2}), years+1
			case "YYYY":
				f.parts, years = append(f.parts, part{kind: year4}), years+1
			case "FAC":
				f.parts, facs = append(f.parts, part{kind: faculty}), facs+1
			case "PROG":
				f.parts = append(f.parts, part{kind: programme})
			default: // SEQ:n
				n, err := strconv.Atoi(m[2])
				if err != nil || n < MinSeqWidth || n > MaxSeqWidth {
					return Format{}, &Error{Rule: ProblemSeqWidth, Token: m[0]}
				}
				f.parts, seqs = append(f.parts, part{kind: seq, width: n}), seqs+1
			}
			rest = rest[len(m[0]):]
			continue
		}
		if !literalPattern.MatchString(rest) {
			return Format{}, &Error{Rule: ProblemBadLiteral, Token: rest[:1]}
		}
		if n := len(f.parts); n > 0 && f.parts[n-1].kind == literal {
			f.parts[n-1].text += rest[:1]
		} else {
			f.parts = append(f.parts, part{kind: literal, text: rest[:1]})
		}
		rest = rest[1:]
	}
	switch {
	case seqs == 0:
		return Format{}, &Error{Rule: ProblemSeqMissing}
	case seqs > 1:
		return Format{}, &Error{Rule: ProblemSeqRepeated}
	case years == 0:
		return Format{}, &Error{Rule: ProblemYearMissing}
	case years > 1:
		return Format{}, &Error{Rule: ProblemYearRepeated}
	case facs == 0:
		return Format{}, &Error{Rule: ProblemFacultyMissing}
	}
	return f, nil
}

// Values are what one matricule is built from.
type Values struct {
	Year      int    // year of entry, e.g. 2026
	Faculty   string // faculty or school code, e.g. SC
	Programme string // programme code, e.g. BSC-CSC
	Seq       int64  // 1, 2, 3, … per year and faculty
}

// Build makes a matricule. It fails only when the sequence no longer fits its width
// (e.g. 10000 in {SEQ:4}): matricules never grow silently, since that could repeat one.
func (f Format) Build(v Values) (string, error) {
	var b strings.Builder
	for _, p := range f.parts {
		switch p.kind {
		case literal:
			b.WriteString(p.text)
		case year2:
			fmt.Fprintf(&b, "%02d", v.Year%100)
		case year4:
			fmt.Fprintf(&b, "%04d", v.Year)
		case faculty:
			b.WriteString(strings.ToUpper(v.Faculty))
		case programme:
			b.WriteString(strings.ToUpper(v.Programme))
		case seq:
			s := strconv.FormatInt(v.Seq, 10)
			if v.Seq < 0 || len(s) > p.width {
				return "", &Error{Rule: ProblemSeqOverflow, Token: s}
			}
			b.WriteString(strings.Repeat("0", p.width-len(s)) + s)
		}
	}
	return b.String(), nil
}
