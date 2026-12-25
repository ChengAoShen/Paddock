package nui_test

import (
	"context"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The example page of docs/MYGO1.md (“页面用的 API”), kept here so that it
// builds and works. Change both together.

func init() {
	nui.Register(nui.PageDef{Head: "example", Title: "Example", MaxWidth: 760, View: examplePage})
}

// exampleState outlives the page: what the person typed is there again.
type exampleState struct{ query *ui.Signal[string] }

func examplePage(p *nui.Page) {
	k := nui.Tok()
	st := nui.StateOf(p.App, "example", func() *exampleState { return &exampleState{ui.NewSignal("")} })
	list := nui.PickList(p, func(w *client.Workspace) []client.Agent {
		return filterAgents(w.Agents, st.query.Get())
	})
	rules := nui.Load(p, "example:rules", func(ctx context.Context, src client.Source) (int, error) { return 3, nil })
	nui.PageHead(nui.T("Example"), func() string { return nui.T("{0} agents", len(list.Get())) }, func() {
		nui.Btn(nui.T("New…"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(func() { p.App.OpenNew(nui.NewAt{}) })
	})
	nui.SearchField(st.query, nui.T("Search"))
	nui.CardList(func() {
		nui.SettingRow(nui.T("Notify when done"), "", func() {
			nui.Toggle(func() bool { return p.App.Settings().Notify.Done }, func(on bool) {
				p.App.SaveSettings(func(s *nui.Settings) { s.Notify.Done = on })
			}).Label(nui.T("Notify when done"))
		})
	})
	nui.LoadedView(rules, func() { ui.Textf("%d rules", ui.NewMemo(rules.Value)) })
	ui.Show(func() bool { return len(list.Get()) == 0 }, func() { nui.Empty(nui.T("No agents yet"), nil) })
	ui.For(list, func(a client.Agent) string { return a.ID }, func(a client.Agent) {
		row := kit.ListRow().Style(s.Hover(s.TextColor(k.AccentInk))).Label(a.Name).Children(func() {
			nui.Mark(a.Icon, a.ProgramName, 18)
			ui.Text(nui.RoleName(a)).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			nui.StatusDot(a.Shown(), 7)
		}).OnClick(func() { p.App.OpenAgent(a) })
		nui.ContextMenu(row, p.App.NodeMenu(nui.NodeOfAgent(ui.Untrack(p.Workspace), a)))
	})
}

func filterAgents(all []client.Agent, q string) []client.Agent {
	var out []client.Agent
	for _, a := range all {
		if q == "" || a.Name == q {
			out = append(out, a)
		}
	}
	return out
}

func TestExamplePage(t *testing.T) {
	a, b := newApp(t, "/example")
	tt := window(t, a, 1200, 1400)
	if !tt.HasText("3 rules") {
		t.Fatalf("texts %q", tt.Texts())
	}
	was := b.Settings().Notify.Done
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Notify when done")
	if !ok {
		t.Fatal("no switch")
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + 5, Y: sw.Bounds.Y + 5})
	if b.Settings().Notify.Done == was {
		t.Error("the switch saved nothing")
	}
	click(t, tt, "Search")
	tt.Type("Backend")
	if !tt.HasText("1 agents") {
		t.Errorf("not filtered: %q", tt.Texts())
	}
}
