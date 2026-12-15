package nodes

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/config/hometest"
	"paddock/internal/mcpbus"
	"paddock/internal/nodes/sshtest"
	"paddock/internal/store"
	"paddock/internal/team"
	"paddock/internal/team/parts"
)

const busEnv = "PADDOCK_TEST_BUS"

func TestMain(m *testing.M) {
	if os.Getenv(busEnv) == "1" {
		if err := mcpbus.Main(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if acptest.IsAgent() {
		acptest.Main()
		return
	}
	if dockerHelper() {
		return
	}
	if fakeCLI() {
		return
	}
	os.Exit(hometest.Run(m))
}

func fakeRegistry(t *testing.T, home string) *agentd.Registry {
	t.Helper()
	reg, err := agentd.LoadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	reg.Add(agentd.Agent{ID: "fake", Name: "Fake", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	return reg
}

// gateway is a stand-in for the Hub's gateway that records requests.
type gateway struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string // "path node"
}

func newGateway(t *testing.T) *gateway {
	g := &gateway{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.seen = append(g.seen, r.URL.Path+" "+r.Header.Get("X-Paddock-Node"))
		if s := r.Header.Get("X-Paddock-Session"); s != "" {
			g.seen = append(g.seen, "session "+s)
		}
		g.mu.Unlock()
		io.WriteString(w, `{"data":[{"id":"fake/model"}]}`)
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *gateway) saw(s string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range g.seen {
		if x == s {
			return true
		}
	}
	return false
}

// fakeNode is a node's agentd in this process: the fake agent, the node
// extension, its API and gateway listener on loopback.
type fakeNode struct {
	m    *agentd.Manager
	n    *Node
	home string
	api  string
	gw   string
	srv  *http.Server
	// reqs counts the requests its API served, by path.
	reqs *requestCount
}

type requestCount struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *requestCount) take() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.n
	c.n = map[string]int{}
	return out
}

func startNode(t *testing.T) *fakeNode { return startNodeWith(t, nil) }

// startNodeWith starts a node whose agentd options set adjusts.
func startNodeWith(t *testing.T, set func(*agentd.Options)) *fakeNode {
	t.Helper()
	home := settledDir(t)
	gwLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts := agentd.Options{Home: home, Registry: fakeRegistry(t, home), Gateway: "http://" + gwLn.Addr().String()}
	if set != nil {
		set(&opts)
	}
	m, err := agentd.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	apiLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := NewNode(m, gwLn, NodeOptions{Home: home, API: apiLn.Addr().String(), Retry: 200 * time.Millisecond})
	reqs := &requestCount{n: map[string]int{}}
	api := m.Handler()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs.mu.Lock()
		reqs.n[r.Method+" "+r.URL.Path]++
		reqs.mu.Unlock()
		api.ServeHTTP(w, r)
	})}
	go srv.Serve(apiLn)
	fn := &fakeNode{m: m, n: n, home: home, api: apiLn.Addr().String(), gw: gwLn.Addr().String(), srv: srv, reqs: reqs}
	t.Cleanup(func() { srv.Close(); m.Close(); gwLn.Close() })
	return fn
}

func (f *fakeNode) port() int {
	_, p, _ := net.SplitHostPort(f.api)
	n, _ := strconv.Atoi(p)
	return n
}

type hubEnv struct {
	m    *agentd.Manager
	team *team.Hub
	h    *Hub
	gw   *gateway
	home string
}

func startHub(t *testing.T, sshDir string, nodePort int) *hubEnv {
	return startHubWith(t, sshDir, nodePort, nil)
}

func startHubWith(t *testing.T, sshDir string, nodePort int, set func(*agentd.Options)) *hubEnv {
	t.Helper()
	home := settledDir(t)
	opts := agentd.Options{Home: home, Registry: fakeRegistry(t, home)}
	if set != nil {
		set(&opts)
	}
	m, err := agentd.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	gw := newGateway(t)
	th, err := team.Attach(m, team.Options{Home: home, MCPCommand: os.Args[0], MCPArgs: []string{"-test.run=^$"}, MCPEnv: []string{busEnv + "=1"}, Gateway: gw.URL, Parts: parts.All()})
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHub(m, HubOptions{Home: home, Gateway: gw.URL, SSHDir: sshDir, Manual: true, NodePort: nodePort,
		NodeMCPCommand: os.Args[0], Retry: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close(); m.Close(); th.Close() })
	return &hubEnv{m: m, team: th, h: h, gw: gw, home: home}
}

