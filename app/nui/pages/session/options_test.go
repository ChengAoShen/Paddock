package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

func option(t *testing.T, d *client.SessionDetail, id string) client.ConfigOption {
	t.Helper()
	for _, o := range d.Options {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no option %q in %+v", id, d.Options)
	return client.ConfigOption{}
}

// The composer shows the agent's effort as a pill and its other settings
// behind "Agent options": a select as a submenu, a boolean as a toggle.
func TestEffortPillAndOptionsMenu(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	d := detail(t, m, "a-backend")
	eff, ok := client.EffortOption(d.Options)
	if !ok {
		t.Fatalf("the sample session reports no effort: %+v", d.Options)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Effort: " + eff.Label()); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	menu := strings.Join(tt.Menu(), "|")
	for _, ch := range client.EffortLevels(eff) {
		if !strings.Contains(menu, ch.Name) {
			t.Errorf("effort menu has no %q: %q", ch.Name, menu)
		}
	}
	if err := tt.ChooseMenuItem("High"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if got := option(t, detail(t, m, "a-backend"), eff.ID).Value; got != "high" {
		t.Fatalf("effort = %q", got)
	}
	if _, ok := tt.Find("Effort: High"); !ok {
		t.Errorf("the pill does not show the new effort: %q", tt.Texts())
	}

	if err := tt.Click("Agent options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu = strings.Join(tt.Menu(), "|")
	if !strings.Contains(menu, "Collaboration mode") || !strings.Contains(menu, "Fast mode") || strings.Contains(menu, "Reasoning effort") {
		t.Fatalf("options menu: %q", menu)
	}
	if err := tt.ChooseMenuItem("Collaboration mode", "Plan"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if err := tt.Click("Agent options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Fast mode"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	d = detail(t, m, "a-backend")
	if option(t, d, "collaboration_mode").Value != "plan" || !option(t, d, "fast-mode").On {
		t.Fatalf("after the menu: %+v", d.Options)
	}
}

// With no effort chosen (the agent says "default"), the pill shows the
// level in force: the session's own, else Paddock's default for the
// agent; the menu lists real levels only.
func TestEffortPillNeverSaysDefault(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	d := detail(t, m, "a-lead")
	eff, ok := client.EffortOption(d.Options)
	if !ok || !slices.ContainsFunc(eff.Choices, func(c client.ConfigChoice) bool { return c.Value == "default" }) {
		t.Fatalf("the sample claude session lists no default effort: %+v", d.Options)
	}
	if err := m.SetConfig(t.Context(), "a-lead", eff.ID, "default"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("Effort: Default"); ok {
		t.Fatalf("the pill says Default: %q", tt.Texts())
	}
	// The sample's defaults for claude: high.
	if err := tt.Click("Effort: High"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if menu := strings.Join(tt.Menu(), "|"); strings.Contains(menu, "Default") || !strings.Contains(menu, "High") {
		t.Fatalf("effort menu: %q", menu)
	}
}

// On a phone a pill answers a finger over 44 points of height, not only
// on its 28 high outline: a finger 20 above or below its middle opens its
// menu.
func TestPhonePillTouchArea(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", true)
	tt := ui.NewTester(a.View, 402, 874)
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleMenuButton, "Ask before changes")
	if !ok {
		t.Fatalf("no mode pill in %q", tt.Texts())
	}
	r := info.Bounds
	mid := r.Y + r.H/2
	for _, y := range []float32{mid, mid - 20, mid + 20} {
		tt.FingerDown(r.X+r.W/2, y)
		tt.FingerUp(r.X+r.W/2, y)
		tt.Frame()
		if len(tt.Menu()) == 0 {
			t.Errorf("a tap at y %v of the pill %v opened no menu", y, r)
		}
		tt.CloseMenu()
		tt.Frame()
	}
}

// An agent that reports no settings gets no pill and no menu.
func TestNoOptionsNoPill(t *testing.T) {
	a, m := newApp(t, "/session/a-explore", false)
	if d := detail(t, m, "a-explore"); len(d.Options) != 0 {
		t.Skipf("the sample session has options: %+v", d.Options)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if _, ok := tt.Find("Agent options"); ok {
		t.Error("an options menu with nothing in it")
	}
}

// The composer switches a running session in place to its own rows, to
// the row that runs a pool model, and through a built-in driver to any
// pool model; any other model is a handoff to a new session on it.
func TestSwitchesInPlace(t *testing.T) {
	codex := &client.SessionDetail{Agent: client.Agent{Program: "codex", Status: client.StatusIdle},
		Models: []client.ModelOption{{Value: "gpt-6.2-sol"}, {Value: "gpt-6-luna"}}}
	claude := &client.SessionDetail{Agent: client.Agent{Program: "claude", Status: client.StatusIdle},
		Models: []client.ModelOption{{Value: "default"}, {Value: "opus"}}}
	native := &client.SessionDetail{Agent: client.Agent{Program: "claude", Driver: "native", Status: client.StatusIdle},
		Models: claude.Models}
	stopped := &client.SessionDetail{Agent: client.Agent{Program: "codex", Status: client.StatusStopped}, Models: codex.Models}
	for _, c := range []struct {
		d     *client.SessionDetail
		model string
		want  bool
	}{
		{codex, "gpt-6.2-sol", true},
		{codex, "codex/gpt-6-luna", true},
		{codex, "claude/claude-opus-5-5", false},
		{claude, "opus", true},
		{claude, "claude/claude-opus-5-5", false},
		{native, "claude/claude-opus-5-5", true},
		{native, "group/coding", true},
		{stopped, "gpt-6.2-sol", false},
	} {
		if got := switchesInPlace(c.d, c.model); got != c.want {
			t.Errorf("%s %q %s: %v, want %v", c.d.Agent.Program, c.d.Agent.Driver, c.model, got, c.want)
		}
	}
}

// A phone's model pill names the model without the vendor's route and
// without "claude-": the program's mark says the vendor.
func TestPhoneModelName(t *testing.T) {
	for in, want := range map[string]string{
		"claude-opus-5-5":        "opus-5-5",
		"claude/claude-opus-5-5": "opus-5-5",
		"codex/gpt-6-luna":       "gpt-6-luna",
		"gpt-6.2-sol":            "gpt-6.2-sol",
		"group/coding":           "coding",
	} {
		if got := phoneModelName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
