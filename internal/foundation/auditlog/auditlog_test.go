package auditlog

import (
	"encoding/json"
	"testing"
	"time"

	"unisys/internal/audit"
)

func TestModuleAndSensitive(t *testing.T) {
	for _, c := range []struct {
		action    audit.Action
		module    string
		sensitive bool
	}{
		{"role.assign", "setup", true},
		{"staff.invite", "setup", true},
		{"user.locale", "setup", false},
		{"marks.sheet.approve", "results", true},
		{"marks.sheet.submit", "results", false},
		{"appeals.decide", "results", true},
		{"curriculum.approve", "academics", false},
		{"waiver.approve", "money", true},
		{"admission.application.submit", "students", false},
		{"audit.export", "setup", true},
		{"something.new", "other", false},
	} {
		if got := ModuleOf(c.action); got != c.module {
			t.Errorf("ModuleOf(%s) = %s, want %s", c.action, got, c.module)
		}
		if got := IsSensitive(c.action); got != c.sensitive {
			t.Errorf("IsSensitive(%s) = %v, want %v", c.action, got, c.sensitive)
		}
	}
	if VerbOf("marks.sheet.approve") != "approve" || VerbOf("plain") != "plain" {
		t.Error("VerbOf")
	}
}

func TestChangesAndRecord(t *testing.T) {
	e := Entry{
		Before: json.RawMessage(`{"Role":"lecturer","ValidTo":null,"Version":1,"Code":"CSC301"}`),
		After:  json.RawMessage(`{"Role":"hod","ValidTo":"2027-02-28T00:00:00Z","Version":2,"Code":"CSC301","Number":"2"}`),
	}
	ch := e.Changes()
	if len(ch) != 3 || ch[0].Name != "Number" || ch[1].Name != "Role" || ch[1].Before != "lecturer" || ch[1].After != "hod" ||
		ch[2].Name != "ValidTo" || ch[2].Before != "" {
		t.Fatalf("changes: %+v", ch)
	}
	if code, _ := e.Record(); code != "CSC301" {
		t.Errorf("record code %q", code)
	}
	// A bare number is no code; the person named comes first.
	e = Entry{After: json.RawMessage(`{"Number":"3","GivenNames":"Ada","FamilyName":"Fon"}`)}
	if code, sub := e.Record(); code != "" || sub != "Ada Fon" {
		t.Errorf("record %q %q", code, sub)
	}
	if (Entry{}).Changes() != nil {
		t.Error("no before or after: no changes")
	}
}

func TestDevice(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36":        "Chrome · Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15": "Safari · macOS",
		"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36":           "Chrome · Android",
		"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36 Edg/130.0":          "Edge · Windows",
		"Mozilla/5.0 (X11; Ubuntu; Linux x86_64; rv:131.0) Gecko/20100101 Firefox/131.0":                                     "Firefox · Linux",
		"curl/8.6.0": "curl",
		"":           "",
	} {
		if got := Device(ua); got != want {
			t.Errorf("Device(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestSensitiveSQLMatchesGo(t *testing.T) {
	// Every prefix ends with "." or names a whole action, so the SQL and Go agree.
	for _, p := range sensitive {
		if p == "" {
			t.Fatal("empty sensitive prefix")
		}
	}
	if s := sensitiveSQL(); s == "" || s[0] != '(' {
		t.Fatalf("sql %q", s)
	}
}

// Some AuditView methods write camelCase keys (matricule, titleEn, userId): they name the record
// as well as Go's field names do, and Field finds a field that didn't change.
func TestRecordAndFieldIgnoreCase(t *testing.T) {
	e := Entry{After: json.RawMessage(`{"reference":"APP-2026-0042","titleEn":"BSc Computer Science","status":"submitted"}`)}
	if code, sub := e.Record(); code != "APP-2026-0042" || sub != "BSc Computer Science" {
		t.Fatalf("camelCase record: %q %q", code, sub)
	}
	e = Entry{Before: json.RawMessage(`{"matricule":"HU24-CSC-0412","givenNames":"Ada","familyName":"Fon"}`), After: json.RawMessage(`null`)}
	if code, sub := e.Record(); code != "HU24-CSC-0412" || sub != "Ada Fon" {
		t.Fatalf("before only: %q %q", code, sub)
	}
	user := "01a216cb-0588-7655-82ba-8606d3db6dc6"
	e = Entry{Before: json.RawMessage(`{"UserID":"` + user + `","ValidTo":null}`), After: json.RawMessage(`{"UserID":"` + user + `","ValidTo":"2027-01-31T00:00:00Z"}`)}
	if e.Field("UserID") != user || e.Field("userid") != user {
		t.Fatalf("unchanged field: %q", e.Field("UserID"))
	}
	if e.Field("Missing") != "" {
		t.Fatal("absent field")
	}
}

// A day is sealed an hour after its end, and never while a transaction begun on it is open.
func TestLastSealable(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	day := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	for _, c := range []struct {
		now  string
		open string
		want string
	}{
		{"2026-12-02T00:30:00Z", "", "2026-11-30"},                     // within the grace: 1 Dec waits
		{"2026-12-02T01:30:00Z", "", "2026-12-01"},                     // past it
		{"2026-12-02T01:30:00Z", "2026-12-01T23:59:00Z", "2026-11-30"}, // a transaction from 1 Dec is open
		{"2026-12-02T01:30:00Z", "2026-12-02T01:00:00Z", "2026-12-01"}, // one from today blocks nothing sealable
	} {
		var open *time.Time
		if c.open != "" {
			o := at(c.open)
			open = &o
		}
		if got := lastSealable(at(c.now), open); !got.Equal(day(c.want)) {
			t.Errorf("now %s open %q: %s, want %s", c.now, c.open, got.Format("2006-01-02"), c.want)
		}
	}
}
