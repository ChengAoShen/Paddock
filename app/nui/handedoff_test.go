package nui_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A handed-off conversation does not offer Resume: it says whom it was
// handed to and opens that one.
func TestHandedOffConversationOpensItsSuccessor(t *testing.T) {
	nui.SetLang("en")
	m := client.NewMock(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board?view=columns", Sync: true})
	t.Cleanup(a.Close)
	nid, err := m.Handoff(context.Background(), "a-docs", client.HandoffInput{Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if tt.HasText("Resume") {
		t.Errorf("Resume offered for a handed-off conversation: %q", tt.Texts())
	}
	if err := tt.Click("Handed off to Codex"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/"+nid {
		t.Errorf("path %q, want the successor %q", got, nid)
	}
}
