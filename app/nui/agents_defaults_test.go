package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// openDefaults opens the defaults editor of the program named name: the
// Defaults button of its row.
func openDefaults(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	// A phone's row has Defaults behind its ⋯.
	if _, ok := tt.Find(nui.T("More") + ": " + name); ok {
		if err := tt.Click(nui.T("More") + ": " + name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.ChooseMenuItem("Defaults"); err != nil {
			t.Fatalf("%v; menu %q", err, tt.Menu())
		}
		tt.Frame()
		return
	}
	row, ok := tt.Find(name)
	btn, ok2 := tt.Find("Defaults")
	if !ok || !ok2 {
		t.Fatalf("no row of %q (or no Defaults button) in %q", name, tt.Texts())
	}
	tt.ClickAt(btn.X+btn.W/2, row.Y+row.H/2)
	tt.Frame()
}

func defaultOf(t *testing.T, src *resSource, id string) client.AgentDefault {
	t.Helper()
	w, err := src.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return w.Defaults[id]
}

// The defaults editor offers each program what it takes, in its own unit:
// Claude Code a share of the window with an on/off, limits, directories
// and instructions; what is typed is saved together.
func TestDefaultsEditorClaude(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2000)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, "Claude Code")
	for _, s := range []string{"Default model", "Mode", "Reasoning effort", "Fast mode", "Auto-compact", "Compact threshold", "The agent's own threshold",
		"Max turns", "Budget (USD)", "Extra directories", "Custom instructions", "Advanced", "Save settings"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Web search", "Compact at (tokens)", "Extra environment"} {
		if tt.HasText(s) {
			t.Errorf("%q shown for Claude Code", s)
		}
	}
	// A threshold of ours: the slider and its reading.
	if err := tt.Click("Set where it compacts"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Compact at 80% of the window") {
		t.Fatalf("no threshold reading: %q", tt.Texts())
	}
	if err := tt.Click("Added to the agent's own system prompt"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Be brief.")
	if err := tt.Click("An absolute path on the agent's machine"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/data/shared")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("/data/shared") {
		t.Fatalf("the directory is not listed: %q", tt.Texts())
	}
	if err := tt.Click("Advanced"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("KEY=value"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Type("CLAUDE_CODE_MAX_OUTPUT_TOKENS=64000")
	tt.Frame()
	before := defaultOf(t, src, "claude")
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	d := defaultOf(t, src, "claude")
	if d.Compact == nil || d.Compact.At != .8 || d.Instructions != "Be brief." || len(d.Dirs) != 1 || d.Dirs[0] != "/data/shared" ||
		d.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] != "64000" {
		t.Fatalf("saved = %+v (compact %+v)", d, d.Compact)
	}
	// The model, mode and effort stay.
	if d.Model != before.Model || d.Mode != before.Mode || d.Effort != before.Effort {
		t.Errorf("the defaults beside them changed: %+v, were %+v", d, before)
	}
	// Saved: nothing left to save, and it shows as saved.
	if !tt.HasText("Compact at 80% of the window") || !tt.HasText("/data/shared") {
		t.Errorf("the saved settings do not show: %q", tt.Texts())
	}
}

// Codex takes a token count, web search and instructions; a program Paddock cannot
// reach says where its threshold is set.
func TestDefaultsEditorByProgram(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2000)
	tt.Frame()
	tt.Frame()
	openDefaults(t, tt, "Codex")
	for _, s := range []string{"Compact at (tokens)", "Web search", "Collaboration mode", "Fast mode", "Extra directories", "Custom instructions", "Codex takes a token count, not a percentage"} {
		if !tt.HasText(s) {
			t.Errorf("no %q for Codex in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Max turns", "Budget (USD)", "Compact threshold"} {
		if tt.HasText(s) {
			t.Errorf("%q shown for Codex", s)
		}
	}
	if err := tt.Click("The agent's own threshold"); err != nil {
		t.Fatal(err)
	}
	tt.Type("150k")
	tt.Frame()
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if d := defaultOf(t, src, "codex"); d.Compact == nil || d.Compact.Tokens != 150000 || d.Compact.At != 0 {
		t.Fatalf("codex saved = %+v (compact %+v)", d, d.Compact)
	}
	// A bad count is said, not saved.
	if err := tt.Click("The agent's own threshold"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Type("x")
	tt.Frame()
	if err := tt.Click("Save settings"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("The token count must be a number, such as 150000 or 150k.") {
		t.Errorf("no error for a bad count: %q", tt.Texts())
	}
	if d := defaultOf(t, src, "codex"); d.Compact == nil || d.Compact.Tokens != 150000 {
		t.Errorf("a bad count was saved: %+v", d.Compact)
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// OpenCode has no threshold of its own but its sessions list /compact:
	// the slider is Paddock's, said so.
	openDefaults(t, tt, "OpenCode")
	for _, s := range []string{"Auto-compact", "Compact threshold", "Compact at 80% of the window by running /compact"} {
		if !tt.HasText(s) {
			t.Errorf("no %q for OpenCode in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Set in OpenCode's own settings.") {
		t.Errorf("OpenCode's threshold is said to be its own: %q", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	openDefaults(t, tt, "Kimi CLI")
	if !tt.HasText("Set in Kimi CLI's own settings.") || tt.HasText("Compact at (tokens)") || tt.HasText("Extra directories") || !tt.HasText("Advanced") {
		t.Errorf("a program with no settings of Paddock's: %q", tt.Texts())
	}
}

// On a phone the editor is one column of 44pt controls, each as wide as
// the page.
func TestDefaultsEditorPhone(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.PhoneView("/agents"), 390, 3600)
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
	model, mode, turns, budget := find("Default model"), find("Mode"), find("Max turns"), find("Budget (USD)")
	if mode.X != model.X || turns.X != model.X || budget.X != model.X || mode.Y <= model.Y {
		t.Errorf("not one column: model %+v, mode %+v, max turns %+v", model, mode, turns)
	}
	// A label, its 44pt field, the gap: the next label is that far below.
	if gap := budget.Y - turns.Y; gap < turns.H+44 {
		t.Errorf("max turns' field is %v high", gap-turns.H)
	}
	// The directory's Add button sits at the page's end.
	if add := find("Add"); add.X+add.W < 300 {
		t.Errorf("the directory field ends at %v on a 390pt phone", add.X+add.W)
	}
}
