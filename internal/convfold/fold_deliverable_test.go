package convfold

import "testing"

// A deliverable the session announces follows the message before it; the
// same one announced twice in a row is shown once.
func TestFoldDeliverableAfterMessage(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Saved ![chart](out/chart.png)"}})
	d := map[string]any{"id": "d1", "title": "chart.png", "kind": "image", "presented": true}
	f.event("deliverable", d)
	f.event("deliverable", d)
	f.event("deliverable", map[string]any{})
	if len(f.c.items) != 2 || f.c.items[0].Kind != "agent" || f.c.items[1].Kind != "deliverable" || f.c.items[1].Deliverable != "d1" {
		t.Fatalf("items %+v", f.c.items)
	}
}

// Files a tool wrote are not shown in the conversation, whether the
// event says so or (from older Hubs) only its versions' sources do.
func TestFoldDeliverableOnlyPresented(t *testing.T) {
	f := newFolder()
	f.event("deliverable", map[string]any{"id": "auto", "kind": "image", "presented": false})
	f.event("deliverable", map[string]any{"id": "old-auto", "kind": "image", "versions": []any{map[string]any{"source": "auto"}}})
	f.event("deliverable", map[string]any{"id": "old-present", "kind": "pdf", "versions": []any{map[string]any{"source": "auto"}, map[string]any{"source": "present"}}})
	f.event("deliverable", map[string]any{"id": "final", "kind": "pdf", "presented": true})
	var got []string
	for _, it := range f.c.items {
		got = append(got, it.Deliverable)
	}
	if len(got) != 2 || got[0] != "old-present" || got[1] != "final" {
		t.Fatalf("shown %v", got)
	}
}
