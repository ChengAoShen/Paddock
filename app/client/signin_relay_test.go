package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// freePort is a loopback port nothing listens on just now.
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	return port
}

// pasteHub answers /paddock/signin/{id}/paste as the Hub would, keeping
// what was pasted; refuse, when set, is its answer instead.
type pasteHub struct {
	mu     sync.Mutex
	pasted []string
	refuse string
}

func (h *pasteHub) serve(t *testing.T) *Live {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/paddock/signin/s1/paste" {
			http.NotFound(w, r)
			return
		}
		var req struct{ Text string }
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		h.mu.Lock()
		h.pasted = append(h.pasted, req.Text)
		refuse := h.refuse
		h.mu.Unlock()
		if refuse != "" {
			http.Error(w, refuse, http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"id":"s1","kind":"codex","state":"done","user":"me@example.com"}`))
	}))
	t.Cleanup(srv.Close)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	t.Cleanup(func() { l.Close() })
	return l
}

func (h *pasteHub) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.pasted...)
}

func codexSignIn(port string) *SignIn {
	return &SignIn{ID: "s1", Kind: "codex", State: "waiting", Paste: true,
		URL: "https://auth.openai.com/oauth/authorize?client_id=x&redirect_uri=http%3A%2F%2Flocalhost%3A" + port + "%2Fauth%2Fcallback&state=st"}
}

var testPages = RelayPages{Done: "Signed in. Go back to Paddock.", Failed: "The sign-in did not finish. Go back to Paddock."}

func get(t *testing.T, u string) (int, string) {
	t.Helper()
	c := http.Client{Timeout: 10 * time.Second}
	res, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// The browser coming back to this machine is handed to the Hub whole,
// shown it is done, and the port is let go.
func TestRelayForwards(t *testing.T) {
	hub := &pasteHub{}
	l := hub.serve(t)
	port := freePort(t)
	results := make(chan *SignIn, 1)
	r, err := RelayCallback(codexSignIn(port), func(ctx context.Context, text string) (*SignIn, error) {
		return l.PasteSignIn(ctx, "s1", text)
	}, func(s *SignIn, err error) {
		if err != nil {
			t.Errorf("result %v", err)
		}
		results <- s
	}, testPages)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// nothing but the callback's path is taken
	if code, _ := get(t, "http://127.0.0.1:"+port+"/favicon.ico"); code != http.StatusNotFound {
		t.Fatalf("favicon %d", code)
	}
	code, body := get(t, "http://127.0.0.1:"+port+"/auth/callback?code=c0de&state=st")
	if code != http.StatusOK || !strings.Contains(body, "Signed in. Go back to Paddock.") {
		t.Fatalf("%d %s", code, body)
	}
	if got := hub.got(); len(got) != 1 || got[0] != "http://localhost:"+port+"/auth/callback?code=c0de&state=st" {
		t.Fatalf("pasted %q", got)
	}
	select {
	case s := <-results:
		if s == nil || s.State != "done" || s.User != "me@example.com" {
			t.Fatalf("%+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
	}
	// done: the port goes free
	deadline := time.Now().Add(5 * time.Second)
	for {
		ln, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err == nil {
			ln.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the relay still holds the port")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A port taken here leaves the paste box; so does a page that sends the
// browser nowhere on this machine.
func TestRelayPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	paste := func(context.Context, string) (*SignIn, error) { t.Error("pasted"); return nil, nil }
	if r, err := RelayCallback(codexSignIn(port), paste, nil, testPages); err == nil || errors.Is(err, ErrNoCallback) {
		r.Close()
		t.Fatalf("err %v", err)
	}
	for _, s := range []*SignIn{
		{ID: "s1", Kind: "copilot", State: "waiting", URL: "https://github.com/login/device", Code: "AB-12"},
		{ID: "s1", Kind: "claude", State: "waiting", Paste: true, URL: "https://claude.ai/oauth/authorize?redirect_uri=https%3A%2F%2Fconsole.anthropic.com%2Foauth%2Fcode%2Fcallback"},
		{ID: "s1", Kind: "codex", State: "failed", URL: codexSignIn(port).URL},
	} {
		if r, err := RelayCallback(s, paste, nil, testPages); !errors.Is(err, ErrNoCallback) {
			r.Close()
			t.Fatalf("%s: err %v", s.Kind, err)
		}
	}
}

// Canceling the sign-in closes the relay: the port goes free at once.
func TestRelayCancel(t *testing.T) {
	port := freePort(t)
	r, err := RelayCallback(codexSignIn(port), func(context.Context, string) (*SignIn, error) {
		t.Error("pasted")
		return nil, nil
	}, nil, testPages)
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	r.Close() // twice is fine
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("the port is still held: %v", err)
	}
	ln.Close()
}

// A relay the app forgets ends on its own.
func TestRelayTimesOut(t *testing.T) {
	old := RelayWait
	RelayWait = 100 * time.Millisecond
	defer func() { RelayWait = old }()
	port := freePort(t)
	r, err := RelayCallback(codexSignIn(port), nil, nil, testPages)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ln, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err == nil {
			ln.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the relay still holds the port")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The Hub refusing (a view device) shows the browser why, not the
// address, and the relay keeps listening for another try.
func TestRelayRefused(t *testing.T) {
	hub := &pasteHub{refuse: `forbidden: device permission is "full"`}
	l := hub.serve(t)
	port := freePort(t)
	var errs []error
	var mu sync.Mutex
	r, err := RelayCallback(codexSignIn(port), func(ctx context.Context, text string) (*SignIn, error) {
		return l.PasteSignIn(ctx, "s1", text)
	}, func(s *SignIn, err error) { mu.Lock(); errs = append(errs, err); mu.Unlock() }, testPages)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	code, body := get(t, "http://127.0.0.1:"+port+"/auth/callback?code=c0de&state=st")
	if code != http.StatusBadRequest || !strings.Contains(body, "The sign-in did not finish") ||
		!strings.Contains(body, "device permission is &#34;full&#34;") || strings.Contains(body, "c0de") {
		t.Fatalf("%d %s", code, body)
	}
	mu.Lock()
	if len(errs) != 1 || errs[0] == nil {
		t.Fatalf("errs %v", errs)
	}
	mu.Unlock()
	hub.mu.Lock()
	hub.refuse = ""
	hub.mu.Unlock()
	if code, body := get(t, "http://127.0.0.1:"+port+"/auth/callback?code=c0de&state=st"); code != http.StatusOK || !strings.Contains(body, "Signed in") {
		t.Fatalf("again: %d %s", code, body)
	}
}

// A visit under another host name (a rebound name's page) is not
// handed on.
func TestRelayOtherHost(t *testing.T) {
	hub := &pasteHub{}
	l := hub.serve(t)
	port := freePort(t)
	r, err := RelayCallback(codexSignIn(port), func(ctx context.Context, text string) (*SignIn, error) {
		return l.PasteSignIn(ctx, "s1", text)
	}, nil, testPages)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+port+"/auth/callback?code=c0de&state=st", nil)
	req.Host = "evil.example:" + port
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound || len(hub.got()) != 0 {
		t.Fatalf("%d, pasted %q", res.StatusCode, hub.got())
	}
}
