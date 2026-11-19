package main

import "testing"

// The committed service indexes must match the code. Fix with `make gen-index`.
func TestServiceIndexIsCurrent(t *testing.T) {
	stale, err := Generate("../..", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range stale {
		t.Errorf("%s: the service index is out of date: run `make gen-index` and commit the result", f)
	}
}
