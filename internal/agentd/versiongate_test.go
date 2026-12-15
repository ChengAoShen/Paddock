package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// A program older than its minimum ends the launch before it starts, and
// the error reaches the conversation like any launch error.
func TestLaunchFailsOnOldVersion(t *testing.T) {
	const msg = "Please update Fake to 9.0.0 or later (installed: 1.0.0)."
	old := checkAgentVersion
	t.Cleanup(func() { checkAgentVersion = old })
	checkAgentVersion = func(id string) error { return errors.New(msg) }
	m := fakeWith(t, nil)
	meta, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e := waitEvent(t, m, meta.ID, 0, EventError)
	var d struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(e.Data, &d)
	if d.Message != msg {
		t.Errorf("error = %q", d.Message)
	}
	if got := waitStatus(t, m, meta.ID, StatusError); got.Error != msg {
		t.Errorf("status error = %q", got.Error)
	}
}
