package client

import "testing"

// A turn ended for want of allowance is one line saying until when (not a
// red error too), the session waits until the allowance is back or the
// user stops it, and each of those is a line of its own.
func TestFoldAllowance(t *testing.T) {
	f := newFolder()
	until := "2026-12-08T23:05:00Z"
	f.event("prompt", map[string]any{"id": "p1", "text": "fix it"})
	f.event("allowance", map[string]any{"state": "waiting", "until": until, "model": "codex/gpt",
		"message": "Out of allowance for codex/gpt", "resting": []any{map[string]any{"provider": "codex", "account": "a@x", "why": "used_up", "until": until}}})
	f.event("status", map[string]any{"status": "idle"})
	f.event("turn_end", map[string]any{"error": "You've hit your usage limit", "error_kind": "allowance"})
	kinds := ""
	for _, it := range f.c.items {
		kinds += it.Kind + ","
	}
	if kinds != "user,notice," {
		t.Fatalf("items %s", kinds)
	}
	if n := f.c.items[1].Note; n.Kind != "allowance" || n.Title != AllowanceWaiting || n.Detail != until || n.Severity != "warning" {
		t.Fatalf("note %+v", n)
	}
	if a := f.c.allow; a == nil || a.Until.IsZero() || len(a.Resting) != 1 || a.Resting[0].Why != "used_up" {
		t.Fatalf("wait %+v", a)
	}
	f.event("allowance", map[string]any{"state": "resumed", "until": until})
	if f.c.allow != nil || f.c.items[len(f.c.items)-1].Note.Title != AllowanceResumed {
		t.Fatalf("after resume: %+v", f.c.allow)
	}
	// a message sent meanwhile ends the wait without a line
	f.event("allowance", map[string]any{"state": "waiting", "until": until})
	n := len(f.c.items)
	f.event("allowance", map[string]any{"state": "cleared", "until": until})
	if f.c.allow != nil || len(f.c.items) != n {
		t.Fatalf("cleared: %+v, %d items", f.c.allow, len(f.c.items))
	}
}
