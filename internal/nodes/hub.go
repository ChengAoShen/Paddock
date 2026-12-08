package nodes

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/agentd"
	"paddock/internal/team"
)

// Default ports on a node (its loopback).
const (
	DefaultNodePort    = 3546 // agentd's API on an SSH node
	DefaultGatewayPort = 3535 // where the node's agents see the gateway
)

// HubOptions configure the Hub side.
type HubOptions struct {
	// Home is the Hub's Paddock directory: nodes.json, its dial-in
	// certificate (nodes/), binaries for nodes (bin/).
	Home string
	// Gateway is the Hub's gateway base URL (http://127.0.0.1:3535).
	Gateway string
	// SSHDir is the user's ssh directory (default ~/.ssh).
	SSHDir string
	// Binary finds the agentd binary to upload; default DefaultBinary
	// with the fields below.
	Binary BinaryFinder
	// Version is this Paddock's release version ("" or "dev": a build
	// from source), whose CLI nodes get.
	Version string
	// SelfCLI: this executable is the CLI (cmd/paddock sets it), which
	// nodes of this machine's platform may run. The desktop app never
	// sets it: its executable is the app.
	SelfCLI bool
	// BundledCLI is the CLI shipped with the app for this machine's
	// platform, if any.
	BundledCLI string
	// Manual: never upload or start agentd on SSH nodes, only connect to
	// one that runs already.
	Manual bool
	// NodePort and GatewayPort are the ports on an SSH node's loopback for
	// its agentd API and its agents' gateway.
	NodePort, GatewayPort int
	// NodeMCPCommand starts the team bus MCP server on nodes; empty means
	// the node's own paddock binary.
	NodeMCPCommand string
	// Retry is the longest wait between reconnection attempts (default 30s).
	Retry time.Duration
	Log   *slog.Logger
}

// Hub connects this agentd to its nodes and serves their sessions as its
// own (it is the Manager's agentd.NodeRouter).
type Hub struct {
	keyMu sync.Mutex
	key   ssh.Signer // sshKey's
	m     *agentd.Manager
	opts  HubOptions
	log   *slog.Logger
	reg   *registry
	api   http.Handler

	mu      sync.Mutex
	nodes   map[string]*node
	invites map[string]invite // code -> invite
	ln      net.Listener
	id      *identity
	closed  bool
	agents  []AgentInfo // this machine's detected agent programs (versions)
}

type invite struct {
	Name    string
	Expires time.Time
}

// NewHub installs the Hub side on m: the router for node sessions and the
// /v1/nodes endpoints. It connects to the registered nodes in the
// background. Install the team layer (team.Attach) before, so node
// sessions get the team bus.
func NewHub(m *agentd.Manager, opts HubOptions) (*Hub, error) {
	if opts.Home == "" {
		return nil, errors.New("nodes: no home directory")
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.SSHDir == "" {
		home, _ := os.UserHomeDir()
		opts.SSHDir = filepath.Join(home, ".ssh")
	}
	if opts.Binary == nil {
		opts.Binary = DefaultBinary(BinarySource{Home: opts.Home, Version: opts.Version, Self: opts.SelfCLI, Bundled: opts.BundledCLI})
	}
	if opts.NodePort == 0 {
		opts.NodePort = DefaultNodePort
	}
	if opts.GatewayPort == 0 {
		opts.GatewayPort = DefaultGatewayPort
	}
	if opts.Retry == 0 {
		opts.Retry = 30 * time.Second
	}
	h := &Hub{m: m, opts: opts, log: opts.Log, reg: &registry{path: filepath.Join(opts.Home, "nodes.json")},
		nodes: map[string]*node{}, invites: map[string]invite{}}
	recs, err := h.reg.list()
	if err != nil {
		return nil, fmt.Errorf("nodes.json: %w", err)
	}
	for _, r := range recs {
		h.nodes[r.Name] = newNode(h, r)
	}
	h.loadMirror()
	m.SetNodes(h)
	m.AddRoutes(h.routes)
	h.api = m.Handler()
	// The Hub's own versions, as the nodes report theirs.
	detect := func() {
		out := detectAgents()
		h.mu.Lock()
		h.agents = out
		h.mu.Unlock()
	}
	go detect()
	m.OnInstall(func(string) { detect() })
	for _, n := range h.nodes {
		if n.rec.Kind == KindSSH {
			go n.runSSH(nil)
		}
	}
	return h, nil
}

// Close disconnects every node (their agentd keep running).
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	if h.ln != nil {
		h.ln.Close()
	}
	var all []*node
	for _, n := range h.nodes {
		all = append(all, n)
	}
	h.mu.Unlock()
	for _, n := range all {
		n.shutdown()
	}
}

