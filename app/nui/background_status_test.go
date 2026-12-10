package nui_test

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// An idle agent with a background task running reads "Running in the
// background" in the sidebar's note, not Idle; in Chinese too.
func TestAgentNoteBackground(t *testing.T) {
	nui.SetLang("en")
	t.Cleanup(func() { nui.SetLang("en") })
	ag := client.Agent{Role: client.RoleLead, Status: client.StatusIdle}
	if got := nui.AgentNote(ag); got != "Idle" {
		t.Fatalf("idle: %q", got)
	}
	ag.Background = true
	if got := nui.AgentNote(ag); got != "Running in the background" {
		t.Fatalf("background: %q", got)
	}
	nui.SetLang("zh")
	if got := nui.AgentNote(ag); got != "后台运行中" {
		t.Fatalf("zh: %q", got)
	}
}
