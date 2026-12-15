package client

import (
	"strings"
	"testing"
	"time"
)

// A session whose program ended by itself is not shown as one put to
// sleep: it reads as failed, with why, so lists keep it and offer Resume.
// One refused for want of allowance while its program runs keeps its
// status and says whose allowance and until when.
func TestOutageShown(t *testing.T) {
	gone := &Outage{Kind: OutageDisconnected, Reason: "signal: killed", Resume: "acp-1"}
	shown := func(raw string, o *Outage) Status {
		a := Agent{Status: mapStatus(raw), Outage: o}
		derive(&a, 0)
		return a.Shown()
	}
	if st := shown("exited", gone); st != StatusError {
		t.Errorf("a disconnected session shows as %s", st)
	}
	if st := shown("stopped", nil); st != StatusStopped {
		t.Errorf("a stopped session shows as %s", st)
	}
	if got := gone.Text(); got != "Disconnected: signal: killed" {
		t.Errorf("text %q", got)
	}
	until := time.Now().Add(2 * time.Hour)
	out := &Outage{Kind: OutageExhausted, Account: "a@x", Provider: "codex", Until: until, Running: true}
	if st := shown("idle", out); st != StatusIdle {
		t.Errorf("a running exhausted session shows as %s", st)
	}
	if got := out.Text(); !strings.HasPrefix(got, "Out of allowance (a@x), back at ") || !strings.Contains(got, until.Local().Format("15:04")) {
		t.Errorf("text %q", got)
	}
	if got := (&Outage{Kind: OutageExhausted, Provider: "claude"}).Text(); got != "Out of allowance (claude)" {
		t.Errorf("text %q", got)
	}
}

// An outage is a line of the conversation: what happened, whose
// allowance, until when. Going on says nothing more.
func TestFoldOutage(t *testing.T) {
	f := newFolder()
	until := "2026-12-11T23:05:00Z"
	f.event("prompt", map[string]any{"id": "p1", "text": "fix it"})
	f.event("outage", map[string]any{"state": "begun", "kind": OutageExhausted, "reason": "API Error: 429", "account": "a@x", "until": until, "running": true})
	f.event("outage", map[string]any{"state": "begun", "kind": OutageDisconnected, "reason": "signal: killed"})
	n0 := len(f.c.Items())
	f.event("outage", map[string]any{"state": "cleared"})
	if len(f.c.Items()) != n0 || n0 != 3 {
		t.Fatalf("%d items, %d after cleared", n0, len(f.c.Items()))
	}
	if n := f.c.Items()[1].Note; n == nil || n.Kind != "outage" || n.Title != OutageExhausted || n.Agent != "a@x" || n.Detail != until || n.Severity != "warning" {
		t.Fatalf("exhausted note %+v", n)
	}
	if n := f.c.Items()[2].Note; n == nil || n.Title != OutageDisconnected || n.Detail != "signal: killed" || n.Severity != "error" {
		t.Fatalf("disconnected note %+v", n)
	}
}
