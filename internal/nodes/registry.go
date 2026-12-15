// Package nodes runs Paddock's agents on many machines (docs/DISTRIBUTED.md):
//
//   - on the Hub, a device registry and the connections to every node:
//     SSH nodes the Hub reaches with the user's ssh setup (it uploads and
//     starts `paddock agentd --node` there), and dial-in nodes behind NAT
//     that keep a mutually authenticated TLS connection to the Hub;
//   - the Hub's agentd.NodeRouter: node sessions appear in the Hub's agentd
//     under namespaced ids ("<node>_<id>"), their events are copied into
//     the Hub's session store (and so into the team layer), approvals,
//     checkpoints and files are served through the Hub;
//   - on a node, the agentd extension that reports the machine, writes and
//     reads session files for the Hub, and forwards the agents' model and
//     team-bus requests to the Hub over the connection ("uplink"), so they
//     see the gateway at their own 127.0.0.1:3535 and no credentials leave
//     the Hub.
//
// Both kinds of connection are SSH connections underneath: to an SSH node
// the Hub is an ordinary ssh client; a dial-in node runs a small SSH server
// on the TLS connection it opened to the Hub. Either way the Hub reaches
// the node's API with direct-tcpip and the node reaches the Hub through a
// reverse channel.
package nodes

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/signinimport"
)

// Connection kinds.
const (
	KindSSH    = "ssh"     // the Hub connects over SSH
	KindDialIn = "dial-in" // the node connects to the Hub
	KindHub    = "hub"     // the Hub itself, in listings
)

// Node statuses.
const (
	StatusOnline     = "online"
	StatusConnecting = "connecting"
	StatusOffline    = "offline"
)

// Record is a node as the registry keeps it.
type Record struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Label is the name shown for the machine; Name stays its id.
	Label string `json:"label,omitempty"`
	// Host is the ssh target as given: an alias from ~/.ssh/config or
	// [user@]host[:port].
	Host string `json:"host,omitempty"`
	// Fingerprint is a dial-in node's certificate (SHA-256, hex).
	Fingerprint string    `json:"fingerprint,omitempty"`
	Added       time.Time `json:"added"`
}

// Info is what a node reports about itself (GET /v1/node/info).
type Info struct {
	Hostname string `json:"hostname,omitempty"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Version  string `json:"version"` // agentd build: first 12 hex of its binary's SHA-256
	// Release is the Paddock release it runs (0.0.6), "dev" for a build
	// from source; empty from a machine older than 0.0.6.
	Release string  `json:"release,omitempty"`
	PID     int     `json:"pid,omitempty"`
	CPUs    int     `json:"cpus"`
	Load    float64 `json:"load"` // 1-minute load average (0 where unknown)
	// MemUsed is the fraction of physical memory in use, MemTotal its
	// size in bytes (0 where unknown).
	MemUsed  float64 `json:"mem_used,omitempty"`
	MemTotal uint64  `json:"mem_total,omitempty"`
	Sessions int     `json:"sessions"` // live sessions
	// Gateway is where the node's agents reach the Hub's gateway (and the
	// team bus): the node's own loopback address.
	Gateway string      `json:"gateway,omitempty"`
	Agents  []AgentInfo `json:"agents"`
	Uplink  bool        `json:"uplink"` // the node can reach the Hub now
	// SignIns are the agent sign-ins found on the machine: who, never a
	// token (internal/signinimport); the Hub offers to add those not in its
	// pool.
	SignIns []signinimport.Found `json:"signins,omitempty"`
}

// AgentInfo is an agent program on a node: ACP means agentd can drive it
// (it is in agentd's registry); Version comes from agentcfg detection.
type AgentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	ACP       bool   `json:"acp,omitempty"`
}

// Status is a node as listed by the Hub.
type Status struct {
	Record
	Status   string    `json:"status"`
	Error    string    `json:"error,omitempty"`
	Info     *Info     `json:"info,omitempty"`
	Outdated bool      `json:"outdated,omitempty"` // runs another agentd build (kept while sessions run)
	LastSeen time.Time `json:"last_seen,omitzero"`
	// LatencyMS is the last round trip over the node's connection
	// (measured every few seconds while online).
	LatencyMS float64 `json:"latency_ms,omitempty"`
}

// registry is nodes.json in the Hub's home.
type registry struct {
	path string
	mu   sync.Mutex
}

type registryFile struct {
	Nodes []Record `json:"nodes"`
}

func (r *registry) list() ([]Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.read()
}

func (r *registry) read() ([]Record, error) {
	b, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f registryFile
	return f.Nodes, json.Unmarshal(b, &f)
}

func (r *registry) write(list []Record) error {
	b, _ := json.MarshalIndent(registryFile{Nodes: list}, "", "  ")
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.path)
}

func (r *registry) put(rec Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list, err := r.read()
	if err != nil {
		return err
	}
	out := list[:0]
	for _, x := range list {
		if x.Name != rec.Name {
			out = append(out, x)
		}
	}
	return r.write(append(out, rec))
}

func (r *registry) remove(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list, err := r.read()
	if err != nil {
		return err
	}
	out := list[:0]
	for _, x := range list {
		if x.Name != name {
			out = append(out, x)
		}
	}
	return r.write(out)
}

// cleanName makes a node name: lower-case letters, digits and dashes (it
// is the prefix of the node's session ids, before "_").
func cleanName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '.' || r == ' ' || r == '_':
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	n := strings.Trim(b.String(), "-")
	if len(n) > 32 {
		n = strings.Trim(n[:32], "-")
	}
	return n
}

func reservedName(n string) bool {
	switch n {
	case "", "local", "this", "hub", "auto", "invite":
		return true
	}
	return false
}
