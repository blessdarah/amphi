package admin

import "testing"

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
