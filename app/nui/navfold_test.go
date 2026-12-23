package nui_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A row with members keeps whether it is open: opened by going to one of
// its members, it stays open after the person goes elsewhere.
func TestSidebarRowStaysOpen(t *testing.T) {
	a, _ := newApp(t, "/session/a-retry-adv")
	tt := ui.NewTester(a.View, 1440, 1000)
	settle(tt)
	advisor := func() bool {
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, "Advisor") {
				return true
			}
		}
		return false
	}
	if !advisor() {
		t.Fatalf("the team is not open with its member shown: %q", tt.Texts())
	}
	a.Router.Push("/settings")
	settle(tt)
	if !advisor() {
		t.Fatal("the team folded again once the person went elsewhere")
	}
}
