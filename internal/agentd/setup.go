package agentd

import (
	"errors"
	"net/http"
	"strings"

	"paddock/internal/agentcfg"
)

// Setting an agent up (the Agent programs page, after one-click install):
// through the quota pool or direct to its own subscription. The choice is
// the agent's default (what Paddock's sessions use) and, for an agent that
// reads its endpoint from its own config files, that config too: pointed
// at the gateway (backed up first) or put back as it was. Claude Code and
// Codex take the gateway from Paddock at launch, so only the default
// changes for them.
//
//	GET  /v1/agents/{id}/setup               -> AgentSetup
//	POST /v1/agents/{id}/setup {"mode": "pool"|"direct", "model": "group/coding"} -> AgentSetup

// gatewayKey is the token agents send the gateway.
const gatewayKey = "paddock"

// AgentSetup is how an agent is set up.
type AgentSetup struct {
	Agent string `json:"agent"`
	// Mode is "pool" (through the gateway) or "direct" (its own sign-in).
	Mode  string `json:"mode"`
	Model string `json:"model,omitempty"` // the default model
	// Wireable: Paddock can point the agent's own config at the gateway;
	// Wired: it has (and can put the config back).
	Wireable bool `json:"wireable"`
	Wired    bool `json:"wired"`
	// Gateway: the agent's own config points at the gateway now.
	Gateway bool `json:"gateway"`
	// Note says what Paddock can't do for this agent (wire it by hand…).
	Note    string   `json:"note,omitempty"`
	Changes []string `json:"changes,omitempty"` // what the last setup changed
}

// launchWired agents get the gateway from Paddock when it starts them:
// their config files need no change.
var launchWired = map[string]bool{"claude": true, "codex": true}

// Setup reports how agent id is set up.
func (m *Manager) Setup(id string) (AgentSetup, error) {
	d, err := m.Defaults()
	if err != nil {
		return AgentSetup{}, err
	}
	v := d[id]
	s := AgentSetup{Agent: id, Mode: "pool", Model: v.Model}
	if v.Direct {
		s.Mode = "direct"
	}
	if a := agentcfg.Find(catalogID(id)); a != nil && !launchWired[id] {
		st := agentcfg.StatusOf(m.defaultsEnv(), a, m.opts.Gateway)
		s.Wireable = a.Wireable()
		s.Wired = st.Wired != nil
		s.Gateway = st.State.Gateway
		s.Note = a.Note
	}
	return s, nil
}

// SetUp sets agent id up for mode with model (pool: required unless the
// default already names one).
func (m *Manager) SetUp(id, mode, model string) (AgentSetup, error) {
	if mode != "pool" && mode != "direct" {
		return AgentSetup{}, badRequest(errors.New(`mode is "pool" or "direct"`))
	}
	d, err := m.Defaults()
	if err != nil {
		return AgentSetup{}, err
	}
	v := d[id]
	if model != "" {
		v.Model = model
	}
	v.Direct = mode == "direct"
	if _, err := m.SetDefault(id, v); err != nil {
		return AgentSetup{}, err
	}
	var changes []agentcfg.Change
	if a := agentcfg.Find(catalogID(id)); a != nil && !launchWired[id] && a.Wireable() {
		e := m.defaultsEnv()
		if mode == "pool" {
			if v.Model == "" {
				return AgentSetup{}, badRequest(errors.New("pick a model of the pool for " + a.Name))
			}
			changes, err = agentcfg.Use(e, a, agentcfg.Target{Model: v.Model, Gateway: true, Base: m.opts.Gateway, Key: gatewayKey}, false)
		} else if man, _ := agentcfg.LoadManifest(e, a.ID); man != nil {
			changes, err = agentcfg.Restore(e, a, false, false)
		}
		if err != nil {
			return AgentSetup{}, err
		}
	}
	s, err := m.Setup(id)
	for _, c := range changes {
		s.Changes = append(s.Changes, c.Path)
	}
	return s, err
}

func (m *Manager) setupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/agents/{id}/setup", func(w http.ResponseWriter, r *http.Request) {
		s, err := m.Setup(r.PathValue("id"))
		reply(w, s, err)
	})
	mux.HandleFunc("POST /v1/agents/{id}/setup", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode  string `json:"mode"`
			Model string `json:"model"`
		}
		if !decode(w, r, &req) {
			return
		}
		s, err := m.SetUp(r.PathValue("id"), strings.TrimSpace(req.Mode), strings.TrimSpace(req.Model))
		reply(w, s, err)
	})
}
