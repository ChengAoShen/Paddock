package relver

import "testing"

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"0.0.5", "0.0.6", -1, true},
		{"0.0.6", "0.0.5", 1, true},
		{"v0.0.6", "0.0.6", 0, true},
		{"0.0.10", "0.0.9", 1, true},
		{"0.1.0", "0.0.99", 1, true},
		{"1.0", "1.0.0", 0, true},
		{"0.0.6-beta.1", "0.0.6", -1, true},
		{"0.0.6", "0.0.6-beta.1", 1, true},
		{"0.0.6-beta.2", "0.0.6-beta.10", -1, true},
		{"0.0.6-alpha", "0.0.6-beta", -1, true},
		{"0.0.6-beta", "0.0.6-beta.1", -1, true},
		// development builds are never older or newer
		{"dev", "0.0.6", 0, false},
		{"0.0.6", "", 0, false},
		{"0.0.0", "0.0.6", 0, false},
		{"abc", "0.0.6", 0, false},
	} {
		got, ok := Compare(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("Compare(%q, %q) = %d, %v; want %d, %v", c.a, c.b, got, ok, c.want, c.ok)
		}
	}
	if Older("dev", "0.0.6") || Older("0.0.6", "dev") || !Older("0.0.5", "0.0.6") || Older("0.0.6", "0.0.6") {
		t.Fatal("Older")
	}
	if Shown("dev") != "development build" || Shown("") != "development build" || Shown("v0.0.6") != "0.0.6" {
		t.Fatal("Shown")
	}
}