func (h *Hub) node(name string) *node {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.nodes[name]
}

func (h *Hub) list() []*node {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*node, 0, len(h.nodes))
	for _, n := range h.nodes {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rec.Name < out[j].rec.Name })
	return out
}

// split parses a namespaced id: "<node>_<id>".
func split(id string) (node, local string, ok bool) {
	return strings.Cut(id, "_")
}

// loadMirror reads the copies of node sessions kept in the session store.
func (h *Hub) loadMirror() {
	list, err := h.m.SessionStore().Index()
	if err != nil {
		return
	}
	for _, meta := range list {
		name, _, ok := split(meta.ID)
		if n := h.nodes[name]; ok && n != nil {
			n.metas[meta.ID] = meta
		}
	}
}

// ---- adding and removing nodes ----

// AddSSH registers an SSH node: it connects with the user's ssh setup,
// deploys and starts agentd there if needed and keeps it connected.
// trust is a host key fingerprint the user accepted (see
// UnknownHostError).
func (h *Hub) AddSSH(ctx context.Context, host, name, trust string) (Status, error) {
	return h.AddSSHPassword(ctx, host, name, trust, "")
}

// AddSSHPassword is AddSSH for a host that takes a password: the password
// is used once to install the Hub's own key there (see AuthError), then
// forgotten; every later connection uses the key.
func (h *Hub) AddSSHPassword(ctx context.Context, host, name, trust, password string) (Status, error) {
	if host == "" {
		return Status{}, errors.New("give the ssh host")
	}
	if name == "" {
		_, hn, _ := parseTarget(host)
		name = hn
	}
	name = cleanName(name)
	if reservedName(name) {
		return Status{}, fmt.Errorf("pick another name than %q", name)
	}
	if h.node(name) != nil {
		return Status{}, fmt.Errorf("a node named %s exists", name)
	}
	rec := Record{Name: name, Kind: KindSSH, Host: host, Added: time.Now().UTC()}
	n := newNode(h, rec)
	client, err := h.connectSSH(ctx, n, trust, password)
	if err != nil {
		return Status{}, err
	}
	h.mu.Lock()
	if h.nodes[name] != nil {
		h.mu.Unlock()
		client.Close()
		return Status{}, fmt.Errorf("a node named %s exists", name)
	}
	h.nodes[name] = n
	h.mu.Unlock()
	if err := h.reg.put(rec); err != nil {
		return Status{}, err
	}
	ready := make(chan struct{})
	n.mu.Lock()
	n.ready = ready
	n.mu.Unlock()
	go n.runSSH(client)
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
	case <-ctx.Done():
	}
	return n.status(), nil
}

// Remove forgets a node; with stop, its agentd is shut down first (its
// sessions end). Copies of its sessions stay on the Hub.
func (h *Hub) Remove(ctx context.Context, name string, stop bool) error {
	n := h.node(name)
	if n == nil {
		return fmt.Errorf("no node %s", name)
	}
	if stop {
		if r := n.api(); r != nil {
			_ = r.Do(ctx, "POST", "/v1/node/shutdown", struct{}{}, nil)
		}
	}
	h.mu.Lock()
	delete(h.nodes, name)
	h.mu.Unlock()
	n.shutdown()
	return h.reg.remove(name)
}

// Reconnect drops a node's connection so it is made again (SSH nodes
// redeploy if their agentd changed).
func (h *Hub) Reconnect(name string) error {
	n := h.node(name)
	if n == nil {
		return fmt.Errorf("no node %s", name)
	}
	n.mu.Lock()
	c := n.client
	n.mu.Unlock()
	if c != nil {
		c.Close()
	}
	n.kick()
	return nil
}

