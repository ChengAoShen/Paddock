package routing

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The editor makes candidates as model + account: a model held to an
// account is a slot with it, the rest any account; with no account named
// the group is models alone. Moving a candidate moves its account.
func TestEditorSlots(t *testing.T) {
	e := newEditor()
	e.name = "mix"
	e.members = []string{"claude/claude-sonnet-5-5", "codex/gpt-6.2-sol", "group/cheap"}
	e.accts = []string{"", "pro", "x"}
	e.switchBelow, e.switchAfter, e.defaultFor = 20, 3, []string{"titles"}
	g := e.group(nil)
	want := []client.GroupSlot{{Ref: "claude/claude-sonnet-5-5"}, {Ref: "codex/gpt-6.2-sol", Account: "pro"}, {Ref: "group/cheap"}}
	if !slices.Equal(g.Slots, want) || g.SwitchBelow != 20 || g.SwitchAfter != 3 || !slices.Equal(g.DefaultFor, []string{"titles"}) {
		t.Fatalf("group %+v", g)
	}
	e.move(1, 0)
	if e.members[0] != "codex/gpt-6.2-sol" || e.accts[0] != "pro" || e.accts[1] != "" {
		t.Fatalf("after move %v %v", e.members, e.accts)
	}
	e.accts = []string{"", "", ""}
	if g := e.group(nil); g.Slots != nil || len(g.Models) != 3 {
		t.Fatalf("no account named: %+v", g)
	}
	back := editorFor(client.Group{ID: "x", Models: []string{"codex/gpt-6.2-sol"}, Slots: []client.GroupSlot{{Ref: "codex/gpt-6.2-sol", Account: "pro"}}, DefaultFor: []string{"lead"}}, "copy")
	if back.accts[0] != "pro" || back.defaultFor != nil {
		t.Fatalf("copy %+v", back)
	}
}

func openCoding(t *testing.T, w, h int, phone bool) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/routing", Sync: true})
	t.Cleanup(a.Close)
	view := a.View
	if phone {
		view = a.PhoneView("/routing")
	}
	tt := ui.NewTester(view, w, h)
	for range 6 {
		tt.Frame()
	}
	if err := tt.Click(nui.T("Open {0}", "group/coding")); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	return tt
}

// The drawer has every part SPEC §7 lists, on the desktop and the phone:
// candidates with accounts, how to pick (with cheapest), when to move on,
// default for whom; and 现在试一次 names the group's rules.
func TestDrawerRules(t *testing.T) {
	for _, s := range []struct {
		w, h  int
		phone bool
	}{{1440, 2400, false}, {393, 3000, true}} {
		tt := openCoding(t, s.w, s.h, s.phone)
		for _, want := range []string{"Cheapest", "When to move on to the next", "Under 10% left", "Never by errors", "Default for", "Team leads", "Any account"} {
			if !tt.HasText(want) {
				t.Fatalf("%d: no %q in %q", s.w, want, tt.Texts())
			}
		}
		if err := tt.Click(nui.T("See who it would pick now")); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			tt.Frame()
		}
		if !slices.ContainsFunc(tt.Texts(), func(x string) bool { return strings.HasPrefix(x, "Moves on under 10% left") }) {
			t.Fatalf("%d: rules not named: %q", s.w, tt.Texts())
		}
	}
}

// Tried as the role it is the default for, the answer says group/auto
// from that role goes here.
func TestDrawerTryAsRole(t *testing.T) {
	tt := openCoding(t, 1440, 2400, false)
	if err := tt.Click(nui.T("group/auto from {0}", nui.T("Team leads"))); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if !tt.HasText(nui.T("group/auto from {0} goes to group/{1}, its default", nui.T("Team leads"), "coding")) {
		t.Fatalf("no default line: %q", tt.Texts())
	}
}

// TestDrawerShot renders the drawer (RULES_SHOT=<dir>).
func TestDrawerShot(t *testing.T) {
	dir := os.Getenv("RULES_SHOT")
	if dir == "" {
		t.Skip("RULES_SHOT not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"1440", 1440, 1500, false}, {"phone", 393, 1800, true}} {
		tt := openCoding(t, s.w, s.h, s.phone)
		_ = tt.Click(nui.T("See who it would pick now"))
		for range 4 {
			tt.Frame()
		}
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "rules-"+s.name+".png"), tt.Image())
	}
}
