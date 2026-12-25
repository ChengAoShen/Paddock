package routing

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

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

func openCoding(t *testing.T, lang string, w, h float32) *ui.Tester {
	t.Helper()
	phone := w < 500
	a, _ := nuitest.App(t, sample.New(false), lang, "/routing", nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
	view := a.View
	if phone {
		view = a.PhoneView("/routing")
	}
	tt := nuitest.Window(t, view, w, h)
	nuitest.Click(t, tt, nui.T("Open {0}", "coding"))
	return tt
}

// The drawer has every part SPEC §7 lists, on the desktop and the phone:
// candidates with accounts, how to pick (with cheapest), when to move on,
// default for whom; and 现在试一次 names the group's rules.
func TestDrawerRules(t *testing.T) {
	for _, s := range []struct{ w, h float32 }{{1440, 2400}, {402, 3000}} {
		tt := openCoding(t, "en", s.w, s.h)
		for _, want := range []string{"Cheapest", "When to move on to the next", "Under 10% left", "Never by errors", "Default for", "Team leads", "Any account"} {
			if !tt.HasText(want) {
				t.Fatalf("%v: no %q in %q", s.w, want, tt.Texts())
			}
		}
		nuitest.Click(t, tt, nui.T("See who it would pick now"))
		nuitest.Settle(tt)
		if !slices.ContainsFunc(tt.Texts(), func(x string) bool { return strings.HasPrefix(x, "Moves on under 10% left") }) {
			t.Fatalf("%v: rules not named: %q", s.w, tt.Texts())
		}
	}
}

// Tried as the role it is the default for, the answer says group/auto
// from that role goes here.
func TestDrawerTryAsRole(t *testing.T) {
	tt := openCoding(t, "en", 1440, 2400)
	nuitest.Click(t, tt, nui.T("group/auto from {0}", nui.T("Team leads")))
	nuitest.Settle(tt)
	if !tt.HasText(nui.T("group/auto from {0} goes to group/{1}, its default", nui.T("Team leads"), "coding")) {
		t.Fatalf("no default line: %q", tt.Texts())
	}
}

// What is changed in the drawer is what is saved: a candidate moved with
// its account, another way to pick, a role taken off.
func TestDrawerSaves(t *testing.T) {
	m := sample.New(false)
	a, _ := nuitest.App(t, m, "en", "/routing")
	tt := nuitest.Window(t, a.View, 1440, 2400)
	of := func() client.Group {
		w, _ := m.Workspace(context.Background())
		return w.Groups[slices.IndexFunc(w.Groups, func(g client.Group) bool { return g.ID == "coding" })]
	}
	before := of()
	nuitest.Click(t, tt, nui.T("Open {0}", "coding"))
	tt.Advance(time.Second) // the drawer slid in
	nuitest.Click(t, tt, "Move down", "Round robin", "Team leads", "Save")
	after := of()
	if after.Models[0] != before.Models[1] || after.Models[1] != before.Models[0] || after.Strategy != "rotate" || slices.Contains(after.DefaultFor, "lead") {
		t.Fatalf("before %+v\nafter %+v", before, after)
	}
	nuitest.Gone(t, tt, "Which account goes first")
}
