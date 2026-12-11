package agentd

import (
	"context"
	"errors"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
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
// defaults: a request naming one (Pool, Direct, Only) keeps it; otherwise
// the agent's default does (Direct, with Switch held to the vendor's own
// accounts), except that a pool model asked of a direct agent goes through
// the pool (the model pickers offer it only there).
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
	if asked == "" && agentcfg.PoolRef(req.Agent, req.Model) && (req.Direct || req.Only != "" || (!req.Pool && v.Direct)) {
		// The default's model is the pool's, but the session does not go
		// through the pool (a default left from before it was set direct):
		// its own sign-in runs it as its own model, or its own default,
		// rather than the default's way being dropped for the pool.
		req.Model = agentcfg.OwnModel(req.Agent, req.Model)
	}
	if !req.Pool && !req.Direct && req.Only == "" {
		switch {
		case !v.Direct || agentcfg.PoolRef(req.Agent, req.Model):
			req.Pool = true
		case v.Switch && agentcfg.SwitchKind(req.Agent) != "":
			req.Only = agentcfg.SwitchKind(req.Agent)
		default:
			req.Direct = true
		}
	}
	if req.Only != "" {
		req.Pool, req.Direct = false, false
	} else if req.Pool {
		req.Direct = false
	}
	if req.Driver == "" {
		req.Driver = v.Driver
	}
	if req.Settings == nil && !v.Settings.IsZero() {
		st := v.Settings
		req.Settings = &st
	}
	if req.Node == "" && v.Device != "" && m.router() != nil {
		req.Node = v.Device
	}
	return req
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
