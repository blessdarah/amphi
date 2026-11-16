package money

import "testing"

func TestString(t *testing.T) {
	for in, want := range map[XAF]string{0: "0 XAF", 150000: "150 000 XAF", -1500: "-1 500 XAF"} {
		if got := in.String(); got != want {
			t.Errorf("%d: got %q want %q", in, got, want)
		}
	}
}
