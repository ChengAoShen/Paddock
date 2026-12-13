package main

import (
	"testing"

	"paddock/app/shellicons"
)

// The phone has five tabs (SPEC §9): Overview · Board · Conversations ·
// Plan · Me, each with its icon and its Chinese name.
func TestPhoneTabs(t *testing.T) {
	want := []string{"/home", "/board", "/sessions", "/plan", "/me"}
	if len(phoneTabs) != len(want) {
		t.Fatalf("%d tabs, want %d", len(phoneTabs), len(want))
	}
	for i, tab := range phoneTabs {
		if tab.route != want[i] {
			t.Errorf("tab %d is %s, want %s", i, tab.route, want[i])
		}
		if shellicons.Glyph(tab.symbol) == nil {
			t.Errorf("tab %s has no icon for %q", tab.title, tab.symbol)
		}
		if tabTitles[tab.title] == "" {
			t.Errorf("tab %s has no Chinese name", tab.title)
		}
	}
	if phoneTabs[tabMe].route != "/me" || phoneTabs[tabBoard].route != "/board" || phoneTabs[tabConversations].route != "/sessions" {
		t.Error("the tab constants point at the wrong tabs")
	}
}
