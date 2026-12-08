package agentd

import (
	"os"
	"path/filepath"
	"testing"
)

// The person's own Claude Code default mode is offered (a field of the
// program's entry), and a new session still starts in ask.
func TestUserClaudeDefaultModeIsOfferedNotInherited(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"),
		[]byte(`{"permissions":{"defaultMode":"bypassPermissions"},"env":{"SECRET":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newPolicyEnv(t)
	e.m.reg.Add(Agent{ID: "claude", Name: "Claude Code", Command: "x"})
	var got string
	for _, a := range e.m.Agents() {
		if a.ID == "claude" {
			got = a.UserDefaultMode
		}
	}
	if got != "bypassPermissions" {
		t.Fatalf("offer %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"permissions":{"defaultMode":"default"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if m := userClaudeDefaultMode(); m != "" {
		t.Fatalf("default is not offered: %q", m)
	}
}
