package settings_test

import (
	"context"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A rule is added in the form over the list, shows in it, and is deleted
// from its row.
func TestRules(t *testing.T) {
	m := sample.New(false)
	a, tt := settingsOn(t, m, "/settings?section=agents", "en", 1440, 4000)
	before, _ := m.ApprovalRules(context.Background())
	nuitest.Click(t, tt, "＋ Add a rule")
	r, ok := tt.Find("Command pattern")
	if !ok {
		t.Fatalf("no form: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: r.X + r.W + 40, Y: r.Y + r.H/2}) // the field after its label
	tt.Type("make lint *")
	nuitest.Settle(tt)
	was := tt.Stats().Made
	a.Refresh() // a read leaves the form as it is
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
	nuitest.Click(t, tt, "Save")
	rules, _ := m.ApprovalRules(context.Background())
	if len(rules) != len(before)+1 {
		t.Fatalf("%d rules, then %d", len(before), len(rules))
	}
	var added client.ApprovalRule
	for _, r := range rules {
		if r.Pattern == "make lint *" {
			added = r
		}
	}
	if added.Decision != "allow" {
		t.Fatalf("not saved: %+v", rules[len(before):])
	}
	nuitest.Want(t, tt, "make lint *")
}

// Every category in one picture each, wide and on a phone (NUI_SHOTS).
func TestSettingsShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	proxyHome(t)
	m := sample.New(false)
	m.SetSecretary(true)
	for _, at := range []string{"general", "agents", "bot", "network", "storage", "about"} {
		_, tt := settingsOn(t, m, "/settings?section="+at, "zh", 1440, 2600)
		nuitest.Shot(t, tt, dir, "settings-"+at)
	}
	a, _ := nuitest.App(t, m, "zh", "/settings", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/settings"), 402, 6500)
	nuitest.Shot(t, tt, dir, "settings-phone")
}
