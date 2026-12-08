package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

const notVerified = "not verified by Paddock"

func openEditor(t *testing.T, name string) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, name)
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

// Claude Code's extras sit in their groups, are not tagged (they were
// seen to work), and are saved with the rest.
func TestDefaultsEditorClaudeExtras(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, "Claude Code")
	wantTexts(t, tt, "Claude Code", []string{"Model & mode", "Context", "Limits", "Tools", "Instructions", "Advanced",
		"Output style", "Allowed tools", "Disallowed tools", "Run without asking.", "Refused."},
		[]string{notVerified, "Network access in the sandbox", "Approvals reviewer", "Shell sandbox", "AI credits per response", "Hooks"})
	if err := tt.Click("A tool or rule, such as Bash(git diff:*) or WebSearch"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Bash(git diff:*)")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("Bash(git diff:*)") {
		t.Fatalf("the rule is not listed: %q", tt.Texts())
	}
	if err := tt.Click("A tool or rule, such as Edit or Bash(rm *)"); err != nil {
		t.Fatal(err)
	}
	tt.Type("WebSearch")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	// The hooks switch is under Advanced, with its line.
	if err := tt.Click("Advanced"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantTexts(t, tt, "Claude Code", []string{"Hooks", "Without it, your own hooks (and status line) run as in your terminal."}, nil)
	if err := tt.Click("Hooks: off"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	d := defaultOf(t, src, "claude")
	if len(d.AllowedTools) != 1 || d.AllowedTools[0] != "Bash(git diff:*)" || len(d.DisallowedTools) != 1 || d.DisallowedTools[0] != "WebSearch" || !d.HooksOff {
		t.Fatalf("saved = %+v", d)
	}
	if !tt.HasText("Bash(git diff:*)") || !tt.HasText("WebSearch") {
		t.Errorf("the saved rules do not show: %q", tt.Texts())
	}
}

// Codex's web search, sandbox network access and approvals reviewer are
// fields of their own, untagged.
func TestDefaultsEditorCodexExtras(t *testing.T) {
	tt := openEditor(t, "Codex")
	wantTexts(t, tt, "Codex", []string{"Tools", "Web search", "Network access in the sandbox", "Approvals reviewer"},
		[]string{notVerified, "Output style", "Allowed tools", "Hooks", "Shell sandbox"})
}

// What only a program's documentation vouches for says so on each field.
func TestDefaultsEditorUnverified(t *testing.T) {
	for _, tc := range []struct {
		program string
		want    []string
		not     []string
	}{
		{"GitHub Copilot CLI", []string{"Reasoning effort", "Shell sandbox", "AI credits per response", "Allowed tools", "Disallowed tools", "Auto-compact", notVerified},
			[]string{"Output style", "Hooks", "Max turns", "Web search", "Network access in the sandbox"}},
		{"Goose", []string{"Mode", "Auto-compact", "Compact threshold", "Max turns", notVerified},
			[]string{"Output style", "Allowed tools", "Shell sandbox", "Budget (USD)"}},
		{"Antigravity CLI", []string{"Mode", "Compact at (tokens or %)", notVerified}, []string{"Max turns", "Allowed tools", "Output style"}},
	} {
		tt := openEditor(t, tc.program)
		wantTexts(t, tt, tc.program, tc.want, tc.not)
	}
	// The tag is said for the field, and not on Claude Code's.
	tt := openEditor(t, "Claude Code")
	if tt.HasText(notVerified) {
		t.Errorf("Claude Code's fields are tagged: %q", tt.Texts())
	}
}

// A tagged field saves like any other: Goose's max turns.
func TestDefaultsEditorUnverifiedSaves(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, "Goose")
	if err := tt.Click("No limit"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Type("25")
	tt.Frame()
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if d := defaultOf(t, src, "goose"); d.MaxTurns != 25 {
		t.Fatalf("goose saved = %+v", d)
	}
}

// A group that is folded stays folded when the editor is closed and
// opened again.
func TestDefaultsEditorGroupsRemember(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2600)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, "Claude Code")
	if !tt.HasText("Max turns") {
		t.Fatalf("Limits is not open: %q", tt.Texts())
	}
	if err := tt.Click("Limits"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Max turns") || !tt.HasText("Output style") {
		t.Fatalf("Limits did not fold alone: %q", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	openDefaults(t, tt, "Claude Code")
	if tt.HasText("Max turns") {
		t.Errorf("Limits opened again: %q", tt.Texts())
	}
	if err := tt.Click("Limits"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Max turns") {
		t.Errorf("Limits did not open: %q", tt.Texts())
	}
}

// On a phone the extras are one column of 44pt controls too.
func TestDefaultsEditorExtrasPhone(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.PhoneView("/agents"), 390, 5000)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, "Claude Code")
	find := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
		return r
	}
	allow, deny, style := find("Allowed tools"), find("Disallowed tools"), find("Output style")
	if deny.X != allow.X || style.X != allow.X || deny.Y <= allow.Y {
		t.Errorf("not one column: allowed %+v, disallowed %+v, style %+v", allow, deny, style)
	}
	// The add box of a tool list is 44pt high: its label to the next label.
	if gap := deny.Y - allow.Y; gap < allow.H+44 {
		t.Errorf("the allowed tools' box is %v high", gap-allow.H)
	}
}
