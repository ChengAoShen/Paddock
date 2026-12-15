package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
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
		if err := setJSONKeyLocked(path, "providers", append(file.Providers, raw)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.pmu.Lock()
	g.providers = append(slices.Clip(g.providers), p)
	g.byID[id] = p
	g.keyed[id] = true
	g.pmu.Unlock()
	g.poolChanged()
	g.log.Info("provider added", "id", id, "name", pre.Name, "plan", req.Plan, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
}

func (g *Gateway) isKeyed(id string) bool {
	g.pmu.RLock()
	defer g.pmu.RUnlock()
	return g.keyed[id]
}

// editProviders rewrites gateway.json's "providers", fn changing the one
// with id; it reports whether that one was there. The caller holds settingsFileMu.
func editProviders(id string, fn func(*config.Provider) bool) (bool, error) {
	path := SettingsPath()
	if path == "" {
		return true, nil
	}
	var file struct {
		Providers []json.RawMessage `json:"providers"`
	}
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &file); err != nil {
			return false, err
		}
	}
	found := false
	var out []json.RawMessage
	for _, raw := range file.Providers {
		var pc config.Provider
		if json.Unmarshal(raw, &pc) == nil && pc.ID == id {
			found = true
			if !fn(&pc) {
				continue
			}
			raw, _ = json.Marshal(pc)
		}
		out = append(out, raw)
	}
	if !found {
		return false, nil
	}
	if out == nil {
		out = []json.RawMessage{}
	}
	return true, setJSONKeyLocked(path, "providers", out)
}

// setProviderKey replaces a keyed provider's key (PUT /paddock/providers/{id}).
func (g *Gateway) setProviderKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Key) == "" {
		http.Error(w, "an API key is needed", http.StatusBadRequest)
		return
	}
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	if !g.isKeyed(id) {
		http.Error(w, "no provider "+id+" Paddock can edit", http.StatusNotFound)
		return
	}
	var pc config.Provider
	found, err := editProviders(id, func(c *config.Provider) bool {
		c.Keys = []string{strings.TrimSpace(req.Key)}
		pc = *c
		return true
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !found {
		http.Error(w, "provider "+id+" is not in gateway.json", http.StatusNotFound)
		return
	}
	p, err := providers.NewKeyProvider(pc)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	g.pmu.Lock()
	for i, x := range g.providers {
		if x.ID() == id {
			ps := slices.Clone(g.providers)
			ps[i] = p
			g.providers = ps
		}
	}
	g.byID[id] = p
	g.pmu.Unlock()
	if err := g.dropGoneLocked(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	g.log.Info("provider key replaced", "id", id, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
}

// removeProvider drops a keyed provider (DELETE /paddock/providers/{id}).
func (g *Gateway) removeProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	if !g.isKeyed(id) {
		http.Error(w, "no provider "+id+" Paddock can remove", http.StatusNotFound)
		return
	}
	if _, err := editProviders(id, func(*config.Provider) bool { return false }); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	g.pmu.Lock()
	g.providers = slices.DeleteFunc(slices.Clone(g.providers), func(p providers.Provider) bool { return p.ID() == id })
	delete(g.byID, id)
	delete(g.keyed, id)
	g.pmu.Unlock()
	if err := g.dropAccountPrefsLocked(id, ""); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := g.dropSlotsOf(id, ""); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	g.poolChanged()
	g.log.Info("provider removed", "id", id, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// removeAccount signs out of an account Paddock signed in to: it leaves
// the pool and its home is deleted (DELETE /paddock/accounts/{provider}/{account}).
func (g *Gateway) removeAccount(w http.ResponseWriter, r *http.Request) {
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	p := g.provider(r.PathValue("provider"))
	ar, ok := p.(providers.AccountRemover)
	if p == nil || !ok {
		http.Error(w, "no such provider", http.StatusNotFound)
		return
	}
	acct := r.PathValue("account")
	if !providers.IsManagedHome(config.Home(), ar.AccountHome(acct)) {
		http.Error(w, "only accounts signed in through Paddock can be removed here", http.StatusBadRequest)
		return
	}
	// The same person signed in twice through Paddock: every such home
	// goes (the agent's own default home stays, and so does the account
	// when it is signed in there).
	var homes []string
	if hl, ok := p.(providers.HomesLister); ok {
		homes = hl.AccountHomes(acct)
	}
	home, ok := ar.RemoveAccount(acct)
	if !ok {
		http.Error(w, "no such account", http.StatusNotFound)
		return
	}
	if len(homes) == 0 {
		homes = []string{home}
	}
	for _, h := range homes {
		if !providers.IsManagedHome(config.Home(), h) {
			continue
		}
		if err := os.RemoveAll(h); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if !g.hasAccount(acctKey(p.ID(), acct)) {
		if err := g.dropAccountPrefsLocked(p.ID(), acct); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := g.dropSlotsOf(p.ID(), acct); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	g.poolChanged()
	g.log.Info("account removed", "provider", p.ID(), "account", acct, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// requester names who asked: a paired device, as the Hub's device link
// says (remote.Server sets these headers on what it passes on, replacing
// any the device sent), or this machine.
func requester(r *http.Request) string {
	id := r.Header.Get("X-Paddock-Device")
	if id == "" {
		return "this machine"
	}
	name, err := url.QueryUnescape(r.Header.Get("X-Paddock-Device-Name"))
	if err != nil || name == "" {
		return "device " + id
	}
	return "device " + id + " (" + name + ")"
}
