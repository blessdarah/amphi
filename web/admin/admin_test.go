package admin

import (
	"testing"

	"unisys/internal/foundation/campus"
)

func TestCampusCode(t *testing.T) {
	existing := []campus.Campus{{Code: "MAIN"}, {Code: "NDOP"}, {Code: "NDOP2"}}
	for name, want := range map[string]string{
		"Main campus":           "MAIN2",
		"Ndop annex":            "NDOP3",
		"Bamenda town campus":   "BAMENDA",
		"  bambili  ":           "BAMBILI",
		"Université de Yaoundé": "UNIVERSI",
		"2nd site":              "ND",
		"é":                     "CAMPUS",
	} {
		if got := campusCode(name, existing); got != want {
			t.Errorf("%q: %s, want %s", name, got, want)
		}
	}
}
