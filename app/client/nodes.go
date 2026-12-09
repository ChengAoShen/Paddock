package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"paddock/internal/poolshare"
)

// Distributed nodes (docs/archive/PLAN-旧版.md §10): machines that run agents for the
// Hub, over SSH or dialled in from behind NAT.

// NodeStatus is GET /v1/nodes's item; the first is the Hub itself.
type NodeStatus struct {
	Name        string    `json:"name"`
	Label       string    `json:"label,omitempty"`
	Kind        string    `json:"kind"` // hub | ssh | dial-in
	Host        string    `json:"host,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Added       time.Time `json:"added,omitzero"`
	Status      string    `json:"status"` // online | connecting | offline
	Error       string    `json:"error,omitempty"`
	Info        *NodeInfo `json:"info,omitempty"`
	Outdated    bool      `json:"outdated,omitempty"`
	LastSeen    time.Time `json:"last_seen,omitzero"`
}

// NodeInfo is what a node reports about itself.
type NodeInfo struct {
	Hostname string      `json:"hostname"`
	OS       string      `json:"os"`
	Arch     string      `json:"arch"`
	Version  string      `json:"version"`
	Release  string      `json:"release,omitempty"`
	CPUs     int         `json:"cpus"`
	Load     float64     `json:"load"`
	Sessions int         `json:"sessions"`
	Agents   []NodeAgent `json:"agents"`
	// SignIns are the machine's agent sign-ins (newer machines).
	SignIns []poolshare.Found `json:"signins,omitempty"`
}

// NodeAgent is an agent program as a node reports it.
type NodeAgent struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
}

// dedupPrograms is a machine's program list with one entry per program:
// a node of an older version reports Antigravity CLI twice, as "antigravity"
// and as agentcfg's "agy"; they are one program, with the version either
// one has.
func dedupPrograms(in []NodeAgent) (installs []DeviceProgram, installed []string) {
	at := map[string]int{}
	for _, a := range in {
		if a.ID == "agy" {
			a.ID = "antigravity"
		}
		if i, ok := at[a.ID]; ok {
			x := &installs[i]
			x.Installed = x.Installed || a.Installed
			x.Version = nonEmpty(x.Version, a.Version)
			continue
		}
		at[a.ID] = len(installs)
		installs = append(installs, DeviceProgram{ID: a.ID, Name: a.Name, Installed: a.Installed, Version: a.Version})
	}
	for _, x := range installs {
		if x.Installed {
			installed = append(installed, x.ID)
		}
	}
	return
}

// NodeInvite is a one-time code for a node behind NAT to join.
type NodeInvite struct {
	Code        string    `json:"code"`
	Expires     time.Time `json:"expires"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Listen      string    `json:"listen,omitempty"`
	// Port is the port of the Hub's machine where machines join (newer
	// Hubs).
	Port int `json:"port,omitempty"`
}

// NodeOps are sources that manage the Hub's nodes.
type NodeOps interface {
	// AddNode adds an SSH host; an unknown host key returns
	// *UnknownHostError, to be confirmed with trust set to its fingerprint;
	// a host that refuses every key returns *PasswordError, to be added
	// again with its password (used once to install the Hub's key).
	AddNode(ctx context.Context, host, name, trust, password string) error
	InviteNode(ctx context.Context, name string) (*NodeInvite, error)
	RemoveNode(ctx context.Context, name string) error
	// RenameNode sets the name a machine is shown by ("local": the Hub);
	// empty goes back to the default.
	RenameNode(ctx context.Context, name, label string) error
	ReconnectNode(ctx context.Context, name string) error
	NodeLogs(ctx context.Context, name string) (string, error)
}

func (a *Agentd) Nodes(ctx context.Context) ([]NodeStatus, error) {
	var out []NodeStatus
	return out, a.do(ctx, http.MethodGet, "/v1/nodes", nil, &out)
}

// UnknownHostError is an SSH host whose key the Hub has not seen: show the
// fingerprint, and add again with trust set to it once confirmed.
type UnknownHostError struct {
	Host        string `json:"host"`
	Fingerprint string `json:"fingerprint"`
	Message     string `json:"error"`
}

func (e *UnknownHostError) Error() string { return e.Message }

// PasswordError is an SSH host that accepted none of the keys: ask for
// its password. Refused: the password given was wrong.
type PasswordError struct {
	Host    string `json:"host"`
	Refused bool   `json:"password_refused"`
	Message string `json:"error"`
}

