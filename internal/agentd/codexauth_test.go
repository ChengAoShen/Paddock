package agentd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A pool session of the Codex adapter on a machine where Codex is not
// signed in gets the gateway as a provider of its own; a signed-in one,
// or one with a key, keeps Codex's own provider.
func TestCodexUnsigned(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("CODEX_API_KEY", "")
	home := t.TempDir()
	meta := Meta{ID: "s1", Agent: "codex"}
	env := map[string]string{"CODEX_HOME": home, "CODEX_CONFIG": `{"openai_base_url":"http://gw/s/s1/v1","model":"fake/x"}`}
	codexUnsigned(meta, "http://gw", env)
	var cfg struct {
		Model          string `json:"model"`
		ModelProvider  string `json:"model_provider"`
		ModelProviders map[string]struct {
			BaseURL string `json:"base_url"`
			WireAPI string `json:"wire_api"`
		} `json:"model_providers"`
	}
	if err := json.Unmarshal([]byte(env["CODEX_CONFIG"]), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Model != "fake/x" || cfg.ModelProvider != "paddock" || cfg.ModelProviders["paddock"].BaseURL != "http://gw/s/s1/v1" || cfg.ModelProviders["paddock"].WireAPI != "responses" {
		t.Fatalf("unsigned: %s", env["CODEX_CONFIG"])
	}
	for name, tc := range map[string]struct {
		meta Meta
		gw   string
		env  map[string]string
	}{
		"native": {Meta{ID: "s1", Agent: "codex", Driver: "native"}, "http://gw", map[string]string{"CODEX_HOME": home}},
		"direct": {meta, "", map[string]string{"CODEX_HOME": home}},
		"key":    {meta, "http://gw", map[string]string{"CODEX_HOME": home, "OPENAI_API_KEY": "k"}},
		"claude": {Meta{ID: "s1", Agent: "claude"}, "http://gw", map[string]string{"CODEX_HOME": home}},
		"signed": {meta, "http://gw", map[string]string{"CODEX_HOME": signedHome(t)}},
	} {
		tc.env["CODEX_CONFIG"] = `{"openai_base_url":"x"}`
		codexUnsigned(tc.meta, tc.gw, tc.env)
		if tc.env["CODEX_CONFIG"] != `{"openai_base_url":"x"}` {
			t.Errorf("%s: %s", name, tc.env["CODEX_CONFIG"])
		}
	}
}

func signedHome(t *testing.T) string {
	h := t.TempDir()
	if err := os.WriteFile(filepath.Join(h, "auth.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return h
}
