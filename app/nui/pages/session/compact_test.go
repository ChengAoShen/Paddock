package session

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// noCommands is the sample whose agents list no commands.
type noCommands struct{ *client.Mock }

func (n noCommands) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := n.Mock.Session(ctx, id)
	if d != nil {
		d.Commands = nil
	}
	return d, err
}

// "Compact now" beside the context meter sends the agent its compact
// command; an agent with none has it disabled, saying why.
func TestCompactNow(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if ok, why := canCompact(detail(t, m, "a-lead")); !ok || why != "" {
		t.Fatalf("the sample session cannot compact: %q", why)
	}
	n := len(detail(t, m, "a-lead").Items)
	if err := tt.Click("Compact now"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	d := detail(t, m, "a-lead")
	sent := false
	for _, it := range d.Items[n:] {
		sent = sent || (it.Kind == "user" && it.Text == "/compact")
	}
	for _, q := range d.Queue {
		sent = sent || q.Text == "/compact"
	}
	if !sent {
		t.Fatalf("/compact was not sent: %+v, queue %+v", d.Items[n:], d.Queue)
	}

	// No command, no compaction: the button is there, and does nothing.
	a, m = newAppOn(t, func(m *client.Mock) client.Source { return noCommands{m} }, "/session/a-lead", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	d, _ = noCommands{m}.Session(t.Context(), "a-lead")
	if ok, why := canCompact(d); ok || why != "This agent has no compact command" {
		t.Fatalf("an agent without the command: %v %q", ok, why)
	}
	if _, ok := tt.Find("Compact now"); !ok {
		t.Fatalf("no disabled button: %q", tt.Texts())
	}
	n = len(detail(t, m, "a-lead").Items)
	_ = tt.Click("Compact now")
	tt.Frame()
	if d := detail(t, m, "a-lead"); len(d.Items) != n || len(d.Queue) != 0 {
		t.Errorf("a disabled Compact now sent something: %+v", d.Items[n:])
	}
	// A built-in driver takes it before it has listed its commands (a
	// session just resumed).
	d.Agent.Driver, d.Agent.Program = "native", "codex"
	if ok, why := canCompact(d); !ok || why != "" {
		t.Errorf("a native Codex session without commands: %v %q", ok, why)
	}
	d.Agent.Driver = ""
	// A stopped session says so.
	d.Agent.Status = client.StatusStopped
	d.Commands = []client.Command{{Name: "compact"}}
	if ok, why := canCompact(d); ok || why != "The conversation is not running" {
		t.Errorf("a stopped session: %v %q", ok, why)
	}
	// The phone has no room for it by the meter (it is in the menu).
	a, _ = newApp(t, "/session/a-backend", true)
	tt = ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	if _, ok := tt.Find("Compact now"); ok {
		t.Error("Compact now beside the phone's meter")
	}
}

// The header's ⋯ has Compact now too, and choosing it sends /compact.
func TestCompactNowInMenu(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	n := len(detail(t, m, "a-lead").Items)
	if err := tt.Click("More"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Compact now"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	for range 3 {
		tt.Frame()
	}
	d := detail(t, m, "a-lead")
	sent := false
	for _, it := range d.Items[n:] {
		sent = sent || (it.Kind == "user" && it.Text == "/compact")
	}
	for _, q := range d.Queue {
		sent = sent || q.Text == "/compact"
	}
	if !sent {
		t.Fatalf("/compact was not sent from the menu: %+v, queue %+v", d.Items[n:], d.Queue)
	}
}

// An agent's compact command is found by one rule for "Compact now" and
// Paddock's own auto-compaction: compact, else compress, else summarize.
func TestCompactCommandNames(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"review", "/compact"}, "compact"},
		{[]string{"summarize", "compress"}, "compress"},
		{[]string{"summarize"}, "summarize"},
		{[]string{"review"}, ""},
	} {
		var cmds []client.Command
		for _, n := range tc.names {
			cmds = append(cmds, client.Command{Name: n})
		}
		if got := client.CompactCommand(cmds); got != tc.want {
			t.Errorf("CompactCommand(%v) = %q, want %q", tc.names, got, tc.want)
		}
		d := &client.SessionDetail{Agent: client.Agent{Status: client.StatusIdle}, Commands: cmds}
		if ok, _ := canCompact(d); ok != (tc.want != "") {
			t.Errorf("canCompact(%v) = %v", tc.names, ok)
		}
	}
}
