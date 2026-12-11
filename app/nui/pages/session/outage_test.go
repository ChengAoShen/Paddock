package session

import (
	"strings"
	"testing"

	"paddock/app/client"
)

// The outage's line says what happened and the ways on.
func TestOutageNote(t *testing.T) {
	gone := outageNote(&client.Note{Kind: "outage", Title: client.OutageDisconnected, Detail: "signal: killed"})
	if !strings.HasPrefix(gone, "Disconnected · signal: killed · ") || !strings.Contains(gone, "resume") || !strings.Contains(gone, "hand off") {
		t.Errorf("disconnected: %q", gone)
	}
	out := outageNote(&client.Note{Kind: "outage", Title: client.OutageExhausted, Agent: "a@x", Detail: "2026-12-11T23:05:00Z"})
	if !strings.HasPrefix(out, "Out of allowance, back at ") || !strings.Contains(out, " · a@x · ") || !strings.Contains(out, "Switch model or program") {
		t.Errorf("exhausted: %q", out)
	}
	if out := outageNote(&client.Note{Kind: "outage", Title: client.OutageExhausted}); !strings.HasPrefix(out, "Out of allowance · ") {
		t.Errorf("exhausted, no time: %q", out)
	}
}
