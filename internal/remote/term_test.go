//go:build unix

package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// termAgentd is a real agentd whose shell is /bin/sh, with one session
// (its agent cannot start: terminals do not need it).
func termAgentd(t *testing.T) (addr, session string) {
	t.Helper()
	reg, _ := agentd.LoadRegistry(t.TempDir())
	reg.Add(agentd.Agent{ID: "none", Name: "None", Command: "/nonexistent/agent"})
	m, err := agentd.New(agentd.Options{Home: t.TempDir(), Registry: reg, Shell: "/bin/sh"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	meta, err := m.Create(context.Background(), agentd.CreateRequest{Agent: "none", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://"), meta.ID
}

type termOut struct {
	mu   sync.Mutex
	b    strings.Builder
	done chan struct{}
}

func collect(tc *agentd.TermConn) *termOut {
	o := &termOut{done: make(chan struct{})}
	go func() {
		defer close(o.done)
		buf := make([]byte, 4096)
		for {
			n, err := tc.Read(buf)
			o.mu.Lock()
			o.b.Write(buf[:n])
			o.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return o
}

func (o *termOut) wait(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		ok := strings.Contains(o.b.String(), want)
		o.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	t.Fatalf("no %q in %q", want, o.b.String())
}

func (o *termOut) has(s string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Contains(o.b.String(), s)
}

// TestTerminalStream reaches a session's shell from paired devices through
// the "term" stream service, over the relay (Noise + mux) and the LAN: a
// full device starts it and types; a view-only device watches the same
// terminal but cannot type or start one; the local client gets the same
// API over agentd's WebSocket.
func TestTerminalStream(t *testing.T) {
	e := newEnv(t)
	addr, session := termAgentd(t)
	e.srv.HandleStream(ServiceTerm, pairing.PermView, TermService(addr))
	ctx := context.Background()

	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	full := connect(t, dev, store, rec, relay.RouteRelay, nil)
	tc, err := full.Terminal(ctx, agentd.TermOpen{Session: session, Name: "shell", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	if info := tc.Info(); info.Session != session || info.Kind != agentd.TermShell || info.Cols != 100 || tc.Readonly() {
		t.Fatalf("info %+v readonly=%v", info, tc.Readonly())
	}
	out := collect(tc)
	tc.Write([]byte("stty size; echo hi-$((40+2))\n"))
	out.wait(t, "30 100")
	out.wait(t, "hi-42")
	if err := tc.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	tc.Write([]byte("stty size\n"))
	out.wait(t, "40 120")

	vdev, vstore, vrec := e.pair(t, pairing.PermView, relay.RouteLAN)
	view := connect(t, vdev, vstore, vrec, relay.RouteLAN, nil)
	vc, err := view.Terminal(ctx, agentd.TermOpen{Session: session, Name: "shell", Cols: 20, Rows: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !vc.Readonly() {
		t.Fatal("a view-only device got a writable terminal")
	}
	vout := collect(vc)
	vout.wait(t, "hi-42") // the scrollback
	vc.Write([]byte("echo from-$((1+1))-view\n"))
	tc.Write([]byte("echo from-$((2+3))-full\n"))
	vout.wait(t, "from-5-full")
	out.wait(t, "from-5-full")
	if out.has("from-2-view") {
		t.Fatal("a view-only device typed into the terminal")
	}
	if _, err := view.Terminal(ctx, agentd.TermOpen{Session: session, Name: "other"}); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Fatalf("view-only device started a terminal: %v", err)
	}
	// Through the agentd HTTP service a view device may watch, not type.
	resp, err := view.HTTPClient().Get("http://agentd/v1/sessions/" + session + "/terminals/shell/ws")
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("writable terminal over the agentd service for a view device: %s", resp.Status)
		}
	}

	// On the Hub machine: the same API over agentd's WebSocket.
	lc := Local(LocalOptions{Agentd: addr})
	lt, err := lc.Terminal(ctx, agentd.TermOpen{Session: session, Name: "shell", NoCreate: true})
	if err != nil {
		t.Fatal(err)
	}
	lout := collect(lt)
	lout.wait(t, "from-5-full")
	lt.Close()

	tc.Write([]byte("exit 7\n"))
	<-out.done
	<-vout.done
	if code, ok := tc.ExitCode(); !ok || code != 7 {
		t.Fatalf("exit %d %v", code, ok)
	}
}
