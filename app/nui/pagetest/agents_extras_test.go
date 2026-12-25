//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

const notVerified = "not verified by Paddock"

// openEditor shows program name's panel with More open.
func openEditor(t *testing.T, name string) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	settle(tt)
	openPanel(t, tt, name)
	openMore(t, tt)
	return tt
}

func wantTexts(t *testing.T, tt *ui.Tester, name string, want, not []string) {
	t.Helper()
	for _, s := range want {
		if !tt.HasText(s) {
			t.Errorf("no %q for %s in %q", s, name, tt.Texts())
		}
	}
	for _, s := range not {
		if tt.HasText(s) {
			t.Errorf("%q shown for %s", s, name)
		}
	}
}

// clickChange clicks the Change of the tool line labelled label.
func clickChange(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	line, ok := tt.Find(label)
	btn, ok2 := tt.Find(nui.T("Change"))
	if !ok || !ok2 {
		t.Fatalf("no line %q (or no Change) in %q", label, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: btn.X + btn.W/2, Y: line.Y + line.H/2})
	settle(tt)
}

// Claude Code's tools are one line each, edited in place with Change; its
// extras are under More, untagged (they were seen to work); all is saved
// as it is changed.
func TestDefaultsEditorClaudeExtras(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	settle(tt)
	openPanel(t, tt, "Claude Code")
	wantTexts(t, tt, "Claude Code", []string{"Tools", "Allowed without asking", "Never used", "Team tools & MCP", "2 from Extensions"}, nil)
	clickChange(t, tt, "Allowed without asking")
	if err := tt.Click("A tool or rule, such as Bash(git diff:*) or WebSearch"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Bash(git diff:*)")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("Bash(git diff:*)") {
		t.Fatalf("the rule is not listed: %q", tt.Texts())
	}
	clickChange(t, tt, "Never used")
	if err := tt.Click("A tool or rule, such as Edit or Bash(rm *)"); err != nil {
		t.Fatal(err)
	}
	tt.Type("WebSearch")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	openMore(t, tt)
	wantTexts(t, tt, "Claude Code", []string{"Output style", "Hooks", "When off, your hooks and status line run as in your terminal"},
		[]string{notVerified, "Network access in the sandbox", "Approvals reviewer", "Shell sandbox", "AI credits per response"})
	if err := tt.Click("Hooks: off"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	rest(tt)
	d := defaultOf(t, src, "claude")
	if len(d.AllowedTools) != 1 || d.AllowedTools[0] != "Bash(git diff:*)" || len(d.DisallowedTools) != 1 || d.DisallowedTools[0] != "WebSearch" || !d.HooksOff {
		t.Fatalf("saved = %+v", d)
	}
	if !tt.HasText("Bash(git diff:*)") || !tt.HasText("WebSearch") {
		t.Errorf("the saved rules do not show: %q", tt.Texts())
	}
	// Team tools & MCP are the Extensions page's.
	clickChange(t, tt, "Team tools & MCP")
	if p := a.Router.Path(); p != "/library" {
		t.Errorf("Change of team tools went to %s", p)
	}
}

// Codex's web search, sandbox network access and approvals reviewer are
// settings of their own under More, untagged.
func TestDefaultsEditorCodexExtras(t *testing.T) {
	tt := openEditor(t, "Codex")
	wantTexts(t, tt, "Codex", []string{"Tools", "Web search", "Network access in the sandbox", "Approvals reviewer"},
		[]string{notVerified, "Output style", "Allowed without asking", "Hooks", "Shell sandbox"})
}

// What only a program's documentation vouches for says so on each setting.
func TestDefaultsEditorUnverified(t *testing.T) {
	for _, tc := range []struct {
		program string
		want    []string
		not     []string
	}{
		{"GitHub Copilot CLI", []string{"Reasoning effort", "Shell sandbox", "AI credits per response", "Allowed without asking", "Never used", "Auto-compact", notVerified},
			[]string{"Output style", "Hooks", "Max turns", "Web search", "Network access in the sandbox"}},
		{"Goose", []string{"Permissions", "Auto-compact", "Compact threshold", "Max turns", notVerified},
			[]string{"Output style", "Allowed without asking", "Shell sandbox", "Budget (USD)"}},
		{"Antigravity CLI", []string{"Permissions", "Compact at (tokens or %)", notVerified}, []string{"Max turns", "Allowed without asking", "Output style"}},
	} {
		tt := openEditor(t, tc.program)
		wantTexts(t, tt, tc.program, tc.want, tc.not)
	}
	// Not on Claude Code's.
	tt := openEditor(t, "Claude Code")
	if tt.HasText(notVerified) {
		t.Errorf("Claude Code's settings are tagged: %q", tt.Texts())
	}
}

// A tagged setting saves like any other: Goose's max turns.
func TestDefaultsEditorUnverifiedSaves(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	settle(tt)
	openPanel(t, tt, "Goose")
	openMore(t, tt)
	if err := tt.Click("No limit"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Type("25")
	rest(tt)
	if d := defaultOf(t, src, "goose"); d.MaxTurns != 25 {
		t.Fatalf("goose saved = %+v", d)
	}
}

// More is folded until opened, and stays as it was left from program to
// program.
func TestDefaultsMoreRemembers(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	settle(tt)
	openPanel(t, tt, "Claude Code")
	if tt.HasText("Max turns") {
		t.Fatalf("More is open at first: %q", tt.Texts())
	}
	openMore(t, tt)
	if !tt.HasText("Max turns") {
		t.Fatalf("More did not open: %q", tt.Texts())
	}
	openPanel(t, tt, "Codex")
	if !tt.HasText("Web search") {
		t.Errorf("More closed for Codex: %q", tt.Texts())
	}
	openMore(t, tt) // folds it
	openPanel(t, tt, "Claude Code")
	if tt.HasText("Max turns") {
		t.Errorf("More opened again: %q", tt.Texts())
	}
}

// On a phone the extras are one column of 44pt controls too.
func TestDefaultsEditorExtrasPhone(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.PhoneView("/agents"), 390, 5000)
	settle(tt)
	openPanel(t, tt, "Claude Code")
	openMore(t, tt)
	find := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
		return r
	}
	dirs, style, env := find("Extra directories"), find("Output style"), find("Extra environment")
	if style.X != dirs.X || env.X != dirs.X || style.Y <= dirs.Y {
		t.Errorf("not one column: directories %+v, style %+v, environment %+v", dirs, style, env)
	}
	// The directory's add box is 44pt high: its label to the next label.
	if gap := style.Y - dirs.Y; gap < dirs.H+44 {
		t.Errorf("the directories' box is %v high", gap-dirs.H)
	}
}