// Statuses lists the nodes, the Hub first.
func (h *Hub) Statuses() []Status {
	host, _ := os.Hostname()
	local := h.localInfo()
	out := []Status{{Record: Record{Name: "local", Kind: KindHub, Host: host, Label: h.localLabel()}, Status: StatusOnline, Info: &local, LastSeen: time.Now().UTC()}}
	for _, n := range h.list() {
		out = append(out, n.status())
	}
	return out
}

func (h *Hub) localInfo() Info {
	host, _ := os.Hostname()
	live := 0
	if list, err := h.m.Sessions(); err == nil {
		for _, s := range list {
			if s.Node == "" && liveStatus(s.Status) {
				live++
			}
		}
	}
	mem, memTotal := memory()
	h.mu.Lock()
	detected := h.agents
	h.mu.Unlock()
	return Info{Hostname: host, OS: runtimeGOOS, Arch: runtimeGOARCH, Version: SelfVersion(), Release: ReleaseName(h.opts.Version), PID: os.Getpid(),
		CPUs: numCPU(), Load: loadAvg(), MemUsed: mem, MemTotal: memTotal, Sessions: live, Gateway: h.opts.Gateway, Agents: mergeAgents(h.m.Agents(), detected), Uplink: true}
}

func liveStatus(s string) bool {
	switch s {
	case agentd.StatusStarting, agentd.StatusIdle, agentd.StatusRunning, agentd.StatusWaiting:
		return true
	}
	return false
}

// Logs returns the end of a node's agentd log.
func (h *Hub) Logs(ctx context.Context, name string, lines int) (string, error) {
	n := h.node(name)
	if n == nil {
		return "", fmt.Errorf("no node %s", name)
	}
	r := n.api()
	if r == nil {
		return "", fmt.Errorf("node %s is offline", name)
	}
	b, err := n.raw(ctx, "GET", fmt.Sprintf("/v1/node/logs?lines=%d", lines), nil)
	return string(b), err
}

// ---- SSH nodes ----

// connectSSH connects to an SSH node and makes sure the right agentd
// runs there.
func (h *Hub) connectSSH(ctx context.Context, n *node, trust, password string) (*ssh.Client, error) {
	client, err := h.dialHost(ctx, n.rec.Host, trust, password)
	if err != nil {
		return nil, err
	}
	if err := h.deploy(ctx, client, n); err != nil {
		client.Close()
		return nil, err
	}
	return client, nil
}

// dialHost connects to an SSH host with the user's keys and the Hub's
// own; with a password, it installs the Hub's key there for the next
// time.
func (h *Hub) dialHost(ctx context.Context, host, trust, password string) (*ssh.Client, error) {
	key, kerr := h.sshKey()
	if kerr != nil {
		h.log.Warn("hub ssh key", "err", kerr)
	}
	client, err := dialSSH(ctx, h.opts.SSHDir, host, trust, sshCreds{Key: key, Password: password})
	if err != nil {
		return nil, err
	}
	if password != "" && key != nil {
		if err := installKey(client, key.PublicKey()); err != nil {
			client.Close()
			return nil, fmt.Errorf("install Paddock's key on %s: %w", host, err)
		}
	}
	return client, nil
}

