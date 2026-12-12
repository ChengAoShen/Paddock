package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The header (docs/PLAN-整修.md 3.1): its task under the name, the role
// as a chip, no Conversation | Terminal switch and no Split button; the
// branch and the tokens are in the meta line's tooltip.
func TestHeaderTaskAndRole(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	d := detail(t, m, "a-backend")
	if d.Agent.TaskDesc == "" {
		t.Fatal("the sample member has no task")
	}
	first := strings.Join(strings.Fields(d.Agent.TaskDesc), " ")
	if !tt.HasText(cutRunes(first, 140)) {
		t.Errorf("no task line %q in %q", first, tt.Texts())
	}
	if !tt.HasText("Teammate") {
		t.Errorf("no role chip: %q", tt.Texts())
	}
	for _, s := range []string{"Terminal", "Split", d.Agent.Branch} {
		for _, x := range tt.Texts() {
			if x == s {
				t.Errorf("%q in the header", s)
			}
		}
	}
	tip := metaTip(d, "Studio Mac", true, true)
	if !strings.Contains(tip, d.Agent.Branch) {
		t.Errorf("the branch is not in the meta tooltip %q", tip)
	}

	// A lead's task is its team's title.
	l := detail(t, m, "a-lead")
	if got := taskText(l, nil); got != l.Task.Title || got == "" {
		t.Errorf("lead's task %q, want %q", got, l.Task.Title)
	}
	// Each role shown has its explanation, in both languages.
	for _, r := range []client.Role{client.RoleLead, client.RoleWorker, client.RoleReviewer, client.RoleAdvisor, client.RoleSubagent, client.RoleSecretary} {
		for _, lang := range []string{"en", "zh"} {
			nui.SetLang(lang)
			name, tip := roleInfo(r)
			if name == "" || tip == "" || lang == "zh" && !hasHan(tip) {
				t.Errorf("%s %s: %q %q", r, lang, name, tip)
			}
		}
	}
	nui.SetLang("en")
}

// The ⋯ has the groups Conversation, Team, End and a More submenu with
// fork, split, the terminal; the removed items are gone.
func TestOpsMenuGroups(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	for _, s := range []string{"Conversation", "Find in conversation", "Rename…", "Export…", "Deliverables", "Undo last turn",
		"Team", "Add an agent…", "When done, automatically…", "End", "Stop this turn", "Put to sleep", "Archive", "Delete…", "Stop the whole team", "More"} {
		if !slices.Contains(menu, s) {
			t.Errorf("no %q in %q", s, menu)
		}
	}
	for _, s := range []string{"Fold finished turns", "Copy this conversation's diagnostics…", "Compact now", "Ask the advisor…", "Fork…", "Agent's terminal", "Open a shell here"} {
		if slices.Contains(menu, s) {
			t.Errorf("%q still at the ⋯'s top: %q", s, menu)
		}
	}
	// Not a Codex conversation: its review and goal are not titled Codex.
	if slices.Contains(menu, "Codex") {
		t.Errorf("a Claude Code conversation has the Codex group: %q", menu)
	}
	if err := tt.ChooseMenuItem("More", "Fork…"); err != nil {
		t.Errorf("More › Fork…: %v", err)
	}
}

func hasHan(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

// While the agent's own interface has it, the header has the way back
// (the switch it replaced); otherwise not.
func TestBackToConversation(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Back to the conversation view") {
		t.Error("a way back while in the conversation view")
	}
	a, _ = newAppOn(t, func(m *client.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) { d.Agent.View = client.ViewTerminal }}
	}, "/session/a-lead", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Back to the conversation view") {
		t.Errorf("no way back from the terminal: %q", tt.Texts())
	}
}
