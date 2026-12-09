package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"paddock/internal/agentcfg"
	"paddock/internal/codexcat"
	"paddock/internal/modelinfo"
)

// codexCatalogFile is where a pool session of Codex finds its model
// catalog, in the session's folder.
const codexCatalogFile = "codex-models.json"

// fetchModels is how the Hub asks the gateway what it lists (a variable
// for the tests, which must never ask the owner's own gateway).
var fetchModels = modelinfo.Fetch

// poolFacts tells a pool session of Claude Code or Codex what the pool's
// models are (their windows, efforts), each in the way the program takes
// it, as the session starts (and again at every restart or resume): the
// programs read them only then, so a model that joins the pool later is
// told at the session's next start. A direct session, or a gateway that
// cannot be asked, keeps the program as it is.
//
//   - Codex: a catalog of the pool's models and groups (codexcat) as
//     model_catalog_json, so it does not run them on fallback metadata.
//   - Claude Code: the window it takes a model it does not know for, and
//     each model's own auto-compact window (agentcfg.ClaudeFacts).
//
// It reports whether the agent's model list is now the pool's: Codex's
// built-in driver lists the app-server's models, which the catalog
// replaces (the adapter's app-server keeps Codex's own; the catalog goes
// to its thread alone). Such a list is not Codex's own to remember
// (noteReported): a direct session would offer group/auto.
func (m *Manager) poolFacts(l *agentcfg.Launch, meta Meta, gateway string, env map[string]string) bool {
	if gateway == "" || (meta.Agent != "codex" && meta.Agent != "claude") {
		return false
	}
	models, err := fetchModels(context.Background(), gateway)
	if err != nil || len(models) == 0 {
		return false
	}
	if meta.Agent == "claude" {
		l.Over(meta.Agent, meta.Driver, agentcfg.ClaudeFacts(models, meta.Model))
		return false
	}
	path, ok := m.codexCatalog(models, meta, l.Env, env)
	if !ok {
		return false
	}
	l.Over(meta.Agent, meta.Driver, agentcfg.Overrides{Codex: map[string]any{"model_catalog_json": path}})
	return meta.Driver == "native"
}

// codexCatalog writes the catalog of models for a session of Codex in its
// folder, and answers its path; envs are where the session's Codex
// binary and home are named.
func (m *Manager) codexCatalog(models []modelinfo.Listed, meta Meta, envs ...map[string]string) (string, bool) {
	if meta.Model != "" && meta.Model != "default" && !hasModel(models, meta.Model) {
		models = append(models, codexcat.Model{ID: meta.Model})
	}
	look := func(k string) string {
		for _, e := range envs {
			if v := e[k]; v != "" {
				return v
			}
		}
		return os.Getenv(k)
	}
	bin := look("PADDOCK_CODEX_BIN") // the built-in driver's
	if bin == "" {
		bin = look("CODEX_PATH") // the adapter's
	}
	home := look("CODEX_HOME")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".codex")
	}
	path := filepath.Join(m.store.Dir(meta.ID), codexCatalogFile)
	if os.WriteFile(path, codexcat.Catalog(models, codexcat.ReadOwn(bin, home)), 0o600) != nil {
		return "", false
	}
	return path, true
}

// termFacts are args, the command line of a program's own interface in
// terminal mode, telling it what the pool's models are as poolFacts tells
// it over ACP: Codex's catalog as -c model_catalog_json, Claude Code's
// windows in its --settings (env holds the program's own environment).
func (m *Manager) termFacts(args []string, meta Meta, gateway string, env map[string]string) []string {
	if gateway == "" || (meta.Agent != "codex" && meta.Agent != "claude") {
		return args
	}
	models, err := fetchModels(context.Background(), gateway)
	if err != nil || len(models) == 0 {
		return args
	}
	if meta.Agent == "claude" {
		o := agentcfg.ClaudeFacts(models, meta.Model)
		if o.IsZero() {
			return args
		}
		return agentcfg.WithSettings(args, o.Claude())
	}
	path, ok := m.codexCatalog(models, meta, env)
	if !ok {
		return args
	}
	q, _ := json.Marshal(path) // a JSON string is a TOML one
	return append(args, "-c", "model_catalog_json="+string(q))
}

func hasModel(ms []modelinfo.Listed, id string) bool {
	for _, m := range ms {
		if m.ID == id {
			return true
		}
	}
	return false
}