// settledDir is a temporary directory for agentd homes and checkouts.
// Unlike t.TempDir its removal is retried for a while: when a test ends,
// processes it started (an agent's git checkpoint, a session writing its
// meta.json as it exits) can still be writing there for a moment after
// the Manager is closed, and RemoveAll fails with "directory not empty".
func settledDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "paddock-nodes-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var err error
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if err = os.RemoveAll(dir); err == nil {
				return
			}
		}
		t.Errorf("remove %s: %v", dir, err)
	})
	return dir
}

// sshSetup writes a ~/.ssh with a client key and a config entry for host.
func sshSetup(t *testing.T, host string, srv *sshtest.Server, priv any) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	blk, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "id_test"), pem.EncodeToMemory(blk), 0o600)
	cfg := fmt.Sprintf("# test\nHost %s\n  HostName 127.0.0.1\n  Port %d\n  User tester\n  IdentityFile ~/.ssh/id_test\n\nHost *\n  User nobody\n", host, srv.Port())
	os.WriteFile(filepath.Join(dir, "config"), []byte(cfg), 0o600)
	return dir
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// runTurn reads a session's events until the turn ends, answering the
// permission request through answer, and returns the agent's text.
func runTurn(t *testing.T, ch <-chan agentd.Event, answer func(agentd.Approval)) string {
	t.Helper()
	var text strings.Builder
	timeout := time.After(30 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("stream ended; text: %s", text.String())
			}
			switch e.Kind {
			case agentd.EventUpdate:
				var n acp.SessionNotification
				_ = json.Unmarshal(e.Data, &n)
				if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
					text.WriteString(n.Update.Content.Text)
				}
			case agentd.EventPermission:
				var a agentd.Approval
				_ = json.Unmarshal(e.Data, &a)
				answer(a)
			case agentd.EventTurnEnd:
				return text.String()
			}
		case <-timeout:
			t.Fatalf("turn did not end; text: %s", text.String())
		}
	}
}

func TestSSHConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".ssh")
	os.MkdirAll(filepath.Join(dir, "conf.d"), 0o700)
	os.WriteFile(filepath.Join(dir, "config"), []byte(`
Include conf.d/*
Host gpu
    HostName 10.0.0.5
    Port 2222
Host *.lab !bad.lab
    User labuser
    IdentityFile ~/.ssh/lab_key
Match host foo
    User matched
Host *
    User fallback
    IdentityFile "~/.ssh/id with space"
`), 0o600)
	os.WriteFile(filepath.Join(dir, "conf.d", "x"), []byte("Host gpu\n  User gpuuser\n  ProxyJump bastion\n"), 0o600)
	g := resolveSSH(dir, "gpu")
	if g.HostName != "10.0.0.5" || g.Port != "2222" || g.User != "gpuuser" || g.ProxyJump != "bastion" {
		t.Fatalf("gpu: %+v", g)
	}
	if want := filepath.Join(filepath.Dir(dir), ".ssh", "id with space"); len(g.IdentityFiles) != 1 || g.IdentityFiles[0] != want {
		t.Fatalf("identity files %v", g.IdentityFiles)
	}
	l := resolveSSH(dir, "root@a.lab:2200")
	if l.User != "root" || l.Port != "2200" || l.HostName != "a.lab" || l.IdentityFiles[0] != filepath.Join(filepath.Dir(dir), ".ssh", "lab_key") {
		t.Fatalf("a.lab: %+v", l)
	}
	if b := resolveSSH(dir, "bad.lab"); b.User != "fallback" {
		t.Fatalf("negated pattern: %+v", b)
	}
	if f := resolveSSH(dir, "foo"); f.User != "fallback" {
		t.Fatalf("Match block must be skipped: %+v", f)
	}
}

