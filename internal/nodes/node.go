package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/signinimport"
)

// NodeOptions configure the node side of agentd.
type NodeOptions struct {
	Home string
	// API is the address agentd serves its API on (the Hub's direct-tcpip
	// connections of a dial-in node go there).
	API string
	// Pause is how long an agent's request to the gateway waits for the
	// Hub while the node is disconnected (default 15 minutes).
	Pause time.Duration
	// Retry is the longest wait between attempts to reach the Hub
	// (dial-in nodes; default 30s).
	Retry time.Duration
	// Dial reaches the Hub (dial-in nodes; nil: TCP to JoinConfig.Hub).
	Dial Dialer
	Log  *slog.Logger
	// SignIns finds the machine's agent sign-ins for its Info
	// (signinimport.Recent); nil reports none.
	SignIns func() []signinimport.Found
	// Release is this Paddock's release version, for its Info ("" or
	// "dev": a build from source).
	Release string
}

// Node is the node side: an agentd.Extension adding /v1/node/* to the
// API, the gateway listener that forwards to the Hub, and (for dial-in
// nodes) the connection to the Hub.
type Node struct {
	m       *agentd.Manager
	opts    NodeOptions
	log     *slog.Logger
	gateway string

	mu     sync.Mutex
	uplink string          // ssh nodes: the Hub's reverse-forwarded address
	sconn  *ssh.ServerConn // dial-in nodes: the connection to the Hub
	// connCh is closed (and replaced) when sconn comes or goes
	// (ConnChanged).
	connCh chan struct{}
	agents []AgentInfo   // detected agent programs
	quit   chan struct{} // closed by POST /v1/node/shutdown
	qonce  sync.Once
}

// NewNode installs the node side on m and serves the gateway listener:
// every connection to it is forwarded to the Hub (its gateway, and the
// team bus at /v1/bus/call). Point m's sessions at gw (Options.Gateway).
func NewNode(m *agentd.Manager, gw net.Listener, opts NodeOptions) *Node {
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.Pause == 0 {
		opts.Pause = 15 * time.Minute
	}
	if opts.Retry == 0 {
		opts.Retry = 30 * time.Second
	}
	n := &Node{m: m, opts: opts, log: opts.Log, gateway: "http://" + gw.Addr().String(), quit: make(chan struct{})}
	m.Extend(n)
	go n.serveGateway(gw)
	go n.detectAgents()
	m.OnInstall(func(string) { n.detectAgents() })
	return n
}

// Done is closed when the Hub asks the node's agentd to shut down.
func (n *Node) Done() <-chan struct{} { return n.quit }

// ---- agentd.Extension ----

func (n *Node) MCPServers(agentd.Meta) []acp.McpServer { return nil }
func (n *Node) Event(agentd.Event)                     {}
func (n *Node) PromptPrefix(string) string             { return "" }

