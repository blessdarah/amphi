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

func TestInitials(t *testing.T) {
	for in, want := range map[string]string{
		"Director of Academic Affairs": "DA", "Head of Department": "HD", "Dean": "DN", "Registrar": "RG",
		"Bursar": "BR", "Vice-Chancellor": "VC", "Emmanuel Fon": "EF", "Chef de département": "CD", "": "",
	} {
		if got := initialsOf(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