func TestKnownHosts(t *testing.T) {
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := sshSetup(t, "box", srv, priv)
	ctx := context.Background()
	_, err = dialSSH(ctx, dir, "box", "", sshCreds{})
	var uh *UnknownHostError
	if !errors.As(err, &uh) || uh.Fingerprint != ssh.FingerprintSHA256(srv.HostKey.PublicKey()) {
		t.Fatalf("want unknown host with the server's fingerprint, got %v", err)
	}
	if _, err := dialSSH(ctx, dir, "box", "SHA256:wrong", sshCreds{}); !errors.As(err, &uh) {
		t.Fatalf("a wrong trust must not connect: %v", err)
	}
	c, err := dialSSH(ctx, dir, "box", uh.Fingerprint, sshCreds{})
	if err != nil {
		t.Fatal(err)
	}
	out, err := run(c, "echo hi", nil)
	c.Close()
	if err != nil || strings.TrimSpace(out) != "hi" {
		t.Fatalf("exec: %q %v", out, err)
	}
	// Now known: no trust needed.
	c, err = dialSSH(ctx, dir, "box", "", sshCreds{})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	// A different key for the same host is refused.
	srv.Close()
	srv3, err := sshtest.Start(srv.Addr, client.PublicKey())
	if err == nil {
		defer srv3.Close()
		if _, err := dialSSH(ctx, dir, "box", "", sshCreds{}); err == nil || !strings.Contains(err.Error(), "changed") {
			t.Fatalf("changed host key must be refused: %v", err)
		}
	}
}

