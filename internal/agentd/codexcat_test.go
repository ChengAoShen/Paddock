package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A pool session of Codex is started with a catalog of the pool's models
// and groups (model_catalog_json), written in the session's folder from
// the gateway's list; a direct one is left as it is.
func TestCodexPoolCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home) // Codex's own list: one model
	t.Setenv("CODEX_CONFIG", "")
	cache := `{"models":[{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","context_window":272000,"base_instructions":"own"}]}`
	if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"object":"list","data":[
			{"id":"claude/claude-opus-5-5","context_window":1000000,"reasoning_efforts":["low","high"]},
			{"id":"codex/gpt-6-luna"},
			{"id":"group/auto","members":["claude/claude-opus-5-5","codex/gpt-6-luna"]}]}`))
	}))
	t.Cleanup(gw.Close)
	m := fakeAs(t, "codex", "")
	m.opts.Gateway = gw.URL

	run := func(direct bool) (string, string) {
		ctx := context.Background()
		model := "group/auto"
		if direct {
			model = ""
		}
		meta, err := m.Create(ctx, CreateRequest{Agent: "codex", Dir: t.TempDir(), Model: model, Direct: direct, Pool: !direct})
		if err != nil {
			t.Fatal(err)
		}
		ch, _ := m.Events(ctx, meta.ID, 0)
		nextEvent(t, ch, isKind(EventReady))
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "launch CODEX_CONFIG"}); err != nil {
			t.Fatal(err)
		}
		return meta.ID, until(t, m, ch, "", isKind(EventTurnEnd))
	}

	id, pool := run(false)
	path := filepath.Join(m.store.Dir(id), codexCatalogFile)
	if !strings.Contains(pool, `"model_catalog_json":"`+path+`"`) {
		t.Fatalf("pool session launched without the catalog:\n%s", pool)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, e := range c.Models {
		got[e["slug"].(string)], _ = e["context_window"].(float64)
	}
	if got["group/auto"] != 272000 || got["gpt-6-luna"] != 272000 || got["claude/claude-opus-5-5"] != 1000000 || len(got) != 3 {
		t.Errorf("catalog windows %v", got)
	}

	if _, direct := run(true); strings.Contains(direct, "model_catalog_json") {
		t.Errorf("direct session given a catalog:\n%s", direct)
	}
}
