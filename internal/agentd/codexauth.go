package agentd

import (
	"os"
	"path/filepath"

	"paddock/internal/agentcfg"
)

// codexUnsigned gives a pool session of Codex's ACP adapter, on a machine
// where Codex is not signed in, the gateway as a provider of its own.
// Pointed at the gateway only by openai_base_url, Codex keeps its built-in
// OpenAI provider, which wants a sign-in: session/new answered "auth
// required", and the adapter's first sign-in method, an API key, failed
// with "CODEX_API_KEY or OPENAI_API_KEY is not set" (codex-acp 2.13.0
// with Codex 0.172.0). A custom provider needs none, and the gateway
// serves it from the pool. A signed-in Codex is left as it is: its own
// sign-in goes through the gateway like every program's. A placeholder
// key would not do: Codex keeps it as a login in its home.
func codexUnsigned(meta Meta, gateway string, env map[string]string) {
	if meta.Agent != "codex" || meta.Driver == "native" || gateway == "" || codexSignedIn(env) {
		return
	}
	if env["OPENAI_API_KEY"] != "" || env["CODEX_API_KEY"] != "" || os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("CODEX_API_KEY") != "" {
		return // the adapter signs in with that key by itself
	}
	cfg := map[string]any{"model_provider": "paddock", "model_providers": map[string]any{"paddock": map[string]any{
		"name": "Paddock", "base_url": gateway + "/s/" + meta.ID + "/v1", "wire_api": "responses"}}}
	if v, err := agentcfg.MergeJSON(env["CODEX_CONFIG"], cfg); err == nil {
		env["CODEX_CONFIG"] = v
	}
}

// codexSignedIn says whether Codex has a sign-in in its home (auth.json
// is there; it is not read).
func codexSignedIn(env map[string]string) bool {
	_, err := os.Stat(filepath.Join(programHome("codex", "CODEX_HOME", env), "auth.json"))
	return err == nil
}

// programHome is the home folder a session of program id uses: env's
// key (the variable that moves it) when the session sets one, else the
// program's own default on this machine (its config file's folder).
func programHome(id, key string, env map[string]string) string {
	if h := env[key]; h != "" {
		return h
	}
	return filepath.Dir(agentcfg.Find(id).Files(agentcfg.System()).Config)
}
