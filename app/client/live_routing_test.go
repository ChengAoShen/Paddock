package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/gateway"
)

// routingGW is a real gateway over fake chat upstreams: three providers,
// one model each, no real account.
func routingGW(t *testing.T) (*Live, *httptest.Server) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gateway.json")
	old := gateway.SettingsPath
	gateway.SettingsPath = func() string { return path }
	t.Cleanup(func() { gateway.SettingsPath = old })
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(up.Close)
	prov := func(id, model string) config.Provider {
		return config.Provider{ID: id, Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"sk-" + id}, Models: []string{model}}
	}
	f := false
	g, errs := gateway.New(&config.Config{Discover: &f, Providers: []config.Provider{prov("big", "claude-opus-5-5"), prov("mid", "claude-sonnet-5"),
		prov("small", "claude-haiku-5")}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	l := NewLive(LiveOptions{Gateway: s.URL, Agentd: "http://127.0.0.1:1"})
	t.Cleanup(func() { l.Close() })
	return l, s
}

func TestLiveRoutingOps(t *testing.T) {
	l, s := routingGW(t)
	ctx := context.Background()
	st, err := l.gateway.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Groups) != 4 || !st.Groups[0].Automatic || st.Groups[0].ID != "auto" || st.Groups[0].Picks["heavy"] != "big/claude-opus-5-5" {
		t.Fatalf("groups %+v", st.Groups)
	}
	if ms := modelList(nil, st.Groups); !ms[0].Automatic || ms[0].Hint == "" {
		t.Errorf("models %+v", ms)
	}
	// Create, refuse a second, use it from another, refuse deleting it.
	if err := l.PutGroup(ctx, Group{ID: "coding", Models: []string{"mid/claude-sonnet-5"}, Strategy: "order"}, true); err != nil {
		t.Fatal(err)
	}
	if err := l.PutGroup(ctx, Group{ID: "coding", Models: []string{"mid/claude-sonnet-5"}}, true); err == nil {
		t.Error("a second coding")
	}
	if err := l.PutGroup(ctx, Group{ID: "review", Tiers: &Tiers{Light: "group/fast", Heavy: "group/coding"}}, true); err != nil {
		t.Fatal(err)
	}
	var inUse *InUse
	if err := l.DeleteGroup(ctx, "coding", false); !errors.As(err, &inUse) || inUse.UsedBy[0] != "group/review" {
		t.Errorf("delete in use: %v", err)
	}
	// The dry run.
	res, err := l.TryRoute(ctx, "group/auto", "heavy")
	if err != nil || res.Tier != "heavy" || res.Seats[0].Model != "claude-opus-5-5" || !strings.HasPrefix(res.Decision, "heavy: ") {
		t.Errorf("try %+v %v", res, err)
	}
	// A request, then the flow counts it.
	req, _ := http.NewRequest("POST", s.URL+"/v1/messages", strings.NewReader(`{"model":"group/best","max_tokens":5,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("x-paddock-session", "s1")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("ask: %v %v", err, resp)
	}
	f := l.gateway.Flow(ctx)
	if f == nil || len(f.Windows["5m"]) != 1 || f.Windows["5m"][0].Session != "s1" || f.Windows["5m"][0].Upstream != "claude-opus-5-5" {
		t.Fatalf("flow %+v", f)
	}
	if rs := l.gateway.Routes(ctx); len(rs) != 1 || rs[0].Decision == "" || rs[0].Session != "s1" || rs[0].AccountID == "" {
		t.Errorf("routes %+v", rs)
	}
	// Export, change, import back, undo.
	file, err := l.ExportRouting(ctx)
	if err != nil || strings.Contains(string(file), "sk-") {
		t.Fatalf("export %s %v", file, err)
	}
	if err := l.DeleteGroup(ctx, "review", false); err != nil {
		t.Fatal(err)
	}
	pv, err := l.ImportRouting(ctx, file, nil, false)
	if err != nil || len(pv.Added) != 1 || pv.Added[0] != "review" || pv.Applied {
		t.Fatalf("preview %+v %v", pv, err)
	}
	if pv, err = l.ImportRouting(ctx, file, nil, true); err != nil || !pv.Applied {
		t.Fatalf("apply %+v %v", pv, err)
	}
	if err := l.UndoImport(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ = l.gateway.Status(ctx)
	for _, g := range st.Groups {
		if g.ID == "review" {
			t.Error("undo kept review")
		}
	}
	if _, err := l.ImportRouting(ctx, []byte(`{"groups":[]}`), nil, false); !errors.Is(err, ErrNotRouting) {
		t.Errorf("not a routing file: %v", err)
	}
}

func TestMockRoutingOps(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	ctx := context.Background()
	if err := m.PutGroup(ctx, Group{ID: "docs", Models: []string{"claude/claude-sonnet-5-5"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := m.PutGroup(ctx, Group{ID: "best"}, true); err == nil {
		t.Error("created an automatic name")
	}
	// Pin best, then reset it.
	if err := m.PutGroup(ctx, Group{ID: "best", Models: []string{"codex/gpt-6.2-sol"}, Auto: true}, false); err != nil {
		t.Fatal(err)
	}
	w, _ := m.Workspace(ctx)
	if g := findGroup(w, "best"); !g.Customised || g.Picks[""] != "codex/gpt-6.2-sol" {
		t.Errorf("pinned %+v", g)
	}
	if err := m.DeleteGroup(ctx, "best", false); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	if g := findGroup(w, "best"); g.Customised || g.Picks[""] != "claude/claude-opus-5-5" {
		t.Errorf("reset %+v", g)
	}
	var inUse *InUse
	if err := m.DeleteGroup(ctx, "cheap", false); !errors.As(err, &inUse) {
		t.Errorf("cheap is long-context's fallback: %v", err)
	}
	file, _ := m.ExportRouting(ctx)
	pv, err := m.ImportRouting(ctx, []byte(`{"paddock_routing":1,"groups":[{"id":"x","models":["nowhere/m","claude/claude-opus-5-5"]}]}`), nil, false)
	if err != nil || len(pv.Missing) != 1 || pv.Added[0] != "x" {
		t.Errorf("preview %+v %v", pv, err)
	}
	if !strings.Contains(string(file), `"docs"`) {
		t.Errorf("export %s", file)
	}
	res, _ := m.TryRoute(ctx, "group/auto", "short")
	if res.Tier != "light" || res.Decision == "" {
		t.Errorf("try %+v", res)
	}
}

func findGroup(w *Workspace, id string) Group {
	for _, g := range w.Groups {
		if g.ID == id {
			return g
		}
	}
	return Group{}
}
