package convfold

import "testing"

// A turn ended for want of allowance is one line saying until when (not a
// red error too), the session waits until the allowance is back or the
// user stops it; the continue that follows is Paddock's, not the person's.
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
	// Back: no line of its own; Paddock's "continue" is the first line of
	// the work that goes on, marked as Paddock's (not the person's).
	n0 := len(f.c.items)
	f.event("allowance", map[string]any{"state": "resumed", "until": until})
	if f.c.allow != nil || len(f.c.items) != n0 {
		t.Fatalf("after resume: %+v, %d items", f.c.allow, len(f.c.items))
	}
	f.event("prompt", map[string]any{"text": "The model's allowance is back. Continue where you left off.", "origin": "allowance"})
	if it := f.c.items[len(f.c.items)-1]; it.Kind != "user" || !it.Resumed || it.Goal {
		t.Fatalf("the continue prompt: %+v", it)
	}
	// a message sent meanwhile ends the wait without a line
	f.event("allowance", map[string]any{"state": "waiting", "until": until})
	n := len(f.c.items)
	f.event("allowance", map[string]any{"state": "cleared", "until": until})
	if f.c.allow != nil || len(f.c.items) != n {
		t.Fatalf("cleared: %+v, %d items", f.c.allow, len(f.c.items))
	}
}
