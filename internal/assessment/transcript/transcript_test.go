package transcript

import (
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNewRequest(t *testing.T) {
	cases := []struct {
		kind     Kind
		copies   int
		language string
		ok       bool
	}{
		{KindTranscript, 1, "en", true},
		{KindAttestation, 10, "fr", true},
		{"certificate", 1, "en", false},
		{KindTranscript, 0, "en", false},
		{KindTranscript, 11, "en", false},
		{KindTranscript, 1, "de", false},
	}
	for _, c := range cases {
		r, err := NewRequest(c.kind, c.copies, c.language, "  for MINESUP  ")
		if (err == nil) != c.ok {
			t.Errorf("%v %d %s: %v", c.kind, c.copies, c.language, err)
		}
		if err == nil && (r.Status != StatusRequested || r.Note != "for MINESUP" || r.Version != 1) {
			t.Errorf("request: %+v", r)
		}
	}
}

func TestReference(t *testing.T) {
	if got := Reference(KindTranscript, 2027, 418); got != "TR-2027-000418" {
		t.Error(got)
	}
	if got := Reference(KindAttestation, 2027, 7); got != "AT-2027-000007" {
		t.Error(got)
	}
}

func TestIssueAndCancel(t *testing.T) {
	by, now := uuid.New(), time.Now()
	r, _ := NewRequest(KindTranscript, 1, "en", "")
	if err := r.Cancel(" ", by, now); err == nil {
		t.Error("a cancellation needs a reason")
	}
	doc := uuid.New()
	if err := r.Issue(doc, by, now); err != nil || r.Status != StatusIssued || *r.DocumentID != doc || r.Version != 2 {
		t.Fatalf("%v %+v", err, r)
	}
	if err := r.Issue(doc, by, now); err == nil {
		t.Error("issued twice")
	}
	if err := r.Cancel("late", by, now); err == nil {
		t.Error("cancelled once issued")
	}
	c, _ := NewRequest(KindAttestation, 1, "fr", "")
	if err := c.Cancel("asked twice", by, now); err != nil || c.Status != StatusCancelled || c.CancelReason != "asked twice" {
		t.Errorf("%v %+v", err, c)
	}
}

func TestRevoke(t *testing.T) {
	d := Document{Status: DocValid}
	by, next, now := uuid.New(), uuid.New(), time.Now()
	if err := d.Revoke(by, "", &next, now); err == nil {
		t.Error("a revocation needs a reason")
	}
	if err := d.Revoke(by, "grade corrected", &next, now); err != nil || d.Status != DocRevoked || *d.ReplacedBy != next {
		t.Fatalf("%v %+v", err, d)
	}
	if err := d.Revoke(by, "again", nil, now); err != ErrRevoked {
		t.Errorf("revoked twice: %v", err)
	}
}

func TestCodes(t *testing.T) {
	shape := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`)
	seen := map[string]bool{}
	for range 200 {
		c, err := NewCode()
		if err != nil || !shape.MatchString(c) || seen[c] {
			t.Fatalf("%q %v", c, err)
		}
		seen[c] = true
	}
	if got := NormalCode("7k3q 92pd-x4mt"); got != "7K3Q-92PD-X4MT" {
		t.Error(got)
	}
	if got := NormalCode("7K3Q92PDX4MO"); got != "7K3Q-92PD-X4M0" {
		t.Errorf("O read as 0: %s", got)
	}
}

func TestCGPA(t *testing.T) {
	p := func(f float64) *float64 { return &f }
	round := func(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
	sems := []Semester{
		{Courses: []Course{{Code: "CSC301", Credits: 6, Point: p(1.5)}, {Code: "MAT311", Credits: 4, Point: p(3.0)}, {Code: "X", Credits: 2}}},
		{Courses: []Course{{Code: "CSC301", Credits: 6, Point: p(1.0)}}}, // a resit, worse
	}
	// best: (1.5×6 + 3×4) / 10 = 2.10; latest: (1×6 + 3×4) / 10 = 1.80. Ungraded courses don't count.
	if g := CGPA(sems, true, round); g == nil || *g != 2.10 {
		t.Errorf("best: %v", g)
	}
	if g := CGPA(sems, false, round); g == nil || *g != 1.80 {
		t.Errorf("latest: %v", g)
	}
	if g := CGPA(nil, true, round); g != nil {
		t.Error("nothing graded")
	}
}
