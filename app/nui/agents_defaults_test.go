package nui_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// openPanel chooses the program named name in the list: its panel shows
// beside it (a phone: its own page).
func openPanel(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	settle(tt)
}

// openMore unfolds the panel's last row, More.
func openMore(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click(nui.T("More")); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	settle(tt)
}

// rest lets an edit rest so that it is saved, and the save land.
func rest(tt *ui.Tester) {
	tt.Advance(time.Second)
	settle(tt)
	tt.Advance(time.Second)
	settle(tt)
}

func defaultOf(t *testing.T, src *resSource, id string) client.AgentDefault {
	t.Helper()
	w, err := src.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return w.Defaults[id]
}

// The panel offers each program what it takes, in its own unit: Claude
// Code its model, permissions and effort, and under More a share of the
// window with an on/off, limits, directories and instructions; what is
// typed is saved once it rests, with no Save button.
func TestDefaultsEditorClaude(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2000)
	settle(tt)
	openPanel(t, tt, "Claude Code")
	for _, s := range []string{"Install", "Model", "Through the quota pool", "For new conversations", "Permissions", "Reasoning effort", "Tools", "More", "Saved as you change it"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The rest is folded until More opens.
	if tt.HasText("Max turns") || tt.HasText("Save settings") {
		t.Errorf("More is open, or a Save button: %q", tt.Texts())
	}
	openMore(t, tt)
	for _, s := range []string{"Machine", "Fast mode", "Auto-compact", "Compact threshold", "The agent's own threshold",
		"Max turns", "Budget (USD)", "Extra directories", "Custom instructions", "Extra environment"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Web search", "Compact at (tokens)", "Save settings"} {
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
	if err := tt.Click("KEY=value"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Type("CLAUDE_CODE_MAX_OUTPUT_TOKENS=64000")
	tt.Frame()
	before := defaultOf(t, src, "claude")
	rest(tt)
	d := defaultOf(t, src, "claude")
	if d.Compact == nil || d.Compact.At != .8 || d.Instructions != "Be brief." || len(d.Dirs) != 1 || d.Dirs[0] != "/data/shared" ||
		d.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] != "64000" {
		t.Fatalf("saved = %+v (compact %+v)", d, d.Compact)
	}
	// The model, mode and effort stay.
	if d.Model != before.Model || d.Mode != before.Mode || d.Effort != before.Effort {
		t.Errorf("the defaults beside them changed: %+v, were %+v", d, before)
	}
	if !tt.HasText("Compact at 80% of the window") || !tt.HasText("/data/shared") {
		t.Errorf("the saved settings do not show: %q", tt.Texts())
	}
}

// Codex takes a token count, web search and instructions; a bad count is
// said, not saved; a program Paddock cannot reach says where its
// threshold is set.
func TestDefaultsEditorByProgram(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2000)
	settle(tt)
	openPanel(t, tt, "Codex")
	openMore(t, tt)
	for _, s := range []string{"Compact at (tokens)", "Web search", "Collaboration mode", "Fast mode", "Extra directories", "Custom instructions", "Codex takes a token count, not a percentage"} {
		if !tt.HasText(s) {
			t.Errorf("no %q for Codex in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Max turns", "Budget (USD)", "Compact threshold", "Own sign-in"} {
		if tt.HasText(s) {
			t.Errorf("%q shown for Codex", s)
		}
	}
	if err := tt.Click("The agent's own threshold"); err != nil {
		t.Fatal(err)
	}
	tt.Type("150k")
	rest(tt)
	if d := defaultOf(t, src, "codex"); d.Compact == nil || d.Compact.Tokens != 150000 || d.Compact.At != 0 {
		t.Fatalf("codex saved = %+v (compact %+v)", d, d.Compact)
	}
	tt.Type("x")
	rest(tt)
	if !tt.HasText("The token count must be a number, such as 150000 or 150k.") {
		t.Errorf("no error for a bad count: %q", tt.Texts())
	}
	if d := defaultOf(t, src, "codex"); d.Compact == nil || d.Compact.Tokens != 150000 {
		t.Errorf("a bad count was saved: %+v", d.Compact)
	}
	// OpenCode has no threshold of its own but its sessions list /compact:
	// the slider is Paddock's, said so. More stays open.
	openPanel(t, tt, "OpenCode")
	for _, s := range []string{"Auto-compact", "Compact threshold", "Compact at 80% of the window by running /compact"} {
		if !tt.HasText(s) {
			t.Errorf("no %q for OpenCode in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Set in OpenCode's own settings.") {
		t.Errorf("OpenCode's threshold is said to be its own: %q", tt.Texts())
	}
	openPanel(t, tt, "Kimi CLI")
	if !tt.HasText("Set in Kimi CLI's own settings.") || tt.HasText("Compact at (tokens)") || tt.HasText("Extra directories") || !tt.HasText("Extra environment") {
		t.Errorf("a program with no settings of Paddock's: %q", tt.Texts())
	}
}

// An edit made in one program's panel is saved when another program is
// chosen before it rested.
func TestDefaultsSavedWhenLeft(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 2000)
	settle(tt)
	openPanel(t, tt, "Goose")
	openMore(t, tt)
	if err := tt.Click("No limit"); err != nil {
		t.Fatal(err)
	}
	tt.Type("7")
	tt.Frame()
	openPanel(t, tt, "Codex")
	settle(tt)
	if d := defaultOf(t, src, "goose"); d.MaxTurns != 7 {
		t.Fatalf("goose = %+v", d)
	}
}

// On a phone a program is a page of its own: the panel is one column of
// 44pt controls, each as wide as the page.
func TestDefaultsEditorPhone(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.PhoneView("/agents"), 390, 3600)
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
	model, mode, turns, budget := find("Model"), find("Permissions"), find("Max turns"), find("Budget (USD)")
	if mode.X != model.X || turns.X != model.X || budget.X != model.X || mode.Y <= model.Y {
		t.Errorf("not one column: model %+v, permissions %+v, max turns %+v", model, mode, turns)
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
