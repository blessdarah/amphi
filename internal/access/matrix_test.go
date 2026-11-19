package access

import "testing"

// Every action in Policy shows somewhere in the matrix, so the Roles pages never hide a permission.
func TestMatrixCoversEveryPolicyAction(t *testing.T) {
	shown := map[Action]bool{}
	for _, a := range Matrix {
		for _, c := range a.Cells {
			for _, act := range c.Actions {
				shown[act] = true
			}
		}
	}
	for act := range Policy {
		if !shown[act] {
			t.Errorf("%s is in Policy but not in the matrix", act)
		}
	}
}

func TestCellGrantTakesTheWidestScope(t *testing.T) {
	courses := Matrix[2].Cells[VerbEdit]
	if s, ok := courses.Grant("registrar"); !ok || s != ScopeInstitution {
		t.Errorf("registrar: %v %v", s, ok)
	}
	if s, ok := courses.Grant("hod"); !ok || s != ScopeDepartment {
		t.Errorf("hod: %v %v", s, ok)
	}
	if _, ok := courses.Grant("bursar"); ok {
		t.Error("bursar edits courses")
	}
	if s, ok := Matrix[0].Cells[VerbView].Grant("cashier"); !ok || s != ScopeInstitution {
		t.Error("everyone reads the structure")
	}
	if Matrix[0].Cells[VerbPublish].Applies() {
		t.Error("publish doesn't apply to the structure")
	}
}

func TestDutiesPointAtMatrixAreas(t *testing.T) {
	areas := map[string]bool{}
	for _, a := range Matrix {
		areas[a.Key] = true
	}
	for _, d := range Duties {
		if !areas[d.Area] {
			t.Errorf("%s: unknown area %s", d.Key, d.Area)
		}
	}
}
