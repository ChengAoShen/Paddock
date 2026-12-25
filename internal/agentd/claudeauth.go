package agentd

import (
	"encoding/json"
	"os"
	"path/filepath"

	"paddock/internal/agentcfg"
)

// claudeCredentialVars are the variables that give Claude Code a
// credential of its own, ahead of its sign-in.
var claudeCredentialVars = []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}

// claudeUnsigned gives a pool session of Claude Code the gateway's token
// unless a key, token or helper of its own is set. Its sign-in (~/.claude)
// does not count: the gateway answers from the pool whoever is signed in
// there, while Claude Code looks at that sign-in before it asks anything,
// and one that ended ("this login reached its time limit and cannot be
// renewed") failed every turn of every pool session with no request sent.
// Both drivers take it from the environment; a direct session gets nothing.
func (m *Manager) claudeUnsigned(agent Agent, gateway string, env map[string]string) {
	if !claudeCode(agent) || gateway == "" || claudeHasCredential(env) {
		return
	}
	env["ANTHROPIC_AUTH_TOKEN"] = gatewayKey
}

// claudeHasCredential says whether Claude Code, started with env on top
// of the Hub's own environment, is given a credential other than its
// sign-in.
func claudeHasCredential(env map[string]string) bool {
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
		settings = filepath.Join(dir, "settings.json")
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
