package sample

import (
	"context"
	"errors"
	"slices"
	"time"

	"paddock/app/client"
)

// The sample's installs take one poll: the first status says done and the
// machine has the program.
func (m *Mock) InstallAgentOn(ctx context.Context, device, agent string) (*client.AgentInstall, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.device(device)
	if d == nil {
		return nil, errors.New("no machine " + device)
	}
	if !d.Online {
		return nil, errors.New("node " + d.Name + " is offline")
	}
	cmd := ""
	for _, p := range m.st.ws.Programs {
		if p.ID == agent {
			cmd = p.Install
		}
	}
	if cmd == "" {
		return nil, errors.New("no installer known for " + agent)
	}
	return &client.AgentInstall{Agent: agent, Via: "npm", Cmd: cmd, Running: true, Log: "$ " + cmd + "\n", Started: time.Now()}, nil
}

func (m *Mock) AgentInstallStatusOn(ctx context.Context, device, agent string) (*client.AgentInstall, error) {
	m.mu.Lock()
	d := m.device(device)
	if d == nil {
		m.mu.Unlock()
		return nil, errors.New("no machine " + device)
	}
	found := false
	for i := range d.Installs {
		if d.Installs[i].ID == agent {
			d.Installs[i].Installed, d.Installs[i].Version, found = true, "1.0.0", true
		}
	}
	if !found {
		d.Installs = append(d.Installs, client.DeviceProgram{ID: agent, Installed: true, Version: "1.0.0"})
	}
	if !slices.Contains(d.Programs, agent) {
		d.Programs = append(d.Programs, agent)
	}
	if d.Kind == "hub" {
		for i := range m.st.ws.Programs {
			if p := &m.st.ws.Programs[i]; p.ID == agent {
				p.Installed, p.Version, p.Wiring = true, "1.0.0", "gateway"
			}
		}
	}
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return &client.AgentInstall{Agent: agent, Via: "npm", OK: true, Log: "installed\n", Started: time.Now()}, nil
}

// device is the sample's machine by Device.ID ("": the Hub). Call it with
// m.mu held.
func (m *Mock) device(id string) *client.Device {
	for i := range m.st.ws.Devices {
		d := &m.st.ws.Devices[i]
		if d.ID == id || (client.DeviceNode(id) == "" && d.Kind == "hub") {
			return d
		}
	}
	return nil
}
