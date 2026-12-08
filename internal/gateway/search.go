package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"paddock/internal/pool"
	"paddock/internal/providers"
)

// Codex's web search (its web.run tool) is no tool of the Responses
// request: Codex asks POST alpha/search under its model provider's base
// URL itself, which through the pool is /v1/alpha/search here. The search
// goes, as it came, to the ChatGPT backend on an account of the pool's
// that serves the model (magpie's codex_search.go does the same). Codex
// takes a failed status as the end of its turn, so a search that can't be
// made is said in the tool's output, which the model reads.
func (g *Gateway) alphaSearch(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r)
	if err != nil {
		writeError(w, providers.Responses, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	var q struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &q) != nil || q.Model == "" {
		writeError(w, providers.Responses, http.StatusBadRequest, "invalid_request_error", "the web search request names no model")
		return
	}
	why := "no ChatGPT (Codex) account in the pool serves " + q.Model
	for _, t := range g.Resolve(r.Context(), q.Model) {
		cp, ok := t.Provider.(*providers.CodexProvider)
		if !ok {
			continue
		}
		for _, a := range cp.Accounts() {
			if a.State.Resting(pool.Now()) {
				continue
			}
			req, err := cp.BuildSearch(r.Context(), a, r, t.Model, body)
			if err != nil {
				why = a.Label + ": " + err.Error()
				continue
			}
			resp, err := cp.Client().Do(req)
			if err != nil {
				why = a.Label + ": " + err.Error()
				continue
			}
			if resp.StatusCode >= 400 {
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				resp.Body.Close()
				why = fmt.Sprintf("%s: %d %s", a.Label, resp.StatusCode, strings.TrimSpace(string(b)))
				continue
			}
			if ct := resp.Header.Get("Content-Type"); ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.WriteHeader(resp.StatusCode)
			_, _ = io.Copy(w, resp.Body)
			resp.Body.Close()
			g.log.Info("web search", "target", t, "account", a.Label)
			return
		}
	}
	g.log.Warn("web search unavailable", "model", q.Model, "why", why)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"encrypted_output": nil,
		"output": "Web search is unavailable through Paddock's pool (" + why + "). Answer without searching, and say so."})
}
