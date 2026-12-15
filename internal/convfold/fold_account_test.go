package convfold

import "testing"

// A turn Claude Code refused for the sign-in is one line with its words
// (not a red error too), holds the session until it is let go on, and the
// prompt sent again is not a second message.
func TestFoldAccountRefusal(t *testing.T) {
	f := newFolder()
	alice := map[string]string{"email": "alice@example.com", "account": "a", "org": "o", "org_name": "alice@example.com's Organization"}
	bob := map[string]string{"email": "bob@example.com", "account": "b", "org": "o"}
	f.event("prompt", map[string]any{"id": "p1", "text": "fix it"})
	f.event("queue", map[string]any{"queue": []any{map[string]any{"id": "p1", "text": "fix it"}}, "paused": true})
	f.event("account", map[string]any{"state": "refused", "message": "Nothing was sent: this session can't continue on your current sign-in.",
		"started_as": alice, "now": bob, "held": true, "prompt": "p1"})
	f.event("turn_end", map[string]any{"error": "Nothing was sent: …", "error_kind": "account_mismatch"})
	kinds := ""
	for _, it := range f.c.items {
		kinds += it.Kind + ","
	}
	if kinds != "user,notice," {
		t.Fatalf("items %s", kinds)
	}
	h := f.c.signIn
	if h == nil || !h.Refused || !h.Held || h.StartedAs != "alice@example.com" || h.Now != "bob@example.com" || h.Prompt != "p1" {
		t.Fatalf("hold %+v", h)
	}
	if n := f.c.items[1].Note; n.Kind != "account" || n.Severity != "error" || n.Title != "alice@example.com" {
		t.Fatalf("note %+v", n)
	}
	// Retry: the queue goes on and the prompt is sent again.
	f.event("queue", map[string]any{"queue": []any{}})
	f.event("prompt", map[string]any{"id": "p1", "text": "fix it", "retry": true})
	f.event("turn_end", map[string]any{"stop_reason": "end_turn"})
	if f.c.signIn != nil || len(f.c.items) != 2 {
		t.Fatalf("after retry: hold %+v, %d items", f.c.signIn, len(f.c.items))
	}
}

// Resumed under another sign-in: a warning line, and the hold.
func TestFoldAccountChanged(t *testing.T) {
	f := newFolder()
	f.event("account", map[string]any{"state": "changed", "started_as": map[string]string{"email": "alice@example.com"},
		"now": map[string]string{"email": "bob@example.com"}, "held": true})
	if h := f.c.signIn; h == nil || h.Refused || !h.Held {
		t.Fatalf("hold %+v", h)
	}
	if n := f.c.items[0].Note; n.Severity != "warning" || n.Detail != "bob@example.com" {
		t.Fatalf("note %+v", n)
	}
	f.event("status", map[string]any{"status": "stopped"})
	if f.c.signIn != nil {
		t.Fatal("a stopped session is still held")
	}
}
