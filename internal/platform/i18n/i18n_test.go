package i18n

import "testing"

func TestCataloguesHaveSameKeys(t *testing.T) {
	for _, loc := range Supported {
		var keys []string
		for k := range catalogues[loc] {
			keys = append(keys, k)
		}
		if miss := Missing(keys); len(miss) > 0 {
			t.Errorf("keys in %s missing elsewhere: %v", loc, miss)
		}
	}
}

func TestMatch(t *testing.T) {
	if got := Match("fr-CM,fr;q=0.9,en;q=0.8"); got != FR {
		t.Fatalf("got %q", got)
	}
	if got := Match("de"); got != "" {
		t.Fatalf("got %q", got)
	}
}