// TestSSHNode drives a node over SSH from the Hub: a session placed on
// the node, its permission answered on the Hub, the agents' gateway and
// team bus reaching the Hub through the reverse tunnel, a file
// deliverable fetched through the Hub, then a disconnection: the session
// keeps running, the node buffers, the Hub catches up on reconnect.
func TestSSHNode(t *testing.T) {
	node := startNode(t)
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := sshSetup(t, "Work-Station", srv, priv)
	hub := startHub(t, dir, node.port())
	ctx := context.Background()

	_, err = hub.h.AddSSHPassword(ctx, "Work-Station", "", "", "")
	var uh *UnknownHostError
	if !errors.As(err, &uh) {
		t.Fatalf("want unknown host key first, got %v", err)
	}
	st, err := hub.h.AddSSHPassword(ctx, "Work-Station", "", uh.Fingerprint, "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "work-station" || st.Status != StatusOnline || st.Info == nil || st.Info.OS == "" {
		t.Fatalf("status %+v", st)
	}
	if b, _ := os.ReadFile(filepath.Join(hub.home, "nodes.json")); !strings.Contains(string(b), `"work-station"`) {
		t.Fatalf("not registered: %s", b)
	}

	// A session on the node, from the Hub.
	work := filepath.Join(node.home, "work")
	os.MkdirAll(work, 0o755)
	meta, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "work-station", Dir: work, Prompt: &agentd.PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(meta.ID, "work-station_") || meta.Node != "work-station" || meta.Gateway { // direct by default (0.0.22)
		t.Fatalf("meta %+v", meta)
	}
	if _, err := node.m.Session(strings.TrimPrefix(meta.ID, "work-station_")); err != nil {
		t.Fatalf("not on the node: %v", err)
	}
	ch, err := hub.m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := runTurn(t, ch, func(a agentd.Approval) {
		if !strings.HasPrefix(a.ID, "work-station_") || a.Session != meta.ID {
			t.Errorf("approval not namespaced: %+v", a)
		}
		waitFor(t, "approval listed on the hub", func() bool {
			for _, x := range hub.m.Approvals() {
				if x.ID == a.ID {
					return true
				}
			}
			return false
		})
		if err := hub.m.Answer(ctx, a.ID, "allow"); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(text, "permission: yes") {
		t.Fatalf("text %q", text)
	}
	if b, err := os.ReadFile(filepath.Join(work, "hello.txt")); err != nil || !strings.HasPrefix(string(b), "hi") {
		t.Fatalf("hello.txt on the node: %q %v", b, err)
	}
	list, _ := hub.m.Sessions()
	found := false
	for _, s := range list {
		found = found || s.ID == meta.ID && s.Node == "work-station"
	}
	if !found {
		t.Fatalf("session not listed on the hub: %+v", list)
	}

	// The node's agents see the gateway at their own loopback address.
	res, err := http.Get("http://" + node.gw + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !hub.gw.saw("/v1/models work-station") {
		t.Fatalf("gateway did not get the request through the tunnel: %v", hub.gw.seen)
	}

	// The team bus through the tunnel, and a file deliverable fetched
	// through the Hub.
	script := acptest.Script(
		acptest.Step{Write: "report.md", Content: "# Report from the node\n"},
		acptest.Step{Tool: "present", Args: json.RawMessage(`{"path":"report.md","title":"Report"}`)},
		acptest.Step{Tool: "send_message", Args: json.RawMessage(`{"to":"you","text":"hello from the node"}`)},
	)
	if err := hub.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: script}); err != nil {
		t.Fatal(err)
	}
	text = runTurn(t, ch, func(a agentd.Approval) { _ = hub.m.Answer(ctx, a.ID, "allow") })
	if strings.Contains(text, "error") {
		t.Fatalf("script: %s", text)
	}
	waitFor(t, "message from the node on the hub", func() bool {
		in, _ := hub.team.Store().Inbox(store.ToHuman, false)
		for _, m := range in {
			if m.From == meta.ID && m.Text == "hello from the node" {
				return true
			}
		}
		return false
	})
	var ds []store.Deliverable
	waitFor(t, "deliverable", func() bool { ds, _ = hub.team.Store().Deliverables("", meta.ID); return len(ds) > 0 })
	var report *store.Deliverable
	for i := range ds {
		if ds[i].Title == "Report" {
			report = &ds[i]
		}
	}
	if report == nil {
		t.Fatalf("no report deliverable: %+v", ds)
	}
	if _, data, err := hub.m.Attachment(report.Versions[len(report.Versions)-1].Hash); err != nil || string(data) != "# Report from the node\n" {
		t.Fatalf("deliverable content %q %v", data, err)
	}
	if row, err := hub.team.Store().Session(meta.ID); err != nil || row.Device != "work-station" {
		t.Fatalf("store row %+v %v", row, err)
	}

	// Disconnect: the Hub shows the node offline, the session keeps
	// running on the node and its events wait there.
	srv.DropAll()
	waitFor(t, "node offline", func() bool { return hub.h.node("work-station").status().Status != StatusOnline })
	if m, _ := hub.m.Session(meta.ID); !m.Offline {
		t.Fatalf("session should show its node offline: %+v", m)
	}
	if err := hub.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: "x"}); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("prompt to an offline node: %v", err)
	}
	local := strings.TrimPrefix(meta.ID, "work-station_")
	if err := node.m.Prompt(ctx, local, agentd.PromptRequest{Text: "while offline"}); err != nil {
		t.Fatal(err)
	}
	nch, _ := node.m.Events(ctx, local, 0)
	runTurn(t, nch, func(agentd.Approval) {})
	// A model request while disconnected waits for the Hub.
	got := make(chan error, 1)
	go func() {
		res, err := http.Get("http://" + node.gw + "/v1/paused")
		if err == nil {
			res.Body.Close()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("request should wait while offline, got %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	srv.Allow()
	waitFor(t, "node back online", func() bool { return hub.h.node("work-station").status().Status == StatusOnline })
	if err := <-got; err != nil {
		t.Fatalf("paused request: %v", err)
	}
	if !hub.gw.saw("/v1/paused work-station") {
		t.Fatal("paused request did not reach the gateway after reconnecting")
	}
	text = runTurn(t, ch, func(agentd.Approval) {})
	if !strings.Contains(text, "while offline") {
		t.Fatalf("buffered turn not replayed to the hub: %q", text)
	}

	// Delegation to the node from a Hub session (team bus delegate with a
	// device).
	leadDir := filepath.Join(hub.home, "lead")
	os.MkdirAll(leadDir, 0o755)
	lead, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: leadDir})
	if err != nil {
		t.Fatal(err)
	}
	lch, _ := hub.m.Events(ctx, lead.ID, 0)
	del := acptest.Script(acptest.Step{Tool: "delegate", Args: json.RawMessage(fmt.Sprintf(`{"task":"echo remote","agent":"fake","device":"work-station","dir":%q,"name":"remote"}`, work))})
	if err := hub.m.Prompt(ctx, lead.ID, agentd.PromptRequest{Text: del}); err != nil {
		t.Fatal(err)
	}
	text = runTurn(t, lch, func(agentd.Approval) {})
	if !strings.Contains(text, `"device": "work-station"`) {
		t.Fatalf("delegate: %s", text)
	}
	waitFor(t, "worker on the node in the team", func() bool {
		lr, _ := hub.team.Store().Session(lead.ID)
		ms, _ := hub.team.Store().TeamSessions(lr.Team)
		for _, x := range ms {
			if x.Name == "remote" && x.Device == "work-station" && strings.HasPrefix(x.ID, "work-station_") {
				return true
			}
		}
		return false
	})

	// The agent's default device places sessions that name none.
	if _, err := hub.m.SetDefault("fake", agentcfg.Default{Device: "work-station"}); err != nil {
		t.Fatal(err)
	}
	dm, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: work})
	if err != nil || dm.Node != "work-station" {
		t.Fatalf("default device: %+v %v", dm, err)
	}
	if lm, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: leadDir, Node: "local"}); err != nil || lm.Node != "" {
		t.Fatalf("explicit local: %+v %v", lm, err)
	}

	// Logs and removal.
	if _, err := hub.h.Logs(ctx, "work-station", 10); err != nil {
		t.Fatal(err)
	}
	if err := hub.h.Remove(ctx, "work-station", false); err != nil {
		t.Fatal(err)
	}
	if len(hub.h.Statuses()) != 1 {
		t.Fatal("node not removed")
	}
}

