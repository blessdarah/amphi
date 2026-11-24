package hold

import "testing"

func TestCleared(t *testing.T) {
	for _, c := range []struct {
		ref     string
		overdue []int
		want    bool
	}{{"inv:1", nil, true}, {"inv:1", []int{1}, false}, {"inv:1", []int{2}, true}, {"inv", nil, false}, {"inv:x", nil, false}} {
		if got := cleared(c.ref, c.overdue); got != c.want {
			t.Errorf("%s %v: %v", c.ref, c.overdue, got)
		}
	}
}
