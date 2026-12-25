package claude

import (
	"os"

	"paddock/internal/acp"
	"path/filepath"
	"testing"
)

func TestSettingsModel(t *testing.T) {
	cfg, proj := t.TempDir(), t.TempDir()
	env := []string{"CLAUDE_CONFIG_DIR=" + cfg}
	if m := settingsModel(env, proj); m != "" {
		t.Fatalf("no settings: %q", m)
	}
	os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"model":"claude-mythos-5-2"}`), 0o600)
	if m := settingsModel(env, proj); m != "claude-mythos-5-2" {
		t.Fatalf("user settings: %q", m)
	}
	os.MkdirAll(filepath.Join(proj, ".claude"), 0o700)
	os.WriteFile(filepath.Join(proj, ".claude", "settings.json"), []byte(`{"model":"sonnet"}`), 0o600)
	if m := settingsModel(env, proj); m != "sonnet" {
		t.Fatalf("project settings first: %q", m)
	}
	if m := settingsModel(append(env, "ANTHROPIC_MODEL=opus"), proj); m != "opus" {
		t.Fatalf("env first: %q", m)
	}
}

func TestModelName(t *testing.T) {
	cat := []claudeModel{{Value: "sonnet", Resolved: "claude-sonnet-5-5", Name: "Sonnet 5.5"}}
	for id, want := range map[string]string{
		"claude-sonnet-5-5":         "Sonnet 5.5",
		"sonnet":                    "Sonnet 5.5",
		"claude-mythos-5-2":         "Mythos 5.2",
		"opus":                      "Opus",
		"claude-haiku-4-5-20251001": "Haiku 4.5",
	} {
		if got := modelName(cat, id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

// Claude Code 2.1.357 names its aliases without a generation.
func TestLabelSaysTheGeneration(t *testing.T) {
	for _, c := range []struct {
		m    claudeModel
		want string
	}{
		{claudeModel{Value: "opus", Resolved: "claude-opus-5-6", Name: "Opus"}, "Opus 5.6"},
		{claudeModel{Value: "opus[1m]", Resolved: "claude-opus-5-6[1m]", Name: "Opus"}, "Opus 5.6 (1M context)"},
		{claudeModel{Value: "haiku", Resolved: "claude-haiku-4-5-20251001", Name: "Haiku"}, "Haiku 4.5"},
		{claudeModel{Value: "sonnet", Resolved: "claude-sonnet-5-5", Name: "Sonnet 5.5"}, "Sonnet 5.5"},
		{claudeModel{Value: "default", Resolved: "claude-opus-5-6", Name: "Default (recommended)"}, "Default (recommended)"},
		{claudeModel{Value: "opus", Name: "Opus"}, "Opus"},
	} {
		if got := c.m.label(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.m, got, c.want)
		}
	}
	if got := modelName([]claudeModel{{Value: "opus", Resolved: "claude-opus-5-6", Name: "Opus"}}, "claude-opus-5-6"); got != "Opus 5.6" {
		t.Errorf("the default's model: %q", got)
	}
}

// The "default" option names the model it runs on: the project's settings
// before the first turn, then the model Claude Code says it runs on.
func TestDefaultNamesItsModel(t *testing.T) {
	c := newClient(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".claude"), 0o700)
	os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"model":"claude-mythos-5-2"}`), 0o600)
	s := c.newSession(dir)
	if got := defaultName(s.ConfigOptions); got != "Default (recommended) · Mythos 5.2" {
		t.Fatalf("before the first turn: %q", got)
	}
	if _, err := c.prompt(s.SessionID, acp.TextBlock("hi")); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	var last []acp.ConfigOption
	for _, u := range c.updates {
		if u.Kind == acp.UpdateConfigOption {
			last = u.Config
		}
	}
	c.mu.Unlock()
	if got := defaultName(last); got != "Default (recommended) · Fake 1" {
		t.Fatalf("after Claude Code's init: %q", got)
	}
}

func defaultName(opts []acp.ConfigOption) string {
	for _, o := range opts {
		for _, v := range o.Options {
			if o.ID == "model" && v.Value == "default" {
				return v.Name
			}
		}
	}
	return ""
}
