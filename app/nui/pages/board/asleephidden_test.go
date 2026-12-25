package board

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/pages/board/graph"
)

// someAsleepSource puts one team's agents to sleep.
type someAsleepSource struct{ *sample.Mock }

func (s someAsleepSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil || len(w.Tasks) < 2 {
		return w, err
	}
	sleepy := w.Tasks[len(w.Tasks)-1].ID
	for i := range w.Agents {
		if w.Agents[i].TaskID == sleepy {
			w.Agents[i].Asleep, w.Agents[i].Status = true, client.StatusStopped
		}
	}
	w.Attention = nil
	return w, err
}

// A team all asleep is not hidden: its lead stays in its project (a stopped
// project never vanishes); its idle members are counted, and Show shows
// them.
func TestGraphKeepsAsleepTeam(t *testing.T) {
	src := someAsleepSource{sample.New(false)}
	a, tt := boardAt(t, src, "en", "/board", 1440)
	w := workspace(t, src)
	lead := w.Tasks[len(w.Tasks)-1].Lead
	drawn := func() map[string]bool {
		ids := map[string]bool{}
		for _, n := range graph.Debug(a).Nodes {
			if n.Agent != nil {
				ids[n.Agent.ID] = true
			}
		}
		return ids
	}
	if !drawn()[lead] {
		t.Fatalf("the lead %s of a team all asleep is not on the graph", lead)
	}
	// It says so in the corner's row, beside the zoom, not over the cards.
	line, ok := accessWith(tt, "idle members hidden")
	zoom, ok2 := tt.AccessNamed(nui.KeysText("Zoom out (⌘−)"))
	if !ok || !ok2 || line.X+line.W > zoom.Bounds.X || line.Y+line.H/2 != zoom.Bounds.Y+zoom.Bounds.H/2 {
		t.Errorf("the idle members' line %v is not in the row of the zoom %v", line, zoom.Bounds)
	}
	n := len(drawn())
	nuitest.Click(t, tt, "Show")
	nuitest.Want(t, tt, "Idle members shown")
	if len(drawn()) <= n {
		t.Errorf("Show shows no more agents: %d, then %d", n, len(drawn()))
	}
}

// accessWith is where the element whose name holds s is.
func accessWith(tt *ui.Tester, s string) (ui.Rect, bool) {
	for _, x := range tt.AccessAll() {
		if strings.Contains(x.Name, s) {
			return x.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// The strip at the board's foot has the one bar of a quota: its colour by
// what is left, a balance without a bar.
func TestQuotaStripSaysWhatIsLeft(t *testing.T) {
	v := quotaOf(client.Account{Icon: "openai", Windows: []client.QuotaWindow{{Kind: "5h", UsedPercent: 80}, {Kind: "weekly", UsedPercent: 10}}})
	if v.left != 20 || nui.QuotaLevel(v.left) != nui.ToneError || !strings.HasPrefix(v.foot, nui.T("5 hours")) {
		t.Errorf("%+v", v)
	}
	if v := quotaOf(client.Account{Windows: []client.QuotaWindow{{Kind: "balance", Balance: 12}}}); v.left != -1 || v.right != "$12" {
		t.Errorf("a balance: %+v", v)
	}
}
