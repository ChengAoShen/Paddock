package gateway

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"paddock/internal/config"
)

// failoverFor is provider id's failover setting: "on", "quota" or "off".
func (g *Gateway) failoverFor(id string) string {
	if v := g.failover[id]; v != "" {
		return v
	}
	return g.globalFailover()
}

// globalFailover is the gateway-wide setting (PUT /paddock/settings may
// change it while requests run).
func (g *Gateway) globalFailover() string {
	if v, _ := g.failoverAll.Load().(string); v != "" {
		return v
	}
	if v := g.cfg.Failover; v != "" {
		return v
	}
	return "on"
}

// SettingsPath is the gateway.json PUT /paddock/settings writes; empty
// keeps changes in memory only.
var SettingsPath = config.Path

// putSettings changes settings at run time, written into gateway.json with
// the rest of the file kept as is:
//
//	{"failover": "on"|"quota"|"off"}
//	{"group": "auto", "tiers": {"light": ref, "standard": ref, "heavy": ref}}
//
// tiers make a group difficulty-routed (made when missing); null or empty
// tiers turn that off, and drop a group left with no models.
func (g *Gateway) putSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Failover string        `json:"failover"`
		Group    string        `json:"group"`
		Tiers    *config.Tiers `json:"tiers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Group != "" {
		g.putTiers(w, req.Group, req.Tiers)
		return
	}
	switch req.Failover {
	case "on", "quota", "off":
	default:
		http.Error(w, "failover is on, quota or off", http.StatusBadRequest)
		return
	}
	if p := SettingsPath(); p != "" {
		if err := setJSONKey(p, "failover", req.Failover); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.failoverAll.Store(req.Failover)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"failover": req.Failover})
}

// putTiers sets or clears a group's difficulty tiers.
func (g *Gateway) putTiers(w http.ResponseWriter, id string, t *config.Tiers) {
	if strings.ContainsAny(id, "/ ") {
		http.Error(w, "bad group id", http.StatusBadRequest)
		return
	}
	if t != nil {
		t.Light, t.Standard, t.Heavy = strings.TrimSpace(t.Light), strings.TrimSpace(t.Standard), strings.TrimSpace(t.Heavy)
		if tierDefault(t) == "" {
			t = nil
		}
	}
	for _, ref := range []string{t.Ref(TierLight), t.Ref(TierStandard), t.Ref(TierHeavy)} {
		if ref == "group/"+id {
			http.Error(w, "a tier cannot name its own group", http.StatusBadRequest)
			return
		}
	}
	// set applies the change to one list of groups.
	set := func(groups []config.Group) []config.Group {
		for i, gr := range groups {
			if gr.ID != id {
				continue
			}
			if gr.Tiers = t; t == nil && len(gr.Models) == 0 {
				return append(groups[:i:i], groups[i+1:]...)
			}
			groups[i] = gr
			return groups
		}
		if t != nil {
			groups = append(groups, config.Group{ID: id, Models: []string{}, Tiers: t})
		}
		return groups
	}
	if p := SettingsPath(); p != "" {
		var file struct {
			Groups []config.Group `json:"groups"`
		}
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			if err := json.Unmarshal(b, &file); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		if err := setJSONKey(p, "groups", set(file.Groups)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.gmu.Lock()
	cur := make([]config.Group, 0, len(g.groups))
	for _, gr := range g.groups {
		cur = append(cur, gr)
	}
	g.groups = map[string]config.Group{}
	for _, gr := range set(cur) {
		g.groups[gr.ID] = gr
	}
	g.gmu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"group": id, "tiers": t})
}

// setJSONKey sets one top-level key of a JSON object file (made when
// missing), keeping every other key.
func setJSONKey(path, key string, v any) error {
	m := map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m[key] = raw
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// mayFailover says whether a failed attempt may move on to another
// account or model, under the provider's setting.
func (g *Gateway) mayFailover(id string, e *attemptErr) bool {
	switch g.failoverFor(id) {
	case "off":
		return false
	case "quota":
		return quotaError(e)
	}
	return true
}

// quotaError: the account is out of quota, out of credit or rate limited.
func quotaError(e *attemptErr) bool {
	if e.status == http.StatusTooManyRequests || e.status == http.StatusPaymentRequired {
		return true
	}
	m := strings.ToLower(e.msg)
	for _, w := range []string{"usage limit", "quota", "rate limit", "insufficient", "credit", "billing"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}
