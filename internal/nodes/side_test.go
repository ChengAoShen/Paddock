package nodes

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/team"
)

// A side question about a session on a node: the side thread runs there,
// in the session's directory, marked as a side thread on both machines;
// it has no team bus; the Hub follows it (side=1) but lists it nowhere.
func TestSideOnNode(t *testing.T) {
	hub := startHub(t, t.TempDir(), 0)
	ln, err := hub.h.ListenNodes("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dial := func(ctx context.Context, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", ln.Addr().String())
	}
	home := settledDir(t)
	set := func(o *agentd.Options) { o.Registry = fakeRegistry(t, home) }
	ctx := context.Background()
	code, _, err := hub.h.Invite("")
	if err != nil {
		t.Fatal(err)
	}
	l, err := StartLocal(ctx, LocalOptions{Home: home, Hub: "hub.invalid", Code: code, Name: "desk", Dial: dial, Agentd: set})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	waitFor(t, "the node online", func() bool {
		n := hub.h.node("desk")
		return n != nil && n.status().Status == StatusOnline
	})

	work := filepath.Join(home, "work")
	os.MkdirAll(work, 0o755)
	meta, err := hub.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "desk", Dir: work, Prompt: &agentd.PromptRequest{Text: "main work"}})
	if err != nil {
		t.Fatal(err)
	}
	idle := func(id string) {
		t.Helper()
		waitFor(t, id+" idle", func() bool {
			m, err := hub.m.Session(id)
			return err == nil && m.Status == agentd.StatusIdle && m.Turns > 0
		})
	}
	idle(meta.ID)
	st, err := hub.team.AskSide(ctx, meta.ID, team.SideRequest{Text: "what is it doing?"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(st.Session, "desk_") {
		t.Fatalf("the side thread is not on the node: %+v", st)
	}
	idle(st.Session)
	local := strings.TrimPrefix(st.Session, "desk_")
	nm, err := l.m.Session(local)
	if err != nil || nm.SideOf != meta.ID || nm.Dir != work || nm.PermissionMode != agentd.ModePlan || len(nm.MCP) != 0 {
		t.Fatalf("on the node: %+v %v", nm, err)
	}
	if hm, _ := hub.m.Session(st.Session); hm.SideOf != meta.ID {
		t.Errorf("the Hub's copy: %+v", hm)
	}

	// The Hub's list leaves it out; with side=1 it is there.
	api := httptest.NewServer(hub.m.Handler())
	defer api.Close()
	list := func(q string) map[string]bool {
		res, err := http.Get(api.URL + "/v1/sessions" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var ms []agentd.Meta
		json.NewDecoder(res.Body).Decode(&ms)
		out := map[string]bool{}
		for _, m := range ms {
			out[m.ID] = true
		}
		return out
	}
	if l := list(""); !l[meta.ID] || l[st.Session] {
		t.Errorf("the Hub's list %v", l)
	}
	if l := list("?side=1"); !l[st.Session] {
		t.Errorf("side=1 %v", l)
	}

	// The node's own list too: its sync asks with side=1.
	n := hub.h.node("desk")
	r := n.api()
	var ms []agentd.Meta
	if err := r.Do(ctx, "GET", "/v1/sessions", nil, &ms); err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.ID == local {
			t.Error("the node lists the side thread")
		}
	}
	n.refresh(ctx, r, false)
	n.mu.Lock()
	_, kept := n.metas[st.Session]
	n.mu.Unlock()
	if !kept {
		t.Error("the Hub lost the side thread at the node's sync")
	}
}
