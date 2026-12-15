package sample

import (
	"context"
	"errors"
	"strings"
	"testing"

	"paddock/app/client"
)

func TestMockRoutingOps(t *testing.T) {
	m := New(false)
	defer m.Close()
	ctx := context.Background()
	if err := m.PutGroup(ctx, client.Group{ID: "docs", Models: []string{"claude/claude-sonnet-5-5"}}, true); err != nil {
		t.Fatal(err)
	}
	if err := m.PutGroup(ctx, client.Group{ID: "best"}, true); err == nil {
		t.Error("created an automatic name")
	}
	// Pin best, then reset it.
	if err := m.PutGroup(ctx, client.Group{ID: "best", Models: []string{"codex/gpt-6.2-sol"}, Auto: true}, false); err != nil {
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
	var inUse *client.InUse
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

func findGroup(w *client.Workspace, id string) client.Group {
	for _, g := range w.Groups {
		if g.ID == id {
			return g
		}
	}
	return client.Group{}
}
