package nodes

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"paddock/internal/agentd"
)

// fakeOnline registers a node named name whose agentd is api, as if it
// were connected.
func fakeOnline(h *Hub, name string, api *httptest.Server) *node {
	n := newNode(h, Record{Name: name, Kind: KindSSH, Host: name})
	n.remote = &agentd.Remote{Base: api.URL, HTTP: api.Client()}
	n.state = StatusOnline
	h.mu.Lock()
	h.nodes[name] = n
	h.mu.Unlock()
	return n
}

// The Hub forwards an install and its status to the node's own agentd;
// "local" is the Hub itself; an offline or unknown node says so.
func TestInstallOnNode(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	nodeAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(b)))
		mu.Unlock()
		running := r.Method == http.MethodPost
		_ = json.NewEncoder(w).Encode(agentd.InstallJob{Agent: "codex", Via: "npm", Cmd: "npm i -g codex", Running: running, OK: !running, Log: "$ npm i -g codex\n"})
	}))
	defer nodeAPI.Close()
	hub := startHub(t, t.TempDir(), 0)
	fakeOnline(hub.h, "gpu", nodeAPI)
	off := newNode(hub.h, Record{Name: "laptop", Kind: KindDialIn})
	hub.h.mu.Lock()
	hub.h.nodes["laptop"] = off
	hub.h.mu.Unlock()

	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	call := func(method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, api.URL+path, strings.NewReader(body))
		res, err := api.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	code, body := call("POST", "/v1/nodes/gpu/agents/codex/install", `{"via":"npm"}`)
	var j agentd.InstallJob
	if json.Unmarshal([]byte(body), &j); code != 200 || !j.Running || j.Agent != "codex" || j.Via != "npm" {
		t.Fatalf("install on the node: %d %s", code, body)
	}
	code, body = call("GET", "/v1/nodes/gpu/agents/codex/install", "")
	j = agentd.InstallJob{}
	if json.Unmarshal([]byte(body), &j); code != 200 || j.Running || !j.OK {
		t.Fatalf("status on the node: %d %s", code, body)
	}
	mu.Lock()
	got := strings.Join(seen, "\n")
	mu.Unlock()
	if want := "POST /v1/agents/codex/install {\"via\":\"npm\"}\nGET /v1/agents/codex/install "; got != want {
		t.Fatalf("the node's agentd saw\n%s\nwant\n%s", got, want)
	}

	// The Hub itself: its own agentd, which knows no installer of "fake".
	if code, body = call("POST", "/v1/nodes/local/agents/fake/install", `{}`); code < 400 || !strings.Contains(body, "no installer known for fake") {
		t.Fatalf("install on the hub: %d %s", code, body)
	}
	if code, body = call("GET", "/v1/nodes/local/agents/fake/install", ""); code != 404 || !strings.Contains(body, "no install of fake") {
		t.Fatalf("status on the hub: %d %s", code, body)
	}
	if code, body = call("POST", "/v1/nodes/laptop/agents/codex/install", `{}`); code < 400 || !strings.Contains(body, "offline") {
		t.Fatalf("offline node: %d %s", code, body)
	}
	if code, body = call("POST", "/v1/nodes/nope/agents/codex/install", `{}`); code < 400 || !strings.Contains(body, "no node nope") {
		t.Fatalf("unknown node: %d %s", code, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("only the two calls for gpu go to its agentd: %v", seen)
	}
}

// The Hub's own entry carries the versions it detected, as a node's does.
func TestHubReportsItsVersions(t *testing.T) {
	hub := startHub(t, t.TempDir(), 0)
	// After the Hub's own detection, which would write over the test's.
	waitFor(t, "the hub's detection", func() bool {
		hub.h.mu.Lock()
		defer hub.h.mu.Unlock()
		return hub.h.agents != nil
	})
	hub.h.mu.Lock()
	hub.h.agents = []AgentInfo{{ID: "fake", Name: "Fake", Installed: true, Version: "1.2.3"}, {ID: "other", Name: "Other", Installed: true, Version: "0.9"}}
	hub.h.mu.Unlock()
	st := hub.h.Statuses()[0]
	if st.Kind != KindHub || st.Info == nil {
		t.Fatalf("first status %+v", st)
	}
	vers := map[string]string{}
	for _, a := range st.Info.Agents {
		vers[a.ID] = a.Version
	}
	if vers["fake"] != "1.2.3" || vers["other"] != "0.9" {
		t.Fatalf("versions %v", vers)
	}
}
