package session

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// subColumnOf is the parent of the sub-agent whose conversation a column
// shows; "" for none.
func subColumnOf(a *nui.App) string {
	w := a.Workspace()
	for _, id := range columnsOf(a).ids.Peek() {
		if p, _, ok := parseSubColumn(id); ok {
			return p
		}
		if w == nil {
			continue
		}
		for _, x := range w.Agents {
			if x.ID == id && x.Role == client.RoleSubagent {
				return x.ParentID
			}
		}
	}
	return ""
}

// A program's sub-agent opened from anywhere (nui.OpenAgent: the sidebar,
// the board, ⌘K) is its own conversation, read-only, beside its parent's,
// as its card's "Open its own conversation" is; a sub-agent the workspace does
// not know falls back to the parent.
func TestOpenAgentSubAgentRecord(t *testing.T) {
	a, _ := newApp(t, "/board", false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 2)
	nui.OpenAgentID(a, "a-explore", false)
	frames(tt, 4)
	cs := columnsOf(a)
	if len(cs.ids.Peek()) != 2 || cs.ids.Peek()[0] != "a-lead" || cs.ids.Peek()[1] != "a-explore" {
		t.Fatalf("columns %v, want a-lead and Explore's conversation", cs.ids.Peek())
	}
	if !tt.HasText("Opened by Coordinator · read-only") {
		t.Errorf("no conversation shown: %q", tt.Texts())
	}

	// Not known: the parent opens, as before.
	b, _ := newApp(t, "/board", false)
	bt := window(t, b.View, 1440, 900)
	frames(bt, 2)
	nui.OpenAgent(b, client.Agent{ID: "a-lead:gone", ParentID: "a-lead", Role: client.RoleSubagent}, false)
	frames(bt, 4)
	if got := b.Router.Path(); got != "/session/a-lead" || subColumnOf(b) != "" {
		t.Errorf("no card: route %s, columns %v", got, columnsOf(b).ids)
	}
}

// ⌘K finds a sub-agent and opens its record; the ended ones are listed
// too, eight of the latest.
func TestPaletteSubAgentsAndEnded(t *testing.T) {
	ended := func(m *sample.Mock) client.Source { return endedSubs{m} }
	a, _ := newAppOn(t, ended, "/board", false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 2)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("Explore")
	tt.Frame()
	if err := tt.Click("Sub-agent of Coordinator"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	frames(tt, 4)
	if subColumnOf(a) != "a-lead" {
		t.Fatalf("⌘K did not open its conversation: %v", columnsOf(a).ids.Peek())
	}

	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("Old helper")
	tt.Frame()
	if !tt.HasText("Ended sub-agents") {
		t.Fatalf("no ended sub-agents: %q", tt.Texts())
	}
	n := 0
	for _, s := range tt.Texts() {
		if len(s) > 10 && s[:10] == "Old helper" {
			n++
		}
	}
	if n == 0 || n > 8*2 { // each row may show its label twice (text and its button's name)
		t.Errorf("%d ended rows", n)
	}
	for _, s := range []string{"Old helper 09", "Old helper 10"} {
		if !tt.HasText(s) {
			t.Errorf("the latest %q is not listed: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Old helper 01") {
		t.Error("more than eight ended sub-agents listed")
	}
}

// endedSubs is the sample with ten ended sub-agents of a-lead, the later
// numbered the later.
type endedSubs struct{ *sample.Mock }

func (e endedSubs) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := e.Mock.Workspace(ctx)
	if w != nil {
		w.EndedSubs = nil
		for i := 1; i <= 10; i++ {
			w.EndedSubs = append(w.EndedSubs, client.Agent{ID: fmt.Sprintf("a-lead:old%02d", i), ParentID: "a-lead", TaskID: "t-passkey",
				Name: fmt.Sprintf("Old helper %02d", i), Role: client.RoleSubagent, Program: "claude", ProgramName: "Claude Code",
				Status: client.StatusDone, Ended: true, Updated: time.Now().Add(time.Duration(i-20) * time.Minute)})
		}
	}
	return w, err
}
