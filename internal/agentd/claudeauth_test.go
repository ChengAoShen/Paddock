package agentd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A pool session of Claude Code is given the gateway's token, signed in or
// not (a sign-in that ended would fail every turn before a request); a key
// in the environment or a helper in its settings is kept.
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
		name  string
		setup func(t *testing.T, home string)
		want  string
	}{
		{"unsigned", nil, "env ANTHROPIC_AUTH_TOKEN=" + gatewayKey + "\n"},
		{"signed in", func(t *testing.T, home string) {
			write(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"a@example.com","accountUuid":"a1","organizationUuid":"o1"}}`)
		}, "env ANTHROPIC_AUTH_TOKEN=" + gatewayKey + "\n"},
		{"key in env", func(t *testing.T, home string) {
			t.Setenv("ANTHROPIC_API_KEY", "sk-ant-api-x")
		}, "env ANTHROPIC_AUTH_TOKEN=\n"},
		{"helper", func(t *testing.T, home string) {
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
			_, launch := launchOf(t, m, vars)
			if !strings.Contains(launch, tc.want) {
				t.Errorf("no %q in:\n%s", tc.want, launch)
			}
		})
	}
}