// TestDialIn joins a node to the Hub with a one-time code and drives a
// session over the connection the node keeps to the Hub.
func TestDialIn(t *testing.T) {
	node := startNode(t)
	hub := startHub(t, t.TempDir(), 0)
	ln, err := hub.h.ListenNodes("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := Join(ctx, node.home, ln.Addr().String(), "AAAA-BBBB-CCCC", "laptop"); err == nil {
		t.Fatal("a wrong code must not join")
	}
	code, _, err := hub.h.Invite("")
	if err != nil {
		t.Fatal(err)
	}
	jc, err := Join(ctx, node.home, ln.Addr().String(), strings.ToLower(code), "Lab Box")
	if err != nil {
		t.Fatal(err)
	}
	if jc.Name != "lab-box" || jc.HubFingerprint != hub.h.HubFingerprint() {
		t.Fatalf("join %+v", jc)
	}
	if _, err := Join(ctx, node.home, ln.Addr().String(), code, "again"); err == nil {
		t.Fatal("a code works once")
	}
	if got, ok := LoadJoin(node.home); !ok || got.Name != "lab-box" {
		t.Fatalf("node.json %+v", got)
	}
	go node.n.RunDialIn(ctx, jc)
	waitFor(t, "dial-in node online", func() bool {
		n := hub.h.node("lab-box")
		return n != nil && n.status().Status == StatusOnline
	})
	work := filepath.Join(node.home, "work")
	os.MkdirAll(work, 0o755)
	meta, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "auto", Dir: work, Prompt: &agentd.PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = meta
	// "auto" may pick the Hub itself; place one explicitly too.
	meta, err = hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "lab-box", Dir: work, Prompt: &agentd.PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := hub.m.Events(ctx, meta.ID, 0)
	text := runTurn(t, ch, func(a agentd.Approval) {
		if err := hub.m.Answer(ctx, a.ID, "allow"); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(text, "permission: yes") {
		t.Fatalf("text %q", text)
	}
	res, err := http.Get("http://" + node.gw + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !hub.gw.saw("/v1/models lab-box") {
		t.Fatalf("gateway via the dial-in uplink: %v", hub.gw.seen)
	}
	// A node with another certificate cannot connect under that name.
	other := t.TempDir()
	id, _ := nodeIdentity(other)
	conn, err := dialHub(ctx, id, ln.Addr().String(), jc.HubFingerprint, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeHello(conn, hello{Type: "connect", Name: "lab-box"})
	if rep, _ := readHello(conn); rep.Type == "ok" {
		t.Fatal("an unknown certificate was accepted")
	}
	conn.Close()
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{"Work-Station": "work-station", "gpu.lab.example.com": "gpu-lab-example-com", "  a__b ": "a-b", "üñí": ""} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q, want %q", in, got, want)
		}
	}
}
