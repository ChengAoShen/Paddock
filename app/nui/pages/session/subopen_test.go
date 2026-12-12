package session

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// subColumnOf is the sub-agent record column open, its parent's id; "" for none.
func subColumnOf(a *nui.App) string {
	for _, id := range columnsOf(a).ids {
		if p, _, ok := parseSubColumn(id); ok {
			return p
		}
	}
	return ""
}

// A program's sub-agent opened from anywhere (nui.OpenAgent: the sidebar,
// the board, ⌘K) is its read-only record beside its parent, as a click on
// its card is; a sub-agent with no card falls back to the parent.
func TestOpenAgentSubAgentRecord(t *testing.T) {
	a, _ := newApp(t, "/board", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 2)
	nui.OpenAgentID(a, "a-explore", false)
	frames(tt, 4)
	cs := columnsOf(a)
	if len(cs.ids) != 2 || cs.ids[0] != "a-lead" || subColumnOf(a) != "a-lead" {
		t.Fatalf("columns %v, want a-lead and the Explore record", cs.ids)
	}
	if !tt.HasText("Opened by Coordinator · read-only") {
		t.Errorf("no record shown: %q", tt.Texts())
	}

	// No card for it in the parent: the parent opens, as before.
	b, _ := newApp(t, "/board", false)
	bt := ui.NewTester(b.View, 1440, 900)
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
	ended := func(m *client.Mock) client.Source { return endedSubs{m} }
	a, _ := newAppOn(t, ended, "/board", false)
	tt := ui.NewTester(a.View, 1440, 900)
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
		t.Fatalf("⌘K did not open the record: %v", columnsOf(a).ids)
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
type endedSubs struct{ *client.Mock }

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
