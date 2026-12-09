package agentd

import (
	"encoding/json"
	"os"
	"path/filepath"

	"paddock/internal/agentcfg"
	"paddock/internal/claudebridge"
)

// claudeCredentialVars are the variables that give Claude Code a
// credential of its own, ahead of its sign-in.
var claudeCredentialVars = []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}

// claudeUnsigned gives a pool session of Claude Code, on a machine where
// Claude Code has no credential of its own, the gateway's token: pointed
// at the gateway only by ANTHROPIC_BASE_URL, a Claude Code that is not
// signed in refuses to start a turn ("needs you to sign in"), though the
// gateway serves the pool's models without one. A credential of its own
// (a sign-in, a key or token in the environment or its settings) is left
// as it is: it takes precedence over the sign-in, and the gateway passes
// a sign-in through for the models the pool does not serve. Both drivers
// take it from the environment; a direct session gets nothing.
func (m *Manager) claudeUnsigned(agent Agent, gateway string, env map[string]string) {
	if !claudeCode(agent) || gateway == "" || m.claudeHasCredential(env) {
		return
	}
	env["ANTHROPIC_AUTH_TOKEN"] = gatewayKey
}

// claudeHasCredential says whether Claude Code, started with env on top
// of the Hub's own environment, has a credential of its own.
func (m *Manager) claudeHasCredential(env map[string]string) bool {
	for _, k := range claudeCredentialVars {
		if env[k] != "" || os.Getenv(k) != "" {
			return true
		}
	}
	dir := env["CLAUDE_CONFIG_DIR"]
	if dir == "" {
		dir = os.Getenv("CLAUDE_CONFIG_DIR")
	}
	settings := agentcfg.Find("claude").Files(agentcfg.System()).Config
	if dir != "" {
		if _, err := claudebridge.ReadInfo(dir); err == nil {
			return true
		}
		settings = filepath.Join(dir, "settings.json")
	} else if m.currentSignIn() != nil {
		return true
	}
	return claudeSettingsCredential(settings)
}

// claudeSettingsCredential says whether Claude Code's settings file gives
// it a credential: an apiKeyHelper or a key or token in its env. Nothing
// else of the file is kept.
func claudeSettingsCredential(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var v struct {
		APIKeyHelper string         `json:"apiKeyHelper"`
		Env          map[string]any `json:"env"`
	}
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	if v.APIKeyHelper != "" {
		return true
	}
	for _, k := range claudeCredentialVars {
		if s, _ := v.Env[k].(string); s != "" {
			return true
		}
	}
	return false
}
