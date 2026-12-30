package session

import (
	"slices"
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The header (PLAN-整修 (git history) 3.1): its task under the name, the role
// as a chip, no Conversation | Terminal switch and no Split button; the
// branch and the tokens are in the meta line's tooltip.
func TestHeaderTaskAndRole(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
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
	tip := metaTip(d, "Studio Mac", true)
	if !strings.Contains(tip, d.Agent.Branch) {
		t.Errorf("the branch is not in the meta tooltip %q", tip)
	}

	// A member's task shows; a lead has no such line, its team's title being
	// mostly the first message.
	if got := taskText(d); got == "" || !tt.HasText(got) {
		t.Errorf("the member's task %q is not in the header", got)
	}
	l := detail(t, m, "a-lead")
	if got := taskText(l); got != "" || l.Task.Title == "" {
		t.Errorf("a lead's task line %q (its team is %q)", got, l.Task.Title)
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

// The ⋯ has ten lines: the conversation's, who else works on it, and its
// end; the rest is under Team and More. No heading, and nothing the composer
// or a message has already (Stop, Rewind).
func TestOpsMenu(t *testing.T) {
	for _, id := range []string{"a-lead", "a-backend"} { // Claude Code's, Codex's
		a, _ := newApp(t, "/session/"+id, false)
		tt := win(t, a, 1440, 900)
		menu(t, tt, "More")
		want := []string{"Find in conversation", "Rename…", "Deliverables", "Export…", "Add an agent…", "Review…", "Team", "More", "Archive", "Delete…"}
		if lines := menuTexts(tt); !slices.Equal(lines, want) {
			t.Errorf("%s: %q, want %q", id, lines, want)
		}
		nuitest.Click(t, tt, "Team")
		for _, s := range []string{"When done, automatically…", "Merge into lead", "Stop the whole team"} {
			if !slices.Contains(menuTexts(tt), s) {
				t.Errorf("%s: no %q under Team: %q", id, s, menuTexts(tt))
			}
		}
		nuitest.Click(t, tt, "More")
		for _, s := range []string{"Set a goal…", "Fork…", "Split into lines…"} {
			if !slices.Contains(menuTexts(tt), s) {
				t.Errorf("%s: no %q under More: %q", id, s, menuTexts(tt))
			}
		}
		nuitest.Click(t, tt, "Fork…")
		nuitest.Want(t, tt, "Fork the conversation")
	}
}

// The header's buttons are Changes · N, Side question and the ⋯, with
// Background · N only while there are background tasks; no Split, no
// Conversation | Terminal switch.
func TestHeaderButtons(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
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
	a, _ = newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) { d.Tasks = nil }}
	}, "/session/a-lead", false)
	tt = window(t, a.View, 1440, 900)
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
		a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) {
				d.Agent.ContextSize, d.Agent.ContextUsed = 1000, used
				d.Agent.Status = client.StatusRunning
			}}
		}, "/session/a-lead", false)
		tt := window(t, a.View, 1440, 900)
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
// up, and the focused one has no tint. Three columns; two wide enough for
// the meta line, one at 93% context (Compact now beside its bar); the
// same pair with one agent's task cleared.
func TestSplitHeadersSameHeight(t *testing.T) {
	noTask := func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			if d.Agent.ID == "a-backend" {
				d.Agent.TaskDesc = ""
			}
		}}
	}
	for _, tc := range []struct {
		name string
		mk   func(*sample.Mock) client.Source
		open []string
	}{
		{"three", idle, []string{"a-backend", "a-review"}},
		{"two", idle, []string{"a-backend"}},
		{"two, no task", noTask, []string{"a-backend"}},
	} {
		a, _ := newAppOn(t, tc.mk, "/session/a-lead", false)
		tt := window(t, a.View, 1440, 900)
		frames(tt, 2)
		for _, id := range tc.open {
			nui.OpenBeside(a, id)
			frames(tt, 20)
		}
		var ys []float32
		for _, x := range tt.AccessAll() {
			if x.Name == "Close this column" {
				ys = append(ys, x.Bounds.Y+x.Bounds.H/2)
			}
		}
		if len(ys) != len(tc.open)+1 {
			t.Fatalf("%s: %d column headers", tc.name, len(ys))
		}
		for _, y := range ys[1:] {
			if d := y - ys[0]; d > .5 || d < -.5 {
				t.Errorf("%s: headers not the same height: ✕ at %v", tc.name, ys)
			}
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
	back := "Back to the conversation view"
	for _, view := range []string{"", client.ViewTerminal} {
		a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) { d.Agent.View = view }}
		}, "/session/a-lead", false)
		tt := win(t, a, 1440, 900)
		nuitest.Gone(t, tt, back)
		menu(t, tt, "More", "More")
		if got := slices.Contains(menuTexts(tt), back); got != (view != "") {
			t.Errorf("view %q: the way back in the ⋯ %v: %q", view, got, menuTexts(tt))
		}
	}
}
