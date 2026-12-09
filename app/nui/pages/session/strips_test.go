package session

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// The working line says for how long the turn runs and what it does now,
// or why it waits and for how long.
func TestWorkText(t *testing.T) {
	nui.SetLang("en")
	now := time.Now()
	items := []client.Item{
		{Kind: "user", Time: now.Add(-72 * time.Second), Text: "run the tests"},
		{Kind: "tool", Tool: &client.ToolCall{Kind: "execute", Status: "in_progress", Title: "cd /w && go test ./..."}},
	}
	if got := workText("/w", items, now); got != "Working for 1 min 12 s · Running go test ./..." {
		t.Errorf("workText = %q", got)
	}
	items = append(items, client.Item{Kind: "notice", Time: now.Add(-3 * time.Second),
		Note: &client.Note{Kind: "notice", Title: "Retrying the request", Detail: "attempt 2 of 10 · in 15s · rate limited"}})
	if got := workText("/w", items, now); got != "Working for 1 min 12 s · rate limited · retrying in 12 s (2/10)" {
		t.Errorf("retrying: %q", got)
	}
	if got := workText("", nil, now); got != "Working…" {
		t.Errorf("no turn: %q", got)
	}
	if got := spanText(4*time.Minute + 3*time.Second); got != "4 min 3 s" {
		t.Errorf("spanText = %q", got)
	}
	if got := spanText(42 * time.Minute); got != "42 min" {
		t.Errorf("spanText = %q", got)
	}
}
