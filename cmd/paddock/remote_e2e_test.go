package main

// End-to-end test of remote access with real processes: a hub and a
// client (`paddock hub`, `paddock join`, `paddock remote`, each with its
// own PADDOCK_HOME) talking over the LAN and through the relay Worker
// running under `wrangler dev`.
//
//	PADDOCK_E2E=1 go test ./cmd/paddock -run E2E -v
//
// starts `npx wrangler dev` in relay/ itself (needs `npm install` there);
// set PADDOCK_RELAY_URL=ws://127.0.0.1:8787 to use one already running.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRemoteE2E(t *testing.T) {
	if os.Getenv("PADDOCK_E2E") == "" {
		t.Skip("set PADDOCK_E2E=1 to run (starts wrangler dev)")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "paddock")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	relayURL := os.Getenv("PADDOCK_RELAY_URL")
	if relayURL == "" {
		relayURL = startWrangler(t)
	}

	// A stand-in agentd with an approval waiting.
	agentdLn, _ := net.Listen("tcp", "127.0.0.1:0")
	go http.Serve(agentdLn, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			w.Write([]byte(`[{"id":"e2e-agent"}]`))
		case "/v1/approvals":
			w.Write([]byte(`[{"id":"ap1"}]`))
		default:
			w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer agentdLn.Close()

	hubHome, devHome := filepath.Join(dir, "hub"), filepath.Join(dir, "dev")
	port := freePort(t)
	listen := fmt.Sprintf("127.0.0.1:%d", port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub := exec.CommandContext(ctx, bin, "hub", "start", "--only", "devices", "--listen", listen, "--relay", relayURL, "--no-mdns", "--agentd", agentdLn.Addr().String())
	hub.Env = append(os.Environ(), "PADDOCK_HOME="+hubHome)
	hubLog := &syncBuffer{}
	hub.Stdout, hub.Stderr = hubLog, hubLog
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		hub.Wait()
		if t.Failed() {
			t.Logf("hub log:\n%s", hubLog.String())
		}
	}()
	waitUntil(t, func() bool { return strings.Contains(hubLog.String(), "relay connected") })

	run := func(home string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Env = append(os.Environ(), "PADDOCK_HOME="+home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("paddock %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	offer := func(perm string) string {
		var o struct{ URL string }
		json.Unmarshal([]byte(run(hubHome, "devices", "pair", "--json", "--perm", perm, "--listen", listen, "--relay", relayURL)), &o)
		return o.URL
	}

	// Pair through the relay, then use the Hub through the relay.
	out := run(devHome, "hub", "connect", "--via", "relay", "--name", "e2e-phone", offer("full"))
	if !strings.Contains(out, "(full)") {
		t.Fatalf("join: %s", out)
	}
	out = run(devHome, "hub", "call", "--via", "relay", "http://agentd/v1/agents")
	if !strings.Contains(out, "via relay") || !strings.Contains(out, "e2e-agent") {
		t.Fatalf("remote via relay: %s", out)
	}
	out = run(devHome, "hub", "call", "--via", "relay", "http://hub/v1/whoami")
	if !strings.Contains(out, "e2e-phone") {
		t.Fatalf("whoami: %s", out)
	}
	// The same device over the LAN (direct TCP, no relay).
	out = run(devHome, "hub", "call", "--via", "direct", "http://agentd/v1/agents")
	if !strings.Contains(out, "e2e-agent") {
		t.Fatalf("remote via LAN: %s", out)
	}
	out = run(devHome, "hub", "call", "--via", "relay", "ping")
	if !strings.Contains(out, "pong") {
		t.Fatalf("ping: %s", out)
	}

	// A second device pairs over the LAN with view-only permission.
	dev2 := filepath.Join(dir, "dev2")
	run(dev2, "hub", "connect", "--via", "direct", "--name", "viewer", offer("view"))
	cmd := exec.Command(bin, "hub", "call", "--via", "relay", "-X", "POST", "-d", "{}", "http://agentd/v1/sessions")
	cmd.Env = append(os.Environ(), "PADDOCK_HOME="+dev2)
	if b, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(b), "403") {
		t.Fatalf("view-only device started a session: %v %s", err, b)
	}

	// A third pairs through the relay with the short code (the Hub opens
	// its rendezvous within a Watch round), and then uses the Hub.
	var short struct{ Short string }
	json.Unmarshal([]byte(run(hubHome, "devices", "pair", "--json", "--perm", "approve", "--listen", listen, "--relay", relayURL)), &short)
	if !strings.HasPrefix(short.Short, "paddock://p/1") {
		t.Fatalf("no short code: %+v", short)
	}
	time.Sleep(3 * time.Second)
	dev3 := filepath.Join(dir, "dev3")
	if out := run(dev3, "hub", "connect", "--via", "relay", "--name", "short", short.Short); !strings.Contains(out, "(approve)") {
		t.Fatalf("join with the short code: %s", out)
	}
	if out := run(dev3, "hub", "call", "--via", "relay", "http://hub/v1/whoami"); !strings.Contains(out, "short") {
		t.Fatalf("whoami after the short code: %s", out)
	}

	// Revoke the first device: the relay and the Hub both refuse it.
	id := strings.Fields(strings.Split(run(hubHome, "devices"), "\n")[3])[0] // newest first: short, viewer, then e2e-phone
	run(hubHome, "devices", "revoke", id)
	time.Sleep(3 * time.Second)
	cmd = exec.Command(bin, "hub", "call", "--via", "relay", "ping")
	cmd.Env = append(os.Environ(), "PADDOCK_HOME="+devHome)
	if b, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("revoked device still reaches the hub: %s", b)
	}
	cmd = exec.Command(bin, "hub", "call", "--via", "direct", "ping")
	cmd.Env = append(os.Environ(), "PADDOCK_HOME="+devHome)
	if b, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("revoked device still reaches the hub over the LAN: %s", b)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func startWrangler(t *testing.T) string {
	t.Helper()
	port := freePort(t)
	cmd := exec.Command("npx", "wrangler", "dev", "--ip", "127.0.0.1", "--port", fmt.Sprint(port))
	cmd.Dir = filepath.Join("..", "..", "relay")
	log := &syncBuffer{}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start wrangler: %v", err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
		}
	})
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	waitUntil(t, func() bool {
		r, err := http.Get(url)
		if err == nil {
			r.Body.Close()
		}
		return err == nil && r.StatusCode == 200
	})
	return fmt.Sprintf("ws://127.0.0.1:%d", port)
}