func (e *PasswordError) Error() string { return e.Message }

// raw is a request whose status and body the caller reads itself.
func (a *Agentd) raw(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.url(path), rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return res.StatusCode, b, err
}

func (l *Live) AddNode(ctx context.Context, host, name, trust, password string) error {
	code, b, err := l.agentd.raw(ctx, http.MethodPost, "/v1/nodes", map[string]any{"kind": "ssh", "host": host, "name": name, "trust": trust, "password": password})
	if err != nil {
		return err
	}
	if code == http.StatusUnauthorized {
		var pe PasswordError
		if json.Unmarshal(b, &pe) == nil && pe.Message != "" {
			return &pe
		}
	}
	if code == http.StatusConflict {
		var uh UnknownHostError
		if json.Unmarshal(b, &uh) == nil && uh.Fingerprint != "" {
			return &uh
		}
	}
	if code >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("agentd: %s", http.StatusText(code))
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

// NodeJoinPort is the port of the Hub's machine where machines join with
// an invite: 0 when the Hub does not take them. A Hub older than the
// question says ErrOldHub. Full permission.
func (l *Live) NodeJoinPort(ctx context.Context) (int, error) {
	var out struct {
		Port int `json:"port"`
	}
	err := l.agentd.doNew(ctx, http.MethodGet, "/v1/nodes/invite", nil, &out)
	if err != nil && strings.Contains(err.Error(), "no node invite") {
		// An older Hub takes the path for a node named "invite".
		err = ErrOldHub
	}
	return out.Port, err
}

func (l *Live) InviteNode(ctx context.Context, name string) (*NodeInvite, error) {
	var out NodeInvite
	return &out, l.agentd.do(ctx, http.MethodPost, "/v1/nodes/invite", map[string]any{"name": name}, &out)
}

// SSHHost is a host named in the Hub's ssh config.
type SSHHost struct {
	Alias    string `json:"alias"`
	HostName string `json:"host_name,omitempty"`
	User     string `json:"user,omitempty"`
}

// SSHHostLister lists the hosts in the Hub's ssh config, to pick one to
// add.
type SSHHostLister interface {
	SSHHosts(ctx context.Context) ([]SSHHost, error)
}

var (
	_ SSHHostLister = (*Live)(nil)
	_ SSHHostLister = (*Mock)(nil)
)

func (l *Live) SSHHosts(ctx context.Context) ([]SSHHost, error) {
	var out []SSHHost
	return out, l.agentd.do(ctx, http.MethodGet, "/v1/nodes/ssh-hosts", nil, &out)
}

func (m *Mock) SSHHosts(ctx context.Context) ([]SSHHost, error) {
	return []SSHHost{{Alias: "gpu-box", HostName: "10.0.0.7", User: "me"}, {Alias: "lab-server", HostName: "lab.example.edu"},
		{Alias: "studio", HostName: "studio.local", User: "kelvin"}, {Alias: "studio-2", HostName: "192.168.1.31"}, {Alias: "mac-mini", HostName: "mini.local"},
		{Alias: "nas", HostName: "192.168.1.5", User: "admin"}, {Alias: "pi", HostName: "raspberrypi.local", User: "pi"}}, nil
}

func (l *Live) RenameNode(ctx context.Context, name, label string) error {
	err := l.agentd.do(ctx, http.MethodPut, "/v1/nodes/"+url.PathEscape(name)+"/label", map[string]string{"label": label}, nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) RemoveNode(ctx context.Context, name string) error {
	err := l.agentd.do(ctx, http.MethodDelete, "/v1/nodes/"+url.PathEscape(name)+"?stop=1", nil, nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) ReconnectNode(ctx context.Context, name string) error {
	return l.agentd.do(ctx, http.MethodPost, "/v1/nodes/"+url.PathEscape(name)+"/reconnect", struct{}{}, nil)
}

func (l *Live) NodeLogs(ctx context.Context, name string) (string, error) {
	code, b, err := l.agentd.raw(ctx, http.MethodGet, "/v1/nodes/"+url.PathEscape(name)+"/logs?lines=300", nil)
	if err == nil && code >= 300 {
		err = fmt.Errorf("agentd: %s", bytes.TrimSpace(b))
	}
	return string(b), err
}

// nodeDevices turns the Hub's nodes into devices.
func nodeDevices(ns []NodeStatus) []Device {
	var out []Device
	for _, n := range ns {
		shown := n.Name
		if n.Label != "" {
			shown = n.Label
		}
		d := Device{ID: "node:" + n.Name, Name: shown, Kind: n.Kind, Online: n.Status == "online", Address: n.Host,
			LastSeen: n.LastSeen, This: n.Kind == "hub"}
		if n.Kind == "dial-in" {
			d.Kind = "node"
		}
		if n.Info != nil {
			d.OS = n.Info.OS + "/" + n.Info.Arch
			d.Agentd = n.Info.Version
			d.Release = n.Info.Release
			d.Agents = n.Info.Sessions
			if n.Info.CPUs > 0 {
				d.Load = n.Info.Load / float64(n.Info.CPUs)
			}
			d.Installs, d.Programs = dedupPrograms(n.Info.Agents)
		}
		if n.Status == "connecting" {
			d.Status = "connecting"
		}
		d.Error = n.Error
		d.Outdated = n.Outdated
		out = append(out, d)
	}
	return out
}

func (m *Mock) RenameNode(ctx context.Context, name, label string) error {
	m.mu.Lock()
	for i, d := range m.st.ws.Devices {
		if d.ID == "node:"+name || d.ID == name || (name == "local" && d.Kind == "hub") {
			if label != "" {
				m.st.ws.Devices[i].Name = label
			}
		}
	}
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) AddNode(ctx context.Context, host, name, trust, password string) error {
	if name == "" {
		name = host
	}
	m.mu.Lock()
	m.st.ws.Devices = append(m.st.ws.Devices, Device{ID: "node:" + name, Name: name, Kind: "ssh", OS: "linux/amd64", Address: host, Status: "connecting"})
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) InviteNode(ctx context.Context, name string) (*NodeInvite, error) {
	return &NodeInvite{Code: "7Q4K-M2XD-9PRT-LC6H-W3NB-F8ZA", Expires: time.Now().Add(10 * time.Minute), Listen: "studio.local:3537"}, nil
}

func (m *Mock) RemoveNode(ctx context.Context, name string) error {
	m.mu.Lock()
	var keep []Device
	for _, d := range m.st.ws.Devices {
		if d.Name != name || d.Perm != "" {
			keep = append(keep, d)
		}
	}
	m.st.ws.Devices = keep
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) ReconnectNode(ctx context.Context, name string) error { return nil }

func (m *Mock) NodeLogs(ctx context.Context, name string) (string, error) {
	return "12:01:04 agentd: node mode, hub uplink 127.0.0.1:41873\n12:01:05 agentd: 3 agents installed (claude, codex, opencode)\n", nil
}

var (
	_ NodeOps = (*Live)(nil)
	_ NodeOps = (*Mock)(nil)
)

// nodeName is the node a member runs on: empty for the Hub itself.
func (l *Live) nodeName(device string) string {
	if device == l.machine() || device == hostname() {
		return ""
	}
	// The pages name a machine as the device list shows it: the label
	// someone gave it, or the Hub's own computer name. The Hub knows its
	// nodes by their own names and itself by none: "ChengAo's Mac Mini",
	// the Hub's label, was sent as a node and refused ("no node …").
	l.mu.Lock()
	w := l.seen
	l.mu.Unlock()
	if w != nil {
		for _, d := range w.Devices {
			if d.Kind == "phone" || (d.Name != device && d.ID != device) {
				continue
			}
			if d.Kind == "hub" {
				return ""
			}
			if n, ok := strings.CutPrefix(d.ID, "node:"); ok {
				return n
			}
		}
	}
	return device
}

// machine names the machine the source's agentd runs on: this one, or the
// remote Hub's (never this desktop, which runs no agents then); as the
// device list names it (its label) once that has been read, so one
// machine has one name on every page.
func (l *Live) machine() string {
	shown, _ := l.shown.Load().(string)
	return nonEmpty(shown, l.name, hostname())
}

// doNew is do for an endpoint that newer Hubs have: a Hub without it
// answers 404 with no JSON error, which is ErrOldHub.
func (a *Agentd) doNew(ctx context.Context, method, path string, body, out any) error {
	code, b, err := a.raw(ctx, method, path, body)
	if err != nil {
		return err
	}
	if code >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("agentd: %s", e.Error)
		}
		if code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
			return ErrOldHub
		}
		return fmt.Errorf("agentd: %s %s: %s", method, path, http.StatusText(code))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}
