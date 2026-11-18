package module

import (
	"slices"

	"unisys/internal/platform/apperr"
)

// A Group is one card of the set-up wizard's Modules step (A-01, Paper P0-01 · 5): a few
// catalogue modules switched on and off together, in words a first administrator knows.
// Modules in no group (library, research, facilities, helpdesk, communications) are left as
// they are; they are switched one by one under Settings → Modules.
type Group struct {
	ID       string
	Modules  []string // in catalogue order
	Needs    []string // groups that must be on first
	Required bool     // always on: everything builds on it
}

// Groups, in the order the wizard shows them.
var Groups = []Group{
	{ID: "academics", Required: true, Modules: []string{"M06", "M07", "M09", "M10", "M11", "M13", "M14", "M15"}},
	{ID: "students", Needs: []string{"academics"}, Modules: []string{"M05", "M08", "M16", "M22", "M23"}},
	{ID: "money", Needs: []string{"students"}, Modules: []string{"M17", "M18", "M19"}},
	{ID: "halls", Needs: []string{"students", "money"}, Modules: []string{"M20"}},
	{ID: "staff", Modules: []string{"M12", "M24"}},
	{ID: "reports", Modules: []string{"M29"}},
}

// GroupSetting is a group as one school has it.
type GroupSetting struct {
	Group
	Available bool // at least one of its modules is licensed
	On        bool // at least one of its licensed modules is switched on (a required group: always)
}

// GroupSettings is a school's view of the groups.
func GroupSettings(st State) []GroupSetting {
	all := Settings(st)
	out := make([]GroupSetting, 0, len(Groups))
	for _, g := range Groups {
		gs := GroupSetting{Group: g}
		for _, s := range all {
			if slices.Contains(g.Modules, s.Code) && s.Licensed {
				gs.Available = true
				gs.On = gs.On || s.Enabled
			}
		}
		gs.On = gs.Available && (gs.On || g.Required)
		out = append(out, gs)
	}
	return out
}

// ErrGroupNeeds: a group was switched on without a group it needs.
func errGroupNeeds(group string, missing []string) error {
	return &apperr.Error{Code: "module.group_needs", Status: 409, Params: map[string]any{"group": group, "needs": missing}}
}

// PlanGroups works out the module switches that give exactly the groups in on (required groups
// are on whatever is asked; groups with nothing licensed are skipped). Switches off come first,
// dependents before what they need, then switches on in catalogue order, which puts every
// module after the ones it needs. Each step is checked with Switch against the state so far.
func PlanGroups(st State, on []string) ([]Change, error) {
	want := map[string]bool{}
	for _, g := range GroupSettings(st) {
		want[g.ID] = g.Available && (g.Required || slices.Contains(on, g.ID))
	}
	for _, id := range on {
		if !slices.ContainsFunc(Groups, func(g Group) bool { return g.ID == id }) {
			return nil, &apperr.Error{Code: "module.group_not_found", Status: 404, Params: map[string]any{"group": id}}
		}
	}
	for _, g := range Groups {
		if !want[g.ID] {
			continue
		}
		var missing []string
		for _, n := range g.Needs {
			if !want[n] {
				missing = append(missing, n)
			}
		}
		if len(missing) > 0 {
			return nil, errGroupNeeds(g.ID, missing)
		}
	}

	target := map[string]bool{} // module → on, for grouped modules only
	for _, g := range Groups {
		for _, m := range g.Modules {
			target[m] = want[g.ID] && slices.Contains(st.Licensed, m)
		}
	}
	cur := State{Licensed: st.Licensed, Enabled: slices.Clone(st.Enabled), Version: st.Version}
	var plan []Change
	apply := func(code string, on bool) error {
		changed, err := Switch(Settings(cur), code, on)
		if err != nil || !changed {
			return err
		}
		plan = append(plan, Change{Module: code, On: on})
		if on {
			cur.Enabled = append(cur.Enabled, code)
		} else {
			cur.Enabled = slices.DeleteFunc(cur.Enabled, func(c string) bool { return c == code })
		}
		return nil
	}
	for i := len(Catalogue) - 1; i >= 0; i-- { // off: dependents first
		if on, grouped := target[Catalogue[i].Code]; grouped && !on {
			if err := apply(Catalogue[i].Code, false); err != nil {
				return nil, err
			}
		}
	}
	for _, m := range Catalogue {
		if on, grouped := target[m.Code]; grouped && on {
			if err := apply(m.Code, true); err != nil {
				return nil, err
			}
		}
	}
	return plan, nil
}

// Change is one module switch of a plan.
type Change struct {
	Module string
	On     bool
}
