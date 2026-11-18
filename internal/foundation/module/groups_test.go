package module

import (
	"slices"
	"testing"
)

func everything() []string {
	var out []string
	for _, m := range Catalogue {
		if !m.Core {
			out = append(out, m.Code)
		}
	}
	return out
}

func TestEveryGroupedModuleIsInTheCatalogueOnce(t *testing.T) {
	seen := map[string]string{}
	for _, g := range Groups {
		for _, m := range g.Modules {
			mod, ok := Lookup(m)
			if !ok || mod.Core {
				t.Errorf("group %s: %s is not a switchable catalogue module", g.ID, m)
			}
			if other, dup := seen[m]; dup {
				t.Errorf("%s is in %s and %s", m, other, g.ID)
			}
			seen[m] = g.ID
		}
	}
}

func TestPlanGroupsSwitchesOnInDependencyOrder(t *testing.T) {
	st := State{Licensed: everything()}
	plan, err := PlanGroups(st, []string{"students", "money"})
	if err != nil {
		t.Fatal(err)
	}
	var on []string
	for _, c := range plan {
		if !c.On {
			t.Fatalf("nothing to switch off: %v", plan)
		}
		on = append(on, c.Module)
	}
	// academics is required, so it comes on too; each module after what it needs.
	for _, want := range []string{"M06", "M07", "M13", "M15", "M16", "M17", "M18", "M19"} {
		if !slices.Contains(on, want) {
			t.Errorf("%s not switched on: %v", want, on)
		}
	}
	if slices.Index(on, "M06") > slices.Index(on, "M17") || slices.Index(on, "M15") > slices.Index(on, "M16") {
		t.Errorf("order: %v", on)
	}
	if slices.Contains(on, "M20") || slices.Contains(on, "M21") {
		t.Errorf("halls and ungrouped modules stay off: %v", on)
	}
}

func TestPlanGroupsSwitchesOffDependentsFirst(t *testing.T) {
	st := State{Licensed: everything()}
	plan, _ := PlanGroups(st, []string{"students", "money", "halls"})
	for _, c := range plan {
		st.Enabled = append(st.Enabled, c.Module)
	}
	st.Enabled = append(st.Enabled, "M21") // switched on by hand, in no group
	plan, err := PlanGroups(st, []string{"students"})
	if err != nil {
		t.Fatal(err)
	}
	var off []string
	for _, c := range plan {
		off = append(off, c.Module)
	}
	if !slices.Equal(off, []string{"M20", "M19", "M18", "M17"}) {
		t.Errorf("off: %v", off)
	}
	gs := GroupSettings(State{Licensed: st.Licensed, Enabled: slices.DeleteFunc(slices.Clone(st.Enabled), func(c string) bool {
		return slices.Contains(off, c)
	})})
	for _, g := range gs {
		if want := g.ID == "academics" || g.ID == "students"; g.On != want {
			t.Errorf("%s on=%v", g.ID, g.On)
		}
	}
}

func TestPlanGroupsRefusesAGroupWithoutWhatItNeeds(t *testing.T) {
	_, err := PlanGroups(State{Licensed: everything()}, []string{"money"})
	if err == nil || err.Error() != "module.group_needs" {
		t.Fatalf("got %v", err)
	}
	if _, err := PlanGroups(State{Licensed: everything()}, []string{"nope"}); err == nil || err.Error() != "module.group_not_found" {
		t.Fatalf("unknown group: %v", err)
	}
}

func TestGroupsFollowTheLicence(t *testing.T) {
	st := State{Licensed: []string{"M06", "M07", "M17"}}
	gs := GroupSettings(st)
	avail := map[string]bool{}
	for _, g := range gs {
		avail[g.ID] = g.Available
	}
	if !avail["academics"] || !avail["money"] || avail["halls"] || avail["students"] {
		t.Fatalf("available: %v", avail)
	}
	// Only the licensed modules of a group come on.
	plan, err := PlanGroups(State{Licensed: []string{"M05", "M06", "M07"}}, []string{"students"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range plan {
		if !slices.Contains([]string{"M05", "M06", "M07"}, c.Module) {
			t.Errorf("unlicensed %s planned", c.Module)
		}
	}
}
