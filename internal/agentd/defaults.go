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
// default device when none is given (only where other machines can be
// reached: a node never places sessions elsewhere).
func (m *Manager) fillDefaults(req CreateRequest) CreateRequest {
	d, err := m.Defaults()
	if err != nil || len(d) == 0 {
		return req
	}
	req.Model, req.Mode, req.Effort = d.Fill(req.Agent, req.Model, req.Mode, req.Effort)
	v := d[req.Agent]
	if v.Direct {
		req.Direct = true
	}
	if req.Driver == "" {
		req.Driver = v.Driver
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
	for _, o := range c.ConfigOptions(sid) {
		id := strings.ToLower(o.ID)
		if o.Category == "thought_level" || strings.Contains(id, "effort") || strings.Contains(id, "reasoning") || strings.Contains(id, "thought") {
			return c.SetConfigOption(ctx, sid, o.ID, effort)
		}
	}
	return errors.New("the agent has no effort setting")
}