// Routes adds the endpoints the Hub uses:
//
//	GET  /v1/node/info                       Info
//	POST /v1/node/uplink                     {addr}: where the Hub listens (ssh nodes)
//	POST /v1/node/sessions/{id}/publish      {kind, data}: add an event to a session
//	GET  /v1/node/sessions/{id}/file?path=   read a file in the session's directory
//	PUT  /v1/node/sessions/{id}/file?path=   write one
//	GET  /v1/node/logs?lines=N               the end of agentd.log
//	POST /v1/node/shutdown                   stop agentd
func (n *Node) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/node/info", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, n.Info(), nil) })
	mux.HandleFunc("POST /v1/node/uplink", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Addr string `json:"addr"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, nil, err)
			return
		}
		n.mu.Lock()
		n.uplink = req.Addr
		n.mu.Unlock()
		n.log.Info("uplink to the hub", "addr", req.Addr)
		writeJSON(w, map[string]bool{"ok": true}, nil)
	})
	mux.HandleFunc("POST /v1/node/sessions/{id}/publish", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&req); err != nil || req.Kind == "" {
			writeJSON(w, nil, errors.New("want {kind, data}"))
			return
		}
		writeJSON(w, map[string]bool{"ok": n.m.Publish(r.PathValue("id"), req.Kind, req.Data)}, nil)
	})
	mux.HandleFunc("GET /v1/node/sessions/{id}/file", func(w http.ResponseWriter, r *http.Request) {
		data, err := n.m.ReadFile(r.PathValue("id"), r.URL.Query().Get("path"))
		if err != nil {
			writeJSON(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("PUT /v1/node/sessions/{id}/file", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(io.LimitReader(r.Body, agentd.MaxAttachment+1))
		if err == nil && len(data) > agentd.MaxAttachment {
			err = errors.New("file too large")
		}
		if err == nil {
			err = n.m.WriteFile(r.PathValue("id"), r.URL.Query().Get("path"), data)
		}
		writeJSON(w, map[string]bool{"ok": err == nil}, err)
	})
	mux.HandleFunc("GET /v1/node/logs", func(w http.ResponseWriter, r *http.Request) {
		lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, tail(filepath.Join(n.opts.Home, "agentd.log"), lines))
	})
	mux.HandleFunc("POST /v1/node/shutdown", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true}, nil)
		n.qonce.Do(func() { close(n.quit) })
	})
}

// Info describes this machine.
func (n *Node) Info() Info {
	host, _ := os.Hostname()
	live := 0
	if list, err := n.m.Sessions(); err == nil {
		for _, s := range list {
			switch s.Status {
			case agentd.StatusStarting, agentd.StatusIdle, agentd.StatusRunning, agentd.StatusWaiting:
				live++
			}
		}
	}
	n.mu.Lock()
	agents := mergeAgents(n.m.Agents(), n.agents)
	up := n.sconn != nil || n.uplink != ""
	n.mu.Unlock()
	mem, memTotal := memory()
	info := Info{Hostname: host, OS: runtime.GOOS, Arch: runtime.GOARCH, Version: SelfVersion(), Release: ReleaseName(n.opts.Release), PID: os.Getpid(),
		CPUs: runtime.NumCPU(), Load: loadAvg(), MemUsed: mem, MemTotal: memTotal, Sessions: live, Gateway: n.gateway, Agents: agents, Uplink: up}
	if n.opts.SignIns != nil {
		info.SignIns = n.opts.SignIns()
	}
	return info
}

// detectAgents runs agentcfg's detection (versions) in the background:
// once at start, and again when an install ends.
func (n *Node) detectAgents() {
	out := detectAgents()
	n.mu.Lock()
	n.agents = out
	n.mu.Unlock()
}

// detectAgents is agentcfg's detection of every agent program on this
// machine, with versions (it runs each one's --version).
func detectAgents() []AgentInfo {
	e := agentcfg.System()
	out := make([]AgentInfo, len(agentcfg.Agents))
	var wg sync.WaitGroup
	for i, a := range agentcfg.Agents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d := agentcfg.Detect(e, a)
			out[i] = AgentInfo{ID: a.ID, Name: a.Name, Installed: d.Installed, Version: d.Version}
		}()
	}
	wg.Wait()
	return out
}

// mergeAgents lists agentd's agents (ACP-drivable) with agentcfg's
// detection, by id.
func mergeAgents(reg []agentd.Agent, detected []AgentInfo) []AgentInfo {
	out := []AgentInfo{}
	idx := map[string]int{}
	for _, a := range reg {
		idx[a.ID] = len(out)
		out = append(out, AgentInfo{ID: a.ID, Name: a.Name, Installed: a.Installed, ACP: true})
	}
	for _, d := range detected {
		d.ID = agentd.RegistryID(d.ID) // agentcfg's "agy" is the registry's "antigravity"
		if i, ok := idx[d.ID]; ok {
			out[i].Version = d.Version
			continue
		}
		if d.Installed {
			idx[d.ID] = len(out)
			out = append(out, d)
		}
	}
	return out
}

// ---- gateway listener ----

// serveGateway forwards each connection to the Hub. While the node is
// disconnected the connection waits (the agent's model request pauses)
// for up to Pause.
func (n *Node) serveGateway(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), n.opts.Pause)
			defer cancel()
			if err := forward(ctx, c, n.dialUplink); err != nil && ctx.Err() != nil {
				n.log.Warn("gateway request dropped: hub unreachable", "err", err)
			}
		}()
	}
}

// dialUplink opens a connection to the Hub's uplink, waiting while the
// node is disconnected.
func (n *Node) dialUplink(ctx context.Context) (net.Conn, error) {
	for {
		n.mu.Lock()
		addr, sconn := n.uplink, n.sconn
		n.mu.Unlock()
		var c net.Conn
		var err error
		switch {
		case sconn != nil:
			var ch ssh.Channel
			var reqs <-chan *ssh.Request
			ch, reqs, err = sconn.OpenChannel("paddock-uplink", nil)
			if err == nil {
				go ssh.DiscardRequests(reqs)
				c = chanConn{ch}
			}
		case addr != "":
			var d net.Dialer
			c, err = d.DialContext(ctx, "tcp", addr)
		default:
			err = errNoUplink
		}
		if err == nil {
			return c, nil
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ---- dial-in ----

// RunDialIn keeps this node connected to the Hub it joined until ctx
// ends: TLS with both certificates pinned, then an SSH server on that
// connection for the Hub.
func (n *Node) RunDialIn(ctx context.Context, cfg JoinConfig) error {
	id, err := nodeIdentity(n.opts.Home)
	if err != nil {
		return err
	}
	signer, err := ssh.NewSignerFromKey(id.key)
	if err != nil {
		return err
	}
	scfg := &ssh.ServerConfig{NoClientAuth: true} // the TLS layer authenticated the Hub
	scfg.AddHostKey(signer)
	wait := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := n.dialInOnce(ctx, id, cfg, scfg)
		if ctx.Err() != nil {
			return nil
		}
		n.log.Warn("hub connection ended", "hub", cfg.Hub, "err", err)
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		if wait *= 2; wait > n.opts.Retry {
			wait = n.opts.Retry
		}
	}
	return nil
}

func (n *Node) dialInOnce(ctx context.Context, id *identity, cfg JoinConfig, scfg *ssh.ServerConfig) error {
	conn, err := dialHub(ctx, id, cfg.Hub, cfg.HubFingerprint, n.opts.Dial)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	if err := writeHello(conn, hello{Type: "connect", Name: cfg.Name, OS: runtime.GOOS, Arch: runtime.GOARCH, Version: SelfVersion()}); err != nil {
		return err
	}
	rep, err := readHello(conn)
	if err != nil {
		return err
	}
	if rep.Type != "ok" {
		return errors.New("hub refused: " + rep.Error)
	}
	sconn, chans, reqs, err := ssh.NewServerConn(conn, scfg)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Time{})
	n.log.Info("connected to the hub", "hub", cfg.Hub, "name", cfg.Name)
	n.mu.Lock()
	n.sconn = sconn
	n.connChangedLocked()
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		if n.sconn == sconn {
			n.sconn = nil
			n.connChangedLocked()
		}
		n.mu.Unlock()
	}()
	go func() {
		for r := range reqs {
			if r.WantReply {
				_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
			}
		}
	}()
	go func() {
		for nc := range chans {
			if nc.ChannelType() == forwardChannel {
				go serveForward(nc)
				continue
			}
			if nc.ChannelType() != "direct-tcpip" {
				_ = nc.Reject(ssh.UnknownChannelType, "unsupported")
				continue
			}
			// Whatever address the Hub asks for, it gets this agentd's API.
			api, err := net.DialTimeout("tcp", n.opts.API, 10*time.Second)
			if err != nil {
				_ = nc.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, creqs, err := nc.Accept()
			if err != nil {
				api.Close()
				continue
			}
			go ssh.DiscardRequests(creqs)
			go pipe(chanConn{ch}, api)
		}
	}()
	done := make(chan error, 1)
	go func() { done <- sconn.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		sconn.Close()
		err = <-done
	}
	return err
}

// serveForward connects a Hub's forwardChannel to the port of this
// machine's loopback it names, and to nothing else.
func serveForward(nc ssh.NewChannel) {
	var m forwardMsg
	if err := ssh.Unmarshal(nc.ExtraData(), &m); err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "bad forward request")
		return
	}
	hosts := loopbackHosts(m.Host)
	if len(hosts) != 1 || m.Port < 1 || m.Port > 65535 {
		_ = nc.Reject(ssh.Prohibited, "only this machine's own localhost can be reached")
		return
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(hosts[0], strconv.Itoa(int(m.Port))), 10*time.Second)
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		conn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	pipe(chanConn{ch}, conn)
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		if strings.HasPrefix(err.Error(), "no session") || errors.Is(err, os.ErrNotExist) {
			code = http.StatusNotFound
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// tail returns the last lines of a file (default 200).
func tail(path string, lines int) string {
	if lines <= 0 {
		lines = 200
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const max = 1 << 20
	if fi, err := f.Stat(); err == nil && fi.Size() > max {
		_, _ = f.Seek(fi.Size()-max, io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	all := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n") + "\n"
}

// ConnChanged is closed at the next connection to the Hub or its end
// (a dial-in node's): a watcher waits on it rather than poll. Take it
// before reading the state, so no change between the two goes unseen.
func (n *Node) ConnChanged() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.connCh == nil {
		n.connCh = make(chan struct{})
	}
	return n.connCh
}

// connChangedLocked wakes ConnChanged's waiters; n.mu is held.
func (n *Node) connChangedLocked() {
	if n.connCh != nil {
		close(n.connCh)
		n.connCh = nil
	}
}
