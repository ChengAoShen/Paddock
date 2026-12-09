package agentd

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/modelinfo"
)

// Tests name the owner's own gateway's address (testGateway) as a pool
// session's gateway; they never ask it what it lists.
func init() {
	fetch := fetchModels
	fetchModels = func(ctx context.Context, base string) ([]modelinfo.Listed, error) {
		for _, p := range []string{":3535", ":3536", ":3537", ":3538"} {
			if strings.Contains(base, p) {
				return nil, errors.New("tests do not ask the owner's gateway")
			}
		}
		return fetch(ctx, base)
	}
}

// fakeModels is a gateway that lists a few models with their facts.
func fakeModels(t *testing.T) string {
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"object":"list","data":[
			{"id":"claude/claude-opus-5-5","context_window":1000000},
			{"id":"codex/gpt-6-luna","context_window":272000},
			{"id":"key/small","context_window":131072},
			{"id":"group/auto","context_window":131072,"members":["claude/claude-opus-5-5","codex/gpt-6-luna","key/small"]}]}`))
	}))
	t.Cleanup(gw.Close)
	return gw.URL
}

// A pool session of Claude Code is told the window it takes the pool's
// other models for, and each one's own, over its own settings; a direct
// one is not.
func TestClaudePoolFacts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	m := claudeFake(t)
	m.opts.Gateway = fakeModels(t)
	_, pool := launchOf(t, m, false, "ARGS")
	for _, want := range []string{`CLAUDE_CODE_MAX_CONTEXT_TOKENS`, `"group/auto":{"autoCompactWindow":131072}`, `"key/small":{"autoCompactWindow":131072}`} {
		if !strings.Contains(pool, want) {
			t.Errorf("pool session without %s:\n%s", want, pool)
		}
	}
	if _, direct := launchOf(t, m, true, "ARGS"); strings.Contains(direct, "CLAUDE_CODE_MAX_CONTEXT_TOKENS") {
		t.Errorf("direct session told the pool's windows:\n%s", direct)
	}
}

// Terminal mode tells each program's own interface as conversation mode
// does: Codex its catalog (-c model_catalog_json), Claude Code its windows
// in its --settings.
func TestTermFacts(t *testing.T) {
	m := fakeAs(t, "codex", "")
	m.opts.Gateway = fakeModels(t)
	gw := m.opts.Gateway
	meta := Meta{ID: "s1", Agent: "codex", Model: "group/auto"}
	if err := os.MkdirAll(m.store.Dir(meta.ID), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	args := m.termFacts([]string{"-m", "group/auto"}, meta, gw, map[string]string{"PADDOCK_CODEX_BIN": "/nonexistent/codex"})
	path := filepath.Join(m.store.Dir(meta.ID), codexCatalogFile)
	if len(args) != 4 || args[2] != "-c" || args[3] != `model_catalog_json="`+path+`"` {
		t.Fatalf("codex args %q", args)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"group/auto"`) {
		t.Errorf("catalog: %v %s", err, b)
	}
	meta.Agent = "claude"
	args = m.termFacts([]string{"--settings", `{"theme":"dark"}`}, meta, gw, nil)
	if len(args) != 2 || !strings.Contains(args[1], `"theme":"dark"`) || !strings.Contains(args[1], `"CLAUDE_CODE_MAX_CONTEXT_TOKENS":"272000"`) {
		t.Errorf("claude args %q", args)
	}
	if got := m.termFacts([]string{"x"}, meta, "", nil); len(got) != 1 {
		t.Errorf("direct: %q", got)
	}
}
