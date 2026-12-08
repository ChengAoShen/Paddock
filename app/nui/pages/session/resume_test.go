package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A stopped conversation's composer takes a message (sending resumes it) and keeps the Resume button.
func TestStoppedComposerTakesAMessage(t *testing.T) {
	a, m := newApp(t, "/session/a-docs", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Resume") {
		t.Errorf("no Resume button: %q", tt.Texts())
	}
	typeDraft(t, tt, "carry on")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	d, err := m.Session(t.Context(), "a-docs")
	if err != nil {
		t.Fatal(err)
	}
	if d.Agent.Status == client.StatusStopped || lastUser(d).Text != "carry on" {
		t.Errorf("status %s, last message %q", d.Agent.Status, lastUser(d).Text)
	}
}
