package agentd

import (
	"context"
	"errors"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/codexcat"
)

// defaultsEnv is agentcfg's view of this agentd's Paddock folder (where
// defaults.json lives).
func (m *Manager) defaultsEnv() agentcfg.Env {
	e := agentcfg.System()
	e.Paddock = m.opts.Home
	return e
}

// Defaults are the per-agent defaults (defaults.json in Home).
func (m *Manager) Defaults() (agentcfg.Defaults, error) {
	return agentcfg.LoadDefaults(m.defaultsEnv())
}

// SetDefault replaces one agent's defaults (an empty Default clears them).
func (m *Manager) SetDefault(agent string, v agentcfg.Default) (agentcfg.Defaults, error) {
	if strings.TrimSpace(agent) == "" {
		return nil, errors.New("no agent")
	}
	d, err := m.Defaults()
	if err != nil {
		return nil, err
	}
	d[agent] = v
	if err := d.Save(m.defaultsEnv()); err != nil {
		return nil, err
	}
	return d, nil
}

// fillDefaults completes a create request from the agent's defaults:
// empty model, mode and effort; Direct when the default says so; the
// working settings when the request has none; the default device when
// none is given (only where other machines can be reached: a node never
// places sessions elsewhere).
//
// The way the session reaches its models is settled here too, once, so a
// node given the request keeps it rather than deciding again from its own
// defaults: Claude Code and Codex (launch-wired) always go through the
// pool unless held to their vendor's accounts (Only); a Direct in the
// defaults or the request is read and dropped (0.0.23: no direct way for
// them). Any other program keeps a request's way (Pool, Direct, Only);
// otherwise it goes direct on its own sign-in unless set up on the pool
// (Default.Pool, or its own config wired to the gateway), and a model only
// the pool serves goes through the pool.
func (m *Manager) fillDefaults(req CreateRequest) CreateRequest {
	req.Agent = CanonicalID(req.Agent)
	d, err := m.Defaults()
	if err != nil {
		d = nil
	}
	if v, ok := d["agy"]; ok && req.Agent == "antigravity" {
		// defaults saved under agentcfg's id for the same program
		if _, have := d["antigravity"]; !have {
			d["antigravity"] = v
		}
	}
	asked := req.Model
	req.Model, req.Mode, req.Effort = d.Fill(req.Agent, req.Model, req.Mode, req.Effort)
	v := d[req.Agent]
	if agentcfg.AlwaysPool(req.Agent) {
		v.Direct, req.Direct = false, false
		if req.Only == "" {
			req.Pool = true
		}
	}
	if asked == "" && agentcfg.PoolRef(req.Agent, req.Model) && (req.Direct || req.Only != "" || (!req.Pool && v.Direct)) {
		// The default's model is the pool's, but the session does not go
		// through the pool (a default left from before it was set direct):
		// its own sign-in runs it as its own model, or its own default,
		// rather than the default's way being dropped for the pool.
		req.Model = agentcfg.OwnModel(req.Agent, req.Model)
	}
	if !req.Pool && !req.Direct && req.Only == "" {
		switch {
		case agentcfg.Borrowed(req.Agent, req.Model):
			req.Pool = true
		case v.Pool && !v.Direct, !v.Direct && m.configWired(req.Agent):
			req.Pool = true
		default:
			req.Direct = true
		}
	}
	if req.Only != "" {
		req.Pool, req.Direct = false, false
	} else if req.Pool {
		req.Direct = false
	}
	if req.Agent == "codex" && !req.Direct && strings.HasPrefix(req.Model, "group/") {
		req.Model = m.codexConcrete(req.Model)
	}
	if req.Agent == "codex" && req.Pool && req.Model == "" {
		// no model asked and none by default: Codex would take the top of
		// the pool's catalog (codexcat puts the groups first, group/auto
		// at priority 1), which is how a Codex session came to run on
		// group/auto with nothing in its config.toml
		req.Model = m.codexConcrete("")
	}
	req.Driver = driverOf(req.Agent, req.Driver)
	if req.Settings == nil && !v.Settings.IsZero() {
		st := v.Settings
		req.Settings = &st
	}
	if req.Node == "" && v.Device != "" && m.router() != nil {
		req.Node = v.Device
	}
	return req
}

// configWired: agent reaches its models through its own config, and that
// config points at the gateway now (set up on the pool: kept so).
func (m *Manager) configWired(agent string) bool {
	if agentcfg.LaunchWired(agent) {
		return false
	}
	c := agentcfg.Find(agent)
	return c != nil && c.Wireable() && agentcfg.StatusOf(m.defaultsEnv(), c, m.opts.Gateway).State.Gateway
}

// DefaultDevice is where new sessions of agent go when nothing says ("" =
// this machine).
func (m *Manager) DefaultDevice(agent string) string {
	if m.router() == nil {
		return ""
	}
	d, _ := m.Defaults()
	return d[agent].Device
}

// setEffort selects a reasoning effort through the agent's session config
// option for it (category thought_level, or an id naming effort).
func setEffort(ctx context.Context, c *acp.Client, sid, effort string) error {
	if o, ok := effortOption(c.ConfigOptions(sid)); ok {
		return c.SetConfigOption(ctx, sid, o.ID, effort)
	}
	return errors.New("the agent has no effort setting")
}

// codexConcrete is the model a session of Codex runs in place of group,
// a group of the pool (the owner's rule: a Codex session never runs on a
// group). Codex knows no group: it runs it on fallback metadata, sends
// every MCP tool's schema in each request, and a group can route it to a
// model whose prompt cache its translated requests never hit (0.0.21
// report). So it takes the pool's newest Codex "sol" model
// (codex/<slug>, the newest by Codex's own catalog), when the pool has it;
// else the group (or "", for none asked) stays.
func (m *Manager) codexConcrete(group string) string {
	if m.opts.Gateway == "" {
		return group
	}
	slug := newestCodexSol()
	if slug == "" {
		return group
	}
	ref := "codex/" + slug
	models, err := fetchModels(context.Background(), m.opts.Gateway)
	if err != nil || !hasModel(models, ref) {
		return group
	}
	if m.log != nil {
		m.log.Info("a Codex session runs on a concrete model, not a group", "asked", group, "model", ref)
	}
	return ref
}

// newestCodexSol is the newest "sol" model of this machine's Codex catalog.
var newestCodexSol = func() string {
	return codexcat.ReadOwn("", programHome("codex", "CODEX_HOME", nil)).Newest("sol")
}
