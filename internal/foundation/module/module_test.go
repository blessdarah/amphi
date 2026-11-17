package module

import (
	"errors"
	"slices"
	"testing"

	"unisys/internal/platform/apperr"
)

func code(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return ""
}

func TestCatalogue(t *testing.T) {
	if len(Catalogue) != 30 {
		t.Fatalf("%d modules", len(Catalogue))
	}
	for i, m := range Catalogue {
		for _, n := range m.Needs {
			j := slices.IndexFunc(Catalogue, func(x Module) bool { return x.Code == n })
			if j < 0 || j >= i { // a module only needs ones listed before it: no cycles
				t.Errorf("%s needs %s", m.Code, n)
			}
		}
		if m.Core && len(m.Needs) > 0 {
			t.Errorf("core %s has needs", m.Code)
		}
	}
}

func TestSettingsCoreAlwaysOn(t *testing.T) {
	all := Settings(State{Licensed: []string{"M06", "M17"}, Enabled: []string{"M06"}})
	on := map[string]bool{}
	for _, s := range all {
		on[s.Code] = s.On()
	}
	if !on["M01"] || !on["M30"] || !on["M06"] || on["M17"] || on["M05"] {
		t.Fatalf("%v", on)
	}
}

func TestSwitchRules(t *testing.T) {
	st := State{Licensed: []string{"M06", "M17", "M18"}, Enabled: []string{"M06", "M17", "M18"}}
	for _, c := range []struct {
		name string
		code string
		on   bool
		want string // error code, "" for ok, "-" for no change
	}{
		{"unknown", "M99", true, "module.not_found"},
		{"core off", "M04", false, "module.core"},
		{"core on", "M04", true, "-"},
		{"already on", "M17", true, "-"},
		{"needed by M18", "M17", false, "module.needed_by"},
		{"leaf off", "M18", false, ""},
		{"not licensed", "M05", true, "module.not_licensed"},
	} {
		changed, err := Switch(Settings(st), c.code, c.on)
		got := code(err)
		if err == nil && !changed {
			got = "-"
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	off := State{Licensed: []string{"M06", "M17", "M18"}, Enabled: []string{"M06"}}
	if _, err := Switch(Settings(off), "M18", true); code(err) != "module.needs" {
		t.Errorf("M18 without M17: %v", err)
	}
	if changed, err := Switch(Settings(off), "M17", true); err != nil || !changed {
		t.Errorf("M17 with M06: %v %v", changed, err)
	}
}
