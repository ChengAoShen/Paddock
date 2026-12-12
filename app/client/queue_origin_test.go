package client

import (
	"encoding/json"
	"testing"
)

func TestQueueTrayShowsOnlyPersonPrompts(t *testing.T) {
	f := newFolder()
	f.event("queue", map[string]any{"queue": json.RawMessage(`[{"id":"advisor","origin":"advisor"},{"id":"person"}]`)})
	if got := f.c.queue; len(got) != 1 || got[0].ID != "person" {
		t.Fatalf("tray queue: %+v", got)
	}
}