func (h *Hub) deploy(ctx context.Context, client *ssh.Client, n *node) error {
	r := remoteOver(client, fmt.Sprintf("127.0.0.1:%d", h.opts.NodePort))
	var info Info
	infoErr := r.Do(ctx, "GET", "/v1/node/info", nil, &info)
	if h.opts.Manual {
		if infoErr != nil {
			return fmt.Errorf("no agentd on %s: %w", n.rec.Host, infoErr)
		}
		return nil
	}
	p, err := detectPlatform(client)
	if err != nil {
		return err
	}
	bin, err := h.opts.Binary(p.OS, p.Arch, func(msg string) {
		// what takes a while shows as the connecting node's line
		n.setState(StatusConnecting, msg)
	})
	if err != nil {
		return err
	}
	ver, err := fileVersion(bin)
	if err != nil {
		return err
	}
	if infoErr == nil {
		if info.Version == ver {
			return nil
		}
		if info.Sessions > 0 {
			n.mu.Lock()
			n.outdated = true
			n.mu.Unlock()
			h.log.Info("node runs another agentd build; keeping it while sessions run", "node", n.rec.Name, "have", info.Version, "want", ver)
			return nil
		}
		_ = r.Do(ctx, "POST", "/v1/node/shutdown", struct{}{}, nil)
		for i := 0; i < 50 && r.Do(ctx, "GET", "/v1/node/info", nil, nil) == nil; i++ {
			time.Sleep(200 * time.Millisecond)
		}
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		return err
	}
	h.log.Info("deploying agentd", "node", n.rec.Name, "platform", p.OS+"/"+p.Arch, "version", ver)
	if err := upload(client, p, ver, data); err != nil {
		return fmt.Errorf("upload agentd: %w", err)
	}
	if err := start(client, p, ver, h.opts.NodePort, h.opts.GatewayPort); err != nil {
		return err // names the step itself
	}
	n.mu.Lock()
	n.outdated = false
	n.mu.Unlock()
	return nil
}

// remoteOver is an agentd client whose connections go through the SSH
// connection to addr on the node.
func remoteOver(c *ssh.Client, addr string) *agentd.Remote {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return c.DialContext(ctx, "tcp", addr)
		},
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     time.Minute,
	}
	return &agentd.Remote{Base: "http://" + addr, HTTP: &http.Client{Transport: tr}}
}

// ---- dial-in nodes ----

// Invite makes a one-time code a machine joins with (`paddock node join
// <hub> <code>`); it expires after ten minutes.
func (h *Hub) Invite(name string) (code string, expires time.Time, err error) {
	if _, err := h.identity(); err != nil {
		return "", time.Time{}, err
	}
	code, expires = newCode(), time.Now().Add(10*time.Minute)
	h.mu.Lock()
	for c, inv := range h.invites {
		if time.Now().After(inv.Expires) {
			delete(h.invites, c)
		}
	}
	h.invites[normCode(code)] = invite{Name: cleanName(name), Expires: expires}
	h.mu.Unlock()
	return code, expires, nil
}

func (h *Hub) identity() (*identity, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.id != nil {
		return h.id, nil
	}
	host, _ := os.Hostname()
	id, err := loadIdentity(filepath.Join(h.opts.Home, "nodes"), "hub", "paddock-hub "+host)
	if err == nil {
		h.id = id
	}
	return id, err
}

// ListenNodes accepts dial-in nodes on addr (TLS; see Invite).
func (h *Hub) ListenNodes(addr string) (net.Listener, error) {
	id, err := h.identity()
	if err != nil {
		return nil, err
	}
	ln, err := tls.Listen("tcp", withPort(addr, DefaultHubPort), &tls.Config{
		Certificates: []tls.Certificate{id.cert},
		ClientAuth:   tls.RequireAnyClientCert, // pinned by fingerprint below
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.ln = ln
	h.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go h.dialIn(c.(*tls.Conn))
		}
	}()
	return ln, nil
}

// HubFingerprint is the Hub's dial-in certificate fingerprint.
func (h *Hub) HubFingerprint() string {
	id, err := h.identity()
	if err != nil {
		return ""
	}
	return id.fp
}

