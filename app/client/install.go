package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// AgentInstall is a one-click install of an agent program (agentd's
// InstallJob).
type AgentInstall struct {
	Agent   string    `json:"agent"`
	Via     string    `json:"via"` // npm | brew | winget | script …
	Cmd     string    `json:"cmd"`
	Running bool      `json:"running"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	Log     string    `json:"log"`
	Started time.Time `json:"started"`
}

// Installer installs agent programs on the Hub.
type Installer interface {
	InstallAgent(ctx context.Context, agent string) (*AgentInstall, error)
	AgentInstallStatus(ctx context.Context, agent string) (*AgentInstall, error)
}

var _ Installer = (*Live)(nil)

func (l *Live) InstallAgent(ctx context.Context, agent string) (*AgentInstall, error) {
	var j AgentInstall
	err := l.agentd.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(agent)+"/install", map[string]any{}, &j)
	return &j, err
}

func (l *Live) AgentInstallStatus(ctx context.Context, agent string) (*AgentInstall, error) {
	var j AgentInstall
	err := l.agentd.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(agent)+"/install", nil, &j)
	if err == nil && !j.Running && j.OK {
		l.notify(Change{Kind: "workspace"}) // the program shows installed
	}
	return &j, err
}

// MachineInstaller installs agent programs on a chosen machine of the
// workspace: device is a Device.ID (the Hub's own, or "", is Installer's
// install; a node's goes through the Hub to that node's agentd). A Hub
// older than the route says ErrOldHub.
type MachineInstaller interface {
	InstallAgentOn(ctx context.Context, device, agent string) (*AgentInstall, error)
	AgentInstallStatusOn(ctx context.Context, device, agent string) (*AgentInstall, error)
}

var (
	_ MachineInstaller = (*Live)(nil)
	_ MachineInstaller = (*Mock)(nil)
)

// deviceNode is the Hub's name of the node behind a Device.ID: empty for
// the Hub itself.
func deviceNode(device string) string {
	switch n := strings.TrimPrefix(device, "node:"); n {
	case "", "local", "this", "hub":
		return ""
	default:
		return n
	}
}

func (l *Live) InstallAgentOn(ctx context.Context, device, agent string) (*AgentInstall, error) {
	node := deviceNode(device)
	if node == "" {
		return l.InstallAgent(ctx, agent)
	}
	var j AgentInstall
	err := l.agentd.doNew(ctx, http.MethodPost, "/v1/nodes/"+url.PathEscape(node)+"/agents/"+url.PathEscape(agent)+"/install", map[string]any{}, &j)
	return &j, err
}

func (l *Live) AgentInstallStatusOn(ctx context.Context, device, agent string) (*AgentInstall, error) {
	node := deviceNode(device)
	if node == "" {
		return l.AgentInstallStatus(ctx, agent)
	}
	var j AgentInstall
	err := l.agentd.doNew(ctx, http.MethodGet, "/v1/nodes/"+url.PathEscape(node)+"/agents/"+url.PathEscape(agent)+"/install", nil, &j)
	if err == nil && !j.Running && j.OK {
		l.notify(Change{Kind: "workspace"}) // the node reports it installed
	}
	return &j, err
}

// The sample's installs take one poll: the first status says done and the
// machine has the program.
func (m *Mock) InstallAgentOn(ctx context.Context, device, agent string) (*AgentInstall, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.device(device)
	if d == nil {
		return nil, errors.New("no computer " + device)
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
	return &AgentInstall{Agent: agent, Via: "npm", Cmd: cmd, Running: true, Log: "$ " + cmd + "\n", Started: time.Now()}, nil
}

func (m *Mock) AgentInstallStatusOn(ctx context.Context, device, agent string) (*AgentInstall, error) {
	m.mu.Lock()
	d := m.device(device)
	if d == nil {
		m.mu.Unlock()
		return nil, errors.New("no computer " + device)
	}
	found := false
	for i := range d.Installs {
		if d.Installs[i].ID == agent {
			d.Installs[i].Installed, d.Installs[i].Version, found = true, "1.0.0", true
		}
	}
	if !found {
		d.Installs = append(d.Installs, DeviceProgram{ID: agent, Installed: true, Version: "1.0.0"})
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
	m.notify(Change{Kind: "workspace"})
	return &AgentInstall{Agent: agent, Via: "npm", OK: true, Log: "installed\n", Started: time.Now()}, nil
}

// device is the sample's machine by Device.ID ("": the Hub). Call it with
// m.mu held.
func (m *Mock) device(id string) *Device {
	for i := range m.st.ws.Devices {
		d := &m.st.ws.Devices[i]
		if d.ID == id || (deviceNode(id) == "" && d.Kind == "hub") {
			return d
		}
	}
	return nil
}

// AgentSetup is how an agent program is set up (agentd's AgentSetup):
// through the pool or direct to its own subscription.
type AgentSetup struct {
	Agent    string   `json:"agent"`
	Mode     string   `json:"mode"` // pool | direct
	Model    string   `json:"model,omitempty"`
	Wireable bool     `json:"wireable"` // Paddock can point its own config at the gateway
	Wired    bool     `json:"wired"`    // it has
	Gateway  bool     `json:"gateway"`  // its own config points at the gateway now
	Note     string   `json:"note,omitempty"`
	Changes  []string `json:"changes,omitempty"` // files the last setup changed
	// Switch: direct, but moving to its next signed-in account when one
	// runs out; Switchable: the agent can (Claude Code, Codex).
	Switch     bool `json:"switch,omitempty"`
	Switchable bool `json:"switchable,omitempty"`
}

// SwitchOps sets an agent direct to its own subscription, switching
// between its signed-in accounts (on) or not.
type SwitchOps interface {
	SetUpDirect(ctx context.Context, agent string, switchAccounts bool) (*AgentSetup, error)
}

var _ SwitchOps = (*Live)(nil)

func (l *Live) SetUpDirect(ctx context.Context, agent string, switchAccounts bool) (*AgentSetup, error) {
	var s AgentSetup
	err := l.agentd.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(agent)+"/setup", map[string]any{"mode": "direct", "switch": switchAccounts}, &s)
	l.notify(Change{Kind: "workspace"})
	return &s, err
}

// SetupOps reads and changes how agent programs are set up.
type SetupOps interface {
	AgentSetup(ctx context.Context, agent string) (*AgentSetup, error)
	SetUpAgent(ctx context.Context, agent, mode, model string) (*AgentSetup, error)
}

var _ SetupOps = (*Live)(nil)

func (l *Live) AgentSetup(ctx context.Context, agent string) (*AgentSetup, error) {
	var s AgentSetup
	err := l.agentd.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(agent)+"/setup", nil, &s)
	return &s, err
}

func (l *Live) SetUpAgent(ctx context.Context, agent, mode, model string) (*AgentSetup, error) {
	var s AgentSetup
	err := l.agentd.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(agent)+"/setup", map[string]string{"mode": mode, "model": model}, &s)
	l.notify(Change{Kind: "workspace"})
	return &s, err
}
