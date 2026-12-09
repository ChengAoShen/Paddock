package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/codexcat"
)

// codexCatalogFile is where a pool session of Codex finds its model
// catalog, in the session's folder.
const codexCatalogFile = "codex-models.json"

// codexCatalog starts a pool session of Codex with a catalog of the pool's
// models and groups (codexcat), so Codex knows their windows and efforts
// instead of running them on fallback metadata. It is written as the
// session starts (and again at every restart or resume): Codex reads it
// only then, so a model that joins the pool later runs on fallback
// metadata until the session restarts, and a group keeps the window it had
// at the start. A direct session, or a gateway that cannot be asked, keeps
// Codex as it is.
//
// It reports whether the agent's model list is now the pool's: the
// built-in driver lists the app-server's models, which the catalog
// replaces (the adapter's app-server keeps Codex's own; the catalog goes
// to its thread alone). Such a list is not Codex's own to remember
// (noteReported): a direct session would offer group/auto.
func (m *Manager) codexCatalog(l *agentcfg.Launch, meta Meta, gateway string, env map[string]string) bool {
	if meta.Agent != "codex" || gateway == "" {
		return false
	}
	models, ok := gatewayModels(context.Background(), gateway)
	if !ok || len(models) == 0 {
		return false
	}
	if meta.Model != "" && meta.Model != "default" && !hasModel(models, meta.Model) {
		models = append(models, codexcat.Model{ID: meta.Model})
	}
	look := func(k string) string {
		for _, e := range []map[string]string{l.Env, env} {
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
		return false
	}
	l.Over(meta.Agent, meta.Driver, agentcfg.Overrides{Codex: map[string]any{"model_catalog_json": path}})
	return meta.Driver == "native"
}

// gatewayModels are the models and groups the gateway lists now.
func gatewayModels(ctx context.Context, gateway string) ([]codexcat.Model, bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", gateway+"/v1/models", nil)
	if err != nil {
		return nil, false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	var list struct {
		Data []codexcat.Model `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&list) != nil {
		return nil, false
	}
	return list.Data, true
}

func hasModel(ms []codexcat.Model, id string) bool {
	for _, m := range ms {
		if m.ID == id {
			return true
		}
	}
	return false
}
