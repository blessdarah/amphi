package admin

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"unisys/internal/foundation/auditlog"
	"unisys/web"
)

func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"ValidFrom": "Valid from", "ScopeID": "Scope ID", "Role": "Role", "GrantedBy": "Granted by",
		"UnitNameEN": "Unit name EN", "IPAddress": "IP address",
	} {
		if got := words(in); got != want {
			t.Errorf("words(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCSVSafe(t *testing.T) {
	row := csvSafe([]string{"=SUM(A1)", "+1", "-2", "@x", "fine", ""})
	if row[0] != "'=SUM(A1)" || row[1] != "'+1" || row[2] != "'-2" || row[3] != "'@x" || row[4] != "fine" || row[5] != "" {
		t.Fatalf("%q", row)
	}
}

// A role entry whose UserID didn't change (an end date moved) still links to the person.
func TestRecordHrefUnchangedUser(t *testing.T) {
	user := "01a216cb-0588-7655-82ba-8606d3db6dc6"
	e := auditlog.Entry{EntityType: "role_assignment",
		Before: json.RawMessage(`{"UserID":"` + user + `","ValidTo":null}`),
		After:  json.RawMessage(`{"UserID":"` + user + `","ValidTo":"2027-01-31T00:00:00Z"}`)}
	if got := recordHref(e); got != "/admin/staff/"+user+"?tab=roles" {
		t.Fatalf("href %q", got)
	}
}

// References come from the random end of a UUIDv7, so entries made close together differ.
func TestAuditRef(t *testing.T) {
	a := uuid.MustParse("019a8000-0000-7000-8000-7c3dfebe0d1c")
	b := uuid.MustParse("019a8000-0000-7000-8000-000000000001")
	if auditRef(a) != "AUD-7C3DFEBE0D1C" || auditRef(a) == auditRef(b) {
		t.Fatalf("%s %s", auditRef(a), auditRef(b))
	}
}

// Pruned months are named as they are: consecutive ones as a range, a kept month never covered.
func TestMonthRuns(t *testing.T) {
	v := web.View{Locale: "en"}
	m := func(y, mo int) time.Time { return time.Date(y, time.Month(mo), 1, 0, 0, 0, 0, time.UTC) }
	got := monthRuns(v, []time.Time{m(2024, 9), m(2024, 3), m(2024, 4), m(2024, 5), m(2024, 6)})
	if got != "March 2024 – June 2024, September 2024" {
		t.Fatalf("%q", got)
	}
}
