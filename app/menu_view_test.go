package main

import (
	"testing"

	"paddock/app/nui"
)

// The View menu's ⌥⌘ digits are the ones the pages had before the
// sidebar's groups (U2 review): each page one digit, every sidebar entry
// listed.
func TestViewMenuDigits(t *testing.T) {
	want := map[string]int{"/home": 1, "/board": 2, "/sessions": 3, "/plan": 4, "/deliverables": 5,
		"/quotas": 6, "/library": 7, "/routing": 8, "/devices": 9, "/agents": 0, "/reports": -1}
	digits := map[int]string{}
	for _, v := range viewPages {
		if prev, ok := digits[v.n]; ok && v.n >= 0 {
			t.Errorf("⌥⌘%d is both %s and %s", v.n, prev, v.path)
		}
		digits[v.n] = v.path
		if w, ok := want[v.path]; !ok || w != v.n {
			t.Errorf("%s on ⌥⌘%d, want ⌥⌘%d", v.path, v.n, w)
		}
	}
	d := nui.DefaultNav()
	for _, id := range append(d.Work, d.Res...) {
		path := "/" + id
		if id == "schedule" {
			path = "/plan"
		}
		if _, ok := want[path]; !ok {
			t.Errorf("sidebar entry %s has no View menu item", id)
		}
	}
	if len(viewPages) != len(want) {
		t.Errorf("%d View pages, want %d", len(viewPages), len(want))
	}
}
