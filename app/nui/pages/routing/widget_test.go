package routing

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The widget's paths are whole (the edges' own), busiest first, at most
// the size's number; each runs who asks → model → account.
func TestTopPaths(t *testing.T) {
	w := &client.Workspace{
		Accounts: []client.Account{{ID: "claude/a", Provider: "claude", Label: "Claude Max"}, {ID: "codex/b", Provider: "codex", Label: "ChatGPT Pro"}},
		Flow: &client.Flow{Windows: map[string][]client.FlowEdge{"today": {
			{Session: "s1", Model: "group/auto", Upstream: "opus", Provider: "claude", AccountID: "a", Requests: 9},
			{Session: "s2", Model: "gpt", Provider: "codex", AccountID: "b", Requests: 4},
			{Session: "s1", Model: "gpt", Provider: "codex", AccountID: "b", Requests: 2},
			{Session: "s2", Model: "gpt", Provider: "codex", AccountID: "b", Requests: 3, Refused: true},
		}}},
	}
	g := client.FoldFlow(w, "today")
	got := topPaths(w, &g, "today", 2)
	want := []flowPath{{"a:s1", "m:opus", "c:claude/a", 9}, {"a:s2", "m:gpt", "c:codex/b", 4}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("%+v", got)
	}
	cg := compactGraph(&g, topPaths(w, &g, "today", 5))
	if len(cg.Cols[client.ColRoute]) != 0 || len(cg.Cols[client.ColAsk]) != 2 || len(cg.Cols[client.ColModel]) != 2 || len(cg.Links) != 5 {
		t.Fatalf("compact graph %+v", cg)
	}
	if cg.Cols[client.ColModel][0].Requests != 9 {
		t.Fatalf("model requests %+v", cg.Cols[client.ColModel])
	}
}

func widgetApp(t *testing.T, src client.Source, size nui.WidgetSize) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/", Sync: true})
	t.Cleanup(a.Close)
	for range 3 {
		ui.NewTester(func(*ui.Context) {}, 10, 10).Frame()
	}
	p := &nui.Page{App: a}
	tt := ui.NewTester(func(c *ui.Context) {
		if w := a.Workspace(); w != nil {
			ui.Column(c).Width(360).Children(func() { flowWidget(c, p, w, size) })
		}
	}, 400, 400)
	for range 4 {
		tt.Frame()
	}
	return tt
}

// The widget draws today's paths on its own, the routing page never
// opened, and says what it counts.
func TestFlowWidget(t *testing.T) {
	tt := widgetApp(t, client.NewMock(false), nui.WidgetMedium)
	if !tt.HasText("busiest 5") || !tt.HasText("Claude Max") {
		t.Fatalf("%q", tt.Texts())
	}
}

// With nothing routed today it is one sentence, no empty diagram.
type noFlow struct{ *client.Mock }

func (s noFlow) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Flow = nil
		w = &cp
	}
	return w, err
}

func TestFlowWidgetEmpty(t *testing.T) {
	tt := widgetApp(t, noFlow{client.NewMock(false)}, nui.WidgetMedium)
	if !tt.HasText("No requests routed today.") {
		t.Fatalf("%q", tt.Texts())
	}
}
