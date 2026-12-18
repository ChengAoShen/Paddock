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

// Follow makes req, a session made from another one (a fork, handoff,
// split, continue, a team's worker), reach its models the way that one
// does: through the pool (gateway without only) or direct. Claude Code
// and Codex always go through the pool (0.0.23). A request that names a
// way already keeps it, and one asking for a model only the pool serves
// goes through the pool. With neither (gateway false and only empty
// meaning "not known"), use FollowMeta or leave the agent's default to
// decide.
func (req *CreateRequest) Follow(gateway bool, only string) {
	if agentcfg.AlwaysPool(req.Agent) {
		// Claude Code and Codex always go through the pool (0.0.23): one
		// made from a direct session goes through the pool too, and an
		// older request's Direct is dropped.
		if req.Only == "" {
			req.Pool, req.Direct = true, false
		}
		return
	}
	if req.Pool || req.Direct || req.Only != "" {
		return
	}
	if gateway && only == "" || agentcfg.Borrowed(req.Agent, req.Model) {
		req.Pool = true
	} else {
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
const gatewayKey = agentcfg.GatewayKey

// AgentSetup is how an agent is set up.
type AgentSetup struct {
	Agent string `json:"agent"`
	// Mode is "pool" (through the gateway) or "direct" (its own sign-in).
	Mode  string `json:"mode"`
	Model string `json:"model,omitempty"` // the default model
	// Switch is no longer used (0.0.22: a direct session moved between
	// its vendor's accounts by itself).
	Switch bool `json:"switch,omitempty"`
	// Wireable: Paddock can point the agent's own config at the gateway;
	// Wired: it has (and can put the config back).
	Wireable bool `json:"wireable"`
	Wired    bool `json:"wired"`
	// Gateway: the agent's own config points at the gateway now.
	Gateway bool `json:"gateway"`
	// Restore is whether Paddock's wiring of the agent's config can be put
	// back (0.0.23, set when there is one): "safe" (every file as Paddock
	// left it: the originals come back), "changed" (a file changed since:
	// only Paddock's keys would go back) or "incomplete" (Paddock's record
	// lacks a copy: it can't tell). Paddock puts a wiring back by itself
	// only when safe; otherwise the page offers 恢复 (mode "restore").
	Restore string `json:"restore,omitempty"`
	// Note says what Paddock can't do for this agent (wire it by hand…).
	Note    string   `json:"note,omitempty"`
	Changes []string `json:"changes,omitempty"` // what the last setup changed
}

// unwired refuses a session of agent a through the pool (pool) when a
// reaches its models only through its own config and that config is not
// wired to the gateway: the program would run on the provider its config
// names, which nobody chose here (OpenCode on its own hosted free model,
// the prompt sent to OpenCode's service). A session made direct on
// purpose, an agent the launch wires (Claude Code, Codex, an agent with
// GatewayEnv) and one Paddock knows no wiring for go on.
func (m *Manager) unwired(a Agent, pool bool) error {
	if !pool || agentcfg.LaunchWired(a.ID) || len(a.GatewayEnv) > 0 {
		return nil
	}
	c := agentcfg.Find(a.ID)
	if c == nil || agentcfg.LaunchWired(c.ID) || !c.Wireable() || agentcfg.StatusOf(m.defaultsEnv(), c, m.opts.Gateway).State.Gateway {
		return nil
	}
	return badRequest(fmt.Errorf("%s is not wired to the quota pool yet: wire it on the Agent programs page, or choose its own sign-in", a.Name))
}

// wiredPoolModel returns the model a config-wired program actually runs
// through the gateway, when it cannot take an arbitrary per-session pool
// model. That way a session or delegation records the model that really
// runs instead of a mismatched model asked for in the request.
func (m *Manager) wiredPoolModel(a Agent, pool bool) string {
	if !pool || agentcfg.LaunchWired(a.ID) || len(a.GatewayEnv) > 0 || agentcfg.TakesPoolModels(a.ID) {
		return ""
	}
	c := agentcfg.Find(a.ID)
	if c == nil || agentcfg.LaunchWired(c.ID) || !c.Wireable() {
		return ""
	}
	st := agentcfg.StatusOf(m.defaultsEnv(), c, m.opts.Gateway)
	if !st.State.Gateway {
		return ""
	}
	if st.State.Model != "" {
		return st.State.Model
	}
	if st.Wired != nil && st.Wired.Gateway {
		return st.Wired.Model
	}
	return ""
}

// Setup reports how agent id is set up.
func (m *Manager) Setup(id string) (AgentSetup, error) {
	d, err := m.Defaults()
	if err != nil {
		return AgentSetup{}, err
	}
	v := d[id]
	s := AgentSetup{Agent: id, Mode: "pool", Model: v.Model}
	if v.Direct && !agentcfg.LaunchWired(id) {
		s.Mode = "direct" // Claude Code and Codex always go through the pool (0.0.23)
	}
	if a := agentcfg.Find(id); a != nil && !agentcfg.LaunchWired(id) {
		st := agentcfg.StatusOf(m.defaultsEnv(), a, m.opts.Gateway)
		s.Wireable = a.Wireable()
		s.Wired = st.Wired != nil
		s.Gateway = st.State.Gateway
		s.Note = a.Note
		if s.Wired {
			s.Restore = agentcfg.UndoStateOf(m.defaultsEnv(), a)
		}
	}
	return s, nil
}

// SetUp sets agent id up for mode with model (pool: required unless the
// default already names one). Claude Code and Codex always go through the
// pool (0.0.23): "direct" for them, sent by older apps, changes no way.
// For a program wired through its own config, "direct" puts Paddock's
// wiring back only when that is safe (agentcfg.RestoreIfSafe; otherwise
// the files are left alone and Restore says why), and "restore" is the
// person's 恢复: put back whatever state it is in (a changed file gets
// only Paddock's keys back), the program then on its own sign-in.
func (m *Manager) SetUp(id, mode, model string) (AgentSetup, error) {
	if mode != "pool" && mode != "direct" && mode != "restore" {
		return AgentSetup{}, badRequest(errors.New(`mode is "pool", "direct" or "restore"`))
	}
	d, err := m.Defaults()
	if err != nil {
		return AgentSetup{}, err
	}
	v := d[id]
	if model != "" {
		v.Model = model
	}
	if agentcfg.AlwaysPool(id) {
		mode = "pool"
	}
	v.Direct, v.Pool = mode != "pool", mode == "pool"
	v.Switch = false // not used since 0.0.22 (a request's "switch" is ignored)
	if v.Direct && agentcfg.PoolRef(id, v.Model) {
		// Left from the pool: the agent's own sign-in cannot run it.
		v.Model = agentcfg.OwnModel(id, v.Model)
	}
	if _, err := m.SetDefault(id, v); err != nil {
		return AgentSetup{}, err
	}
	var changes []agentcfg.Change
	if a := agentcfg.Find(id); a != nil && !agentcfg.LaunchWired(id) && a.Wireable() {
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
		} else if man, _ := agentcfg.LoadManifest(e, a.ID); man != nil && mode == "restore" {
			changes, err = agentcfg.Restore(e, a, false, false)
		} else if man != nil {
			changes, _, err = agentcfg.RestoreIfSafe(e, a, false)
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

// undoUnchosenWiring puts back, as agentd starts, Paddock's wiring of a
// program whose default is its own sign-in (Default.Direct: the person
// chose direct) while its config still points at the gateway, only when
// that is safe (complete record, files as Paddock left them). Anything
// else is left alone; the Agent programs page shows the state (Setup's
// Restore) with 恢复. Every wiring an earlier Paddock made came from the
// person's Set up or `paddock default`/`agents use` (git history of
// wire.go and setup.go): none is undone only because the defaults
// changed in 0.0.23.
func (m *Manager) undoUnchosenWiring() {
	d, err := m.Defaults()
	if err != nil {
		return
	}
	e := m.defaultsEnv()
	for _, id := range d.IDs() {
		v := d[id]
		a := agentcfg.Find(id)
		if a == nil || agentcfg.LaunchWired(id) || !a.Wireable() || !v.Direct || v.Pool {
			continue
		}
		man, _ := agentcfg.LoadManifest(e, a.ID)
		if man == nil || !man.Gateway {
			continue
		}
		ch, st, err := agentcfg.RestoreIfSafe(e, a, false)
		switch {
		case err != nil:
			m.log.Warn("putting back a wiring", "agent", id, "err", err)
		case st == agentcfg.UndoSafe:
			m.log.Info("put back a wiring the person had left", "agent", id, "files", len(ch))
		default:
			m.log.Info("a wiring left as it is", "agent", id, "state", st)
		}
	}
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
			// Switch is still sent by apps before 0.0.22; ignored.
			Switch *bool `json:"switch"`
		}
		if !decode(w, r, &req) {
			return
		}
		s, err := m.SetUp(r.PathValue("id"), strings.TrimSpace(req.Mode), strings.TrimSpace(req.Model))
		reply(w, s, err)
	})
}
