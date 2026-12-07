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

// putSettings changes settings at run time: {"failover": "on"|"quota"|"off"}.
// The key is written into gateway.json, the rest of the file kept as is.
func (g *Gateway) putSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Failover string `json:"failover"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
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
