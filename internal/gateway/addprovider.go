package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"

	"paddock/internal/config"
	"paddock/internal/providers"
)

// Adding a coding plan or an API key from the app: a preset (`paddock
// presets`), one of its plans and a key. The provider joins the running
// gateway and gateway.json's "providers".
//
//	GET  /paddock/presets                                   -> []providers.Preset
//	POST /paddock/providers {"preset","plan","key","id"?}   -> {"id": …}

func (g *Gateway) listPresets(w http.ResponseWriter, r *http.Request) {
	var out []providers.Preset
	for _, p := range providers.Presets {
		if p.Subscription {
			continue // signed in through its own CLI: found on its own
		}
		out = append(out, p)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (g *Gateway) addProvider(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset string `json:"preset"`
		Plan   string `json:"plan"`
		Key    string `json:"key"`
		ID     string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	pre, ok := providers.PresetByID(req.Preset)
	if !ok || pre.Subscription {
		http.Error(w, "unknown preset "+req.Preset, http.StatusBadRequest)
		return
	}
	if _, ok := pre.PlanByID(req.Plan); !ok {
		http.Error(w, "unknown plan "+req.Plan, http.StatusBadRequest)
		return
	}
	key := strings.TrimSpace(req.Key)
	if key == "" && !pre.NoKey {
		http.Error(w, "an API key is needed", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = pre.ID
		if req.Plan != "" && len(pre.Plans) > 1 {
			id += "-" + req.Plan
		}
	}
	base := id
	for n := 2; g.provider(id) != nil; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	pc := config.Provider{ID: id, Preset: pre.ID, Plan: req.Plan}
	if key != "" {
		pc.Keys = []string{key}
	}
	p, err := providers.NewKeyProvider(pc)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if path := SettingsPath(); path != "" {
		var file struct {
			Providers []json.RawMessage `json:"providers"`
		}
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			if err := json.Unmarshal(b, &file); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		raw, _ := json.Marshal(pc)
		if err := setJSONKey(path, "providers", append(file.Providers, raw)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.pmu.Lock()
	g.providers = append(slices.Clip(g.providers), p)
	g.byID[id] = p
	g.pmu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
}
