package client

import (
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

// countHub answers a workspace read and counts the requests by path.
type countHub struct {
	mu       sync.Mutex
	n        map[string]int
	sessions string
}

// newCountHub serves in process (at http://hub), in a synctest bubble too.
func newCountHub() (*countHub, *http.Client) {
	h := &countHub{n: map[string]int{}, sessions: "[]"}
	c := streamClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.n[r.Method+" "+r.URL.Path]++
		sessions := h.sessions
		h.mu.Unlock()
		switch r.URL.Path {
		case "/v1/agents", "/v1/approvals", "/v1/attention", "/v1/nodes", "/v1/teams":
			io.WriteString(w, "[]")
		case "/v1/sessions":
			io.WriteString(w, sessions)
		case "/v1/defaults", "/v1/library":
			io.WriteString(w, "{}")
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"m"}]}`)
		case "/v1/settings/timezone":
			io.WriteString(w, `{"tz":"Asia/Shanghai"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	return h, c
}

func (h *countHub) count(k string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n[k]
}

func (h *countHub) reset() {
	h.mu.Lock()
	h.n = map[string]int{}
	h.mu.Unlock()
}

// The lists that seldom change are read once, not with every workspace,
// and again after this device changed something on the Hub.
func TestSlowListsKeptUntilAWrite(t *testing.T) {
	h, c := newCountHub()
	l := NewLive(LiveOptions{Agentd: "http://hub", Gateway: "http://hub", HTTP: c})
	defer l.Close()
	for range 3 {
		if _, err := l.Workspace(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	slow := []string{"GET /v1/agents", "GET /v1/defaults", "GET /v1/library", "GET /v1/nodes", "GET /v1/models", "GET /v1/settings/timezone"}
	for _, k := range slow {
		if n := h.count(k); n != 1 {
			t.Errorf("%s: %d requests over 3 reads, want 1", k, n)
		}
	}
	if n := h.count("GET /v1/sessions"); n != 3 {
		t.Errorf("sessions: %d requests over 3 reads, want 3", n)
	}
	// An action of this device: the kept lists are read again.
	if _, err := l.SetTimeZone(t.Context(), "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Workspace(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, k := range slow {
		// (the write also wakes the watcher, whose read may be among them)
		if n := h.count(k); n < 2 {
			t.Errorf("after a write, %s was not read again", k)
		}
	}
}

// Back in front, the watcher asks the Hub whether its board changed before
// it reads the whole workspace: nothing changed, nothing else is read; a
// change, and it is read whole.
func TestResumeProbesBeforeAWholeRead(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		defer SetForeground(true)
		h, c := newCountHub()
		l := NewLive(LiveOptions{Agentd: "http://hub", Gateway: "http://hub", HTTP: c, Kind: "hub",
			Link: func() (string, string) { return "relay", "full" }})
		defer l.Close()
		if _, err := l.Workspace(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.reset()
		resume := func() {
			SetForeground(false)
			SetForeground(true)
			deadline := time.Now().Add(3 * time.Second)
			for h.count("GET /v1/sessions") == 0 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(300 * time.Millisecond) // a whole read, if one follows
		}
		resume()
		if n := h.count("GET /v1/sessions"); n == 0 {
			t.Fatal("coming back did not ask the Hub")
		}
		for _, k := range []string{"GET /v1/teams", "GET /v1/agents", "GET /v1/nodes", "GET /v1/conversations/hidden"} {
			if n := h.count(k); n != 0 {
				t.Fatalf("nothing changed, yet %s was read %d times", k, n)
			}
		}
		h.mu.Lock()
		h.sessions = `[{"id":"s1","agent":"claude","dir":"/tmp/p","status":"idle"}]`
		h.mu.Unlock()
		h.reset()
		resume()
		if n := h.count("GET /v1/teams"); n != 1 {
			t.Fatalf("the board changed: the workspace was read whole %d times, want 1", n)
		}
	})
}