func (h *Hub) dialIn(c *tls.Conn) {
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	if err := c.Handshake(); err != nil {
		c.Close()
		return
	}
	id, _ := h.identity()
	peer := peerFingerprint(c)
	hi, err := readHello(c)
	if err != nil || peer == "" {
		c.Close()
		return
	}
	refuse := func(msg string) {
		_ = writeHello(c, hello{Type: "error", Error: msg})
		c.Close()
	}
	switch hi.Type {
	case "join":
		h.mu.Lock()
		var match string
		for code, inv := range h.invites {
			if time.Now().Before(inv.Expires) && proof(code, "node", id.fp, peer) == hi.Proof {
				match = code
			}
		}
		inv := h.invites[match]
		if match != "" {
			delete(h.invites, match)
		}
		h.mu.Unlock()
		if match == "" {
			h.log.Warn("dial-in join refused: bad or expired code", "from", c.RemoteAddr())
			refuse("invalid or expired code")
			return
		}
		name := h.freeName(firstNonEmpty(inv.Name, cleanName(hi.Name), "node"))
		rec := Record{Name: name, Kind: KindDialIn, Fingerprint: peer, Added: time.Now().UTC()}
		if err := h.reg.put(rec); err != nil {
			refuse(err.Error())
			return
		}
		h.mu.Lock()
		h.nodes[name] = newNode(h, rec)
		h.mu.Unlock()
		h.log.Info("node joined", "node", name, "os", hi.OS, "arch", hi.Arch)
		_ = writeHello(c, hello{Type: "ok", Name: name, Proof: proof(match, "hub", id.fp, peer)})
		c.Close()
	case "connect":
		n := h.node(hi.Name)
		if n == nil || n.rec.Kind != KindDialIn || n.rec.Fingerprint != peer {
			refuse("unknown node: join with a new code")
			return
		}
		if err := writeHello(c, hello{Type: "ok", Name: n.rec.Name}); err != nil {
			c.Close()
			return
		}
		sc, chans, reqs, err := ssh.NewClientConn(c, "paddock-node", &ssh.ClientConfig{
			User: "paddock",
			// The node's TLS certificate was pinned above.
			HostKeyCallback: ssh.InsecureIgnoreHostKey(),
			Timeout:         20 * time.Second,
		})
		if err != nil {
			c.Close()
			return
		}
		_ = c.SetDeadline(time.Time{})
		client := ssh.NewClient(sc, chans, reqs)
		up := newChanListener(client.HandleChannelOpen("paddock-uplink"))
		go n.attach(client, up)
	default:
		refuse("unknown request")
	}
}

func (h *Hub) freeName(base string) string {
	base = cleanName(base)
	if reservedName(base) {
		base = "node"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	name := base
	for i := 2; h.nodes[name] != nil; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// ---- uplink: the node's agents reaching the Hub ----

// uplink serves what a node's agents send to their 127.0.0.1:3535: the
// team bus calls to agentd, everything else to the gateway.
func (h *Hub) uplink(nodeName string) http.Handler {
	gw, err := url.Parse(h.opts.Gateway)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(gw)
			pr.Out.Header.Set("X-Paddock-Node", nodeName)
			// The node's agents name their session by its id there; on the
			// Hub (usage, stickiness, logs) it is "<node>_<id>".
			for _, k := range sessionHeaders {
				if v := pr.Out.Header.Get(k); v != "" && !strings.HasPrefix(v, nodeName+"_") {
					pr.Out.Header.Set(k, nodeName+"_"+v)
				}
			}
		},
		FlushInterval: -1,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/bus/call" {
			r.Host = "127.0.0.1"
			r.Header.Del("Origin")
			h.api.ServeHTTP(w, r)
			return
		}
		if err != nil || h.opts.Gateway == "" {
			http.Error(w, "no gateway on the hub", http.StatusBadGateway)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// sessionHeaders carry a Paddock session id in agents' model requests
// (Claude Code sends it through ANTHROPIC_CUSTOM_HEADERS).
var sessionHeaders = []string{"X-Paddock-Session"}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Machines lists the Hub and its nodes for the board (team.Hub's
// SetMachines).
func (h *Hub) Machines() []team.Machine {
	var out []team.Machine
	for _, st := range h.Statuses() {
		m := team.Machine{Name: st.Name, Kind: st.Kind, Online: st.Status == StatusOnline, Status: st.Status, Error: st.Error,
			LastSeen: st.LastSeen, LatencyMS: st.LatencyMS, This: st.Kind == KindHub}
		if i := st.Info; i != nil {
			m.Hostname, m.OS, m.Arch, m.CPUs, m.Load, m.MemUsed, m.MemTotal, m.Sessions = i.Hostname, i.OS, i.Arch, i.CPUs, i.Load, i.MemUsed, i.MemTotal, i.Sessions
		}
		out = append(out, m)
	}
	return out
}
