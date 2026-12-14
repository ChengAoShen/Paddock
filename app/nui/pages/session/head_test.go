package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The header (docs/archive/PLAN-整修.md 3.1): its task under the name, the role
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

// The ⋯ has the groups Conversation, Team, End and More (fork, split,
// merge into the lead, the terminal) as flat groups; the removed items
// are gone, and a Claude Code conversation has no Codex group.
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
		"Team", "Add an agent…", "When done, automatically…", "End", "Stop this turn", "Put to sleep", "Archive", "Delete…", "Stop the whole team",
		"More", "Fork…", "Split into lines…", "Merge into lead"} {
		if !slices.Contains(menu, s) {
			t.Errorf("no %q in %q", s, menu)
		}
	}
	for _, s := range []string{"Fold finished turns", "Copy this conversation's diagnostics…", "Compact now", "Ask the advisor…",
		"Agent's terminal", "Open a shell here", "Open a shell in its folder", "Auto-merge", "View", "Codex", "Review…", "Set a goal…"} {
		if slices.Contains(menu, s) {
			t.Errorf("%q still in the ⋯: %q", s, menu)
		}
	}
	// The groups in their order: Conversation, Team, End, More.
	at := func(s string) int { return slices.Index(menu, s) }
	if !(at("Conversation") < at("Team") && at("Team") < at("End") && at("End") < at("More")) {
		t.Errorf("groups out of order: %q", menu)
	}
	if err := tt.ChooseMenuItem("Fork…"); err != nil {
		t.Errorf("Fork…: %v", err)
	}
}

// A Codex conversation's ⋯ has the Codex group (review, goal) between
// Team and End; others have none.
func TestCodexGroup(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	at := func(s string) int { return slices.Index(menu, s) }
	if at("Codex") < 0 || at("Review…") < at("Codex") || at("Set a goal…") < at("Codex") || at("Codex") < at("Team") || at("End") < at("Codex") {
		t.Errorf("no Codex group between Team and End: %q", menu)
	}
	if !codexGroup(&nui.Page{App: a}, detail(t, m, "a-backend"), a.Workspace()) {
		t.Error("codexGroup false for a Codex conversation")
	}
	if codexGroup(&nui.Page{App: a}, detail(t, m, "a-lead"), a.Workspace()) {
		t.Error("codexGroup true for a Claude Code conversation")
	}
}

// The header's buttons are Changes · N, Side question and the ⋯, with
// Background · N only while there are background tasks; no Split, no
// Conversation | Terminal switch.
func TestHeaderButtons(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Changes · 5", "Side question", "Background · 1", "More"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the header: %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Split into lines", "Terminal", "Chat", "Back to the conversation view"} {
		if tt.HasText(s) {
			t.Errorf("%q in the header", s)
		}
	}
	a, _ = newAppOn(t, func(m *client.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) { d.Tasks = nil }}
	}, "/session/a-lead", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "Background · ") {
			t.Errorf("%q without background tasks", x)
		}
	}
}

// "Compact now" is beside the context bar from 80% of the window, not
// before.
func TestCompactThreshold(t *testing.T) {
	at := func(used int64) bool {
		a, _ := newAppOn(t, func(m *client.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) {
				d.Agent.ContextSize, d.Agent.ContextUsed = 1000, used
				d.Agent.Status = client.StatusRunning
			}}
		}, "/session/a-lead", false)
		tt := ui.NewTester(a.View, 1440, 900)
		tt.Frame()
		tt.Frame()
		return tt.HasText("Compact now")
	}
	if at(799) {
		t.Error("Compact now at 79.9%")
	}
	if !at(800) {
		t.Error("no Compact now at 80%")
	}
}

// In a row of columns the headers are the same height whether or not a
// column has a task line: their ✕ buttons, at the header's middle, line
// up, and the focused one has no tint.
func TestSplitHeadersSameHeight(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	nui.OpenBeside(a, "a-backend")
	frames(tt, 20)
	nui.OpenBeside(a, "a-review")
	frames(tt, 20)
	var ys []float32
	for _, x := range tt.AccessAll() {
		if x.Name == "Close this column" {
			ys = append(ys, x.Bounds.Y+x.Bounds.H/2)
		}
	}
	if len(ys) < 2 {
		t.Fatalf("%d column headers", len(ys))
	}
	for _, y := range ys[1:] {
		if d := y - ys[0]; d > .5 || d < -.5 {
			t.Errorf("headers not the same height: ✕ at %v", ys)
		}
	}
}

// Two columns wide enough for the meta line: one at 93% context (Compact
// now beside its bar), and the same pair with one agent's task cleared.
func TestSplitHeadersSameHeightTwo(t *testing.T) {
	for _, noTask := range []bool{false, true} {
		mk := idle
		if noTask {
			mk = func(m *client.Mock) client.Source {
				return with{m, func(d *client.SessionDetail) {
					d.Busy = false
					if d.Agent.ID == "a-backend" {
						d.Agent.TaskDesc = ""
					}
				}}
			}
		}
		a, _ := newAppOn(t, mk, "/session/a-lead", false)
		tt := ui.NewTester(a.View, 1440, 900)
		tt.Frame()
		tt.Frame()
		nui.OpenBeside(a, "a-backend")
		frames(tt, 20)
		var ys []float32
		for _, x := range tt.AccessAll() {
			if x.Name == "Close this column" {
				ys = append(ys, x.Bounds.Y+x.Bounds.H/2)
			}
		}
		if len(ys) != 2 {
			t.Fatalf("%d column headers", len(ys))
		}
		if d := ys[1] - ys[0]; d > .5 || d < -.5 {
			t.Errorf("noTask=%v: headers not the same height: ✕ at %v", noTask, ys)
		}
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

// While the agent's own interface has it, the ⋯'s More has the way back
// (the header has no switch); otherwise not.
func TestBackToConversation(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	_ = tt.Click("More")
	tt.Frame()
	if slices.Contains(tt.Menu(), "Back to the conversation view") {
		t.Error("a way back while in the conversation view")
	}
	a, _ = newAppOn(t, func(m *client.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) { d.Agent.View = client.ViewTerminal }}
	}, "/session/a-lead", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Back to the conversation view") {
		t.Error("the way back is in the header")
	}
	_ = tt.Click("More")
	tt.Frame()
	if !slices.Contains(tt.Menu(), "Back to the conversation view") {
		t.Errorf("no way back from the terminal in the ⋯: %q", tt.Menu())
	}
}
