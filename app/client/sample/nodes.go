package sample

import (
	"context"
	"time"

	"paddock/app/client"
)

func (m *Mock) SSHHosts(ctx context.Context) ([]client.SSHHost, error) {
	return []client.SSHHost{{Alias: "gpu-box", HostName: "10.0.0.7", User: "me"}, {Alias: "lab-server", HostName: "lab.example.edu"},
		{Alias: "studio", HostName: "studio.local", User: "kelvin"}, {Alias: "studio-2", HostName: "192.168.1.31"}, {Alias: "mac-mini", HostName: "mini.local"},
		{Alias: "nas", HostName: "192.168.1.5", User: "admin"}, {Alias: "pi", HostName: "raspberrypi.local", User: "pi"}}, nil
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
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) AddNode(ctx context.Context, host, name, trust, password string) error {
	if name == "" {
		name = host
	}
	m.mu.Lock()
	m.st.ws.Devices = append(m.st.ws.Devices, client.Device{ID: "node:" + name, Name: name, Kind: "ssh", OS: "linux/amd64", Address: host, Status: "connecting"})
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) InviteNode(ctx context.Context, name string) (*client.NodeInvite, error) {
	return &client.NodeInvite{Code: "7Q4K-M2XD-9PRT-LC6H-W3NB-F8ZA", Expires: time.Now().Add(10 * time.Minute), Listen: "studio.local:3537"}, nil
}

func (m *Mock) RemoveNode(ctx context.Context, name string) error {
	m.mu.Lock()
	var keep []client.Device
	for _, d := range m.st.ws.Devices {
		if d.Name != name || d.Perm != "" {
			keep = append(keep, d)
		}
	}
	m.st.ws.Devices = keep
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) ReconnectNode(ctx context.Context, name string) error { return nil }

func (m *Mock) NodeLogs(ctx context.Context, name string) (string, error) {
	return "12:01:04 agentd: node mode, hub uplink 127.0.0.1:41873\n12:01:05 agentd: 3 agents installed (claude, codex, opencode)\n", nil
}
