package nui

import "testing"

func TestParseClock(t *testing.T) {
	for in, want := range map[string][2]int{"3": {3, 0}, "03:00": {3, 0}, "15:04": {15, 4}, "0305": {3, 5}, "3.05": {3, 5}, "23：59": {23, 59}} {
		h, m, ok := parseClock(in)
		if !ok || h != want[0] || m != want[1] {
			t.Errorf("parseClock(%q) = %d, %d, %v", in, h, m, ok)
		}
	}
	for _, in := range []string{"", "24:00", "12:60", "ab", "3:5x"} {
		if _, _, ok := parseClock(in); ok {
			t.Errorf("parseClock(%q) ok", in)
		}
	}
}
