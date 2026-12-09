package agentd

import (
	"context"
	"errors"
	"fmt"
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

// switchKinds are the agents whose own subscriptions the gateway can
// switch between (agentcfg.Default.Switch), by the kind of its provider.
var switchKinds = map[string]string{"claude": "claude", "codex": "codex"}

// poolRef: model is one only the quota pool serves (provider/model,
// group/NAME) for agent id, one whose own sign-in knows bare model ids
// (Claude Code, Codex; other agents name their own models with a slash).
func poolRef(id, model string) bool {
	return switchKinds[id] != "" && strings.Contains(model, "/")
}

// Follow makes req, a session made from another one (a fork, handoff,
// split, continue, a team's worker), reach its models the way that one
// does: through the pool (gateway without only), on its own vendor's
// accounts (only, mapped to req's agent's vendor), or direct. A request
// that names a way already keeps it, and one asking for a model only the
// pool serves goes through the pool. With none of the three (gateway
// false and only empty meaning "not known"), use FollowMeta or leave the
// agent's default to decide.
func (req *CreateRequest) Follow(gateway bool, only string) {
	if req.Pool || req.Direct || req.Only != "" {
		return
	}
	switch {
	case gateway && only == "", poolRef(req.Agent, req.Model):
		req.Pool = true
	case only != "" && switchKinds[req.Agent] != "":
		req.Only = switchKinds[req.Agent]
	default:
		req.Direct = true
	}
}

// FollowMeta is Follow of session meta.
func (req *CreateRequest) FollowMeta(meta Meta) { req.Follow(meta.Gateway, meta.Only) }

// errDirectPool is a direct session asked for a model only the pool has.
func errDirectPool(agent, model string) error {
	return badRequest(fmt.Errorf("%s is a model of the quota pool: a direct session talks to %s's own sign-in, which cannot serve it; pick the agent's own model, or the quota pool", model, agent))
}

// gatewayFor is the gateway URL a session's agent is given: the gateway,
// under /only/<kind> when held to one kind of subscription.
func gatewayFor(base string, meta Meta) string {
	if !meta.Gateway {
		return ""
	}
	if meta.Only != "" {
		return base + "/only/" + meta.Only
	}
	return base
}

// gatewayKey is the token agents send the gateway.
const gatewayKey = "paddock"

// AgentSetup is how an agent is set up.
type AgentSetup struct {
	Agent string `json:"agent"`
	// Mode is "pool" (through the gateway) or "direct" (its own sign-in).
	Mode  string `json:"mode"`
	Model string `json:"model,omitempty"` // the default model
	// Switch: direct, but moving to the next signed-in account of the
	// vendor when one runs out; Switchable: the agent can (Claude Code,
	// Codex).
	Switch     bool `json:"switch,omitempty"`
	Switchable bool `json:"switchable,omitempty"`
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

// unwired refuses a session of agent a through the pool (pool) when a
// reaches its models only through its own config and that config is not
// wired to the gateway: the program would run on the provider its config
// names, which nobody chose here (OpenCode on its own hosted free model,
// the prompt sent to OpenCode's service). A session made direct on
// purpose, an agent the launch wires (Claude Code, Codex, an agent with
// GatewayEnv) and one Paddock knows no wiring for go on.
func (m *Manager) unwired(a Agent, pool bool) error {
	if !pool || launchWired[a.ID] || len(a.GatewayEnv) > 0 {
		return nil
	}
	c := agentcfg.Find(catalogID(a.ID))
	if c == nil || launchWired[RegistryID(c.ID)] || !c.Wireable() || agentcfg.StatusOf(m.defaultsEnv(), c, m.opts.Gateway).State.Gateway {
		return nil
	}
	return badRequest(fmt.Errorf("%s is not wired to the quota pool yet: wire it on the Agent programs page, or choose its own sign-in", a.Name))
}

// Setup reports how agent id is set up.
func (m *Manager) Setup(id string) (AgentSetup, error) {
	d, err := m.Defaults()
	if err != nil {
		return AgentSetup{}, err
	}
	v := d[id]
	s := AgentSetup{Agent: id, Mode: "pool", Model: v.Model, Switchable: switchKinds[id] != ""}
	if v.Direct {
		s.Mode = "direct"
		s.Switch = v.Switch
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
	return m.SetUpSwitch(id, mode, model, nil)
}

// SetUpSwitch is SetUp that also sets Switch (direct only) when sw is
// not nil.
func (m *Manager) SetUpSwitch(id, mode, model string, sw *bool) (AgentSetup, error) {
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
	if sw != nil {
		v.Switch = *sw && switchKinds[id] != ""
	}
	if !v.Direct {
		v.Switch = false
	} else if poolRef(id, v.Model) {
		// Left from the pool: the agent's own sign-in cannot run it.
		v.Model = agentcfg.OwnModel(id, v.Model)
	}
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
			t := agentcfg.Target{Model: v.Model, Gateway: true, Base: m.opts.Gateway, Key: gatewayKey}
			if list, err := fetchModels(context.Background(), m.opts.Gateway); err == nil {
				t.SetPool(list)
			}
			changes, err = agentcfg.Use(e, a, t, false)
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
			Mode   string `json:"mode"`
			Model  string `json:"model"`
			Switch *bool  `json:"switch"`
		}
		if !decode(w, r, &req) {
			return
		}
		s, err := m.SetUpSwitch(r.PathValue("id"), strings.TrimSpace(req.Mode), strings.TrimSpace(req.Model), req.Switch)
		reply(w, s, err)
	})
}
