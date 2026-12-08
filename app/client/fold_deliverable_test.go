package client

import "testing"

// A deliverable the session announces follows the message before it; the
// same one announced twice in a row is shown once.
func TestFoldDeliverableAfterMessage(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Saved ![chart](out/chart.png)"}})
	d := map[string]any{"id": "d1", "title": "chart.png", "kind": "image"}
	f.event("deliverable", d)
	f.event("deliverable", d)
	f.event("deliverable", map[string]any{})
	if len(f.c.items) != 2 || f.c.items[0].Kind != "agent" || f.c.items[1].Kind != "deliverable" || f.c.items[1].Deliverable != "d1" {
		t.Fatalf("items %+v", f.c.items)
	}
}
