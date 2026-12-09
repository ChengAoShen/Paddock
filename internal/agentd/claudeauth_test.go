package agentd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A pool session of a Claude Code with no credential of its own is given
// the gateway's token (without one it refuses every turn); one that has a
// sign-in, a key in the environment or a helper in its settings keeps its
// own, and a direct session gets none.
func TestClaudeUnsignedGetsGatewayToken(t *testing.T) {
	for _, k := range claudeCredentialVars {
		t.Setenv(k, "")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	vars := "ANTHROPIC_AUTH_TOKEN ANTHROPIC_API_KEY"
	write := func(t *testing.T, path, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		direct bool
		setup  func(t *testing.T, home string)
		want   string
	}{
		{"unsigned", false, nil, "env ANTHROPIC_AUTH_TOKEN=" + gatewayKey + "\n"},
		{"direct", true, nil, "env ANTHROPIC_AUTH_TOKEN=\n"},
		{"signed in", false, func(t *testing.T, home string) {
			write(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"a@example.com","accountUuid":"a1","organizationUuid":"o1"}}`)
		}, "env ANTHROPIC_AUTH_TOKEN=\n"},
		{"key in env", false, func(t *testing.T, home string) {
			t.Setenv("ANTHROPIC_API_KEY", "sk-ant-api-x")
		}, "env ANTHROPIC_AUTH_TOKEN=\n"},
		{"helper", false, func(t *testing.T, home string) {
			write(t, filepath.Join(home, ".claude", "settings.json"), `{"apiKeyHelper":"echo k","env":{"X":1}}`)
		}, "env ANTHROPIC_AUTH_TOKEN=\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			if tc.setup != nil {
				tc.setup(t, home)
			}
			m := claudeFake(t)
			_, launch := launchOf(t, m, tc.direct, vars)
			if !strings.Contains(launch, tc.want) {
				t.Errorf("no %q in:\n%s", tc.want, launch)
			}
		})
	}
}
