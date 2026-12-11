package nui

import (
	"strings"
	"testing"

	"paddock/app/client"
)

// The seat switches a running session in place to its own rows, to the
// row that runs a pool model, and through a built-in driver to any pool
// model; any other model is a handoff to a new session on it.
func TestSeatInPlace(t *testing.T) {
	codex := &client.SessionDetail{Agent: client.Agent{Program: "codex", Status: client.StatusIdle},
		Models: []client.ModelOption{{Value: "gpt-6.2-sol"}, {Value: "gpt-6-luna"}}}
	claude := &client.SessionDetail{Agent: client.Agent{Program: "claude", Status: client.StatusIdle},
		Models: []client.ModelOption{{Value: "default"}, {Value: "opus", Name: "Opus 5.5"}}}
	native := &client.SessionDetail{Agent: client.Agent{Program: "claude", Driver: "native", Status: client.StatusIdle},
		Models: claude.Models}
	direct := &client.SessionDetail{Agent: client.Agent{Program: "claude", Direct: true, Status: client.StatusIdle}, Models: claude.Models}
	stopped := &client.SessionDetail{Agent: client.Agent{Program: "codex", Status: client.StatusStopped}, Models: codex.Models}
	for _, c := range []struct {
		d     *client.SessionDetail
		model string
		want  bool
	}{
		{codex, "gpt-6.2-sol", true},
		{codex, "codex/gpt-6-luna", true},
		{codex, "claude/claude-opus-5-5", false},
		{claude, "opus", true},
		// Claude Code through the pool takes any pool model itself: its
		// opus row for claude/claude-opus-5-5 (F1), GPT by name (F2).
		{claude, "claude/claude-opus-5-5", true},
		{claude, "codex/gpt-5.6-luna", true},
		{direct, "codex/gpt-5.6-luna", false},
		{native, "claude/claude-opus-5-5", true},
		{native, "group/coding", true},
		{stopped, "gpt-6.2-sol", false},
	} {
		if got := SeatInPlace(c.d.Agent, c.d.Models, c.model); got != c.want {
			t.Errorf("%s %q %s: %v, want %v", c.d.Agent.Program, c.d.Agent.Driver, c.model, got, c.want)
		}
	}
}

// The model menu shows a pool model that is Claude Code's own row once (the
// row), checked whichever name the session runs it by; the row Claude Code
// lists for the pool model it was launched on is not a second one.
func TestSeatMenuOneRowPerModel(t *testing.T) {
	rows := []client.ModelOption{{Value: "default", Name: "Default (recommended)"}, {Value: "opus", Name: "Opus 5.5"}, {Value: "sonnet", Name: "Sonnet 5.5"},
		{Value: "claude/claude-opus-5-5", Name: "claude/claude-opus-5-5"}}
	a := client.Agent{Program: "claude", Model: "claude/claude-opus-5-5", Status: client.StatusIdle}
	if !SeatIsCurrent(a, rows, "opus") || SeatIsCurrent(a, rows, "sonnet") || !SeatIsCurrent(a, rows, "claude/claude-opus-5-5") {
		t.Error("SeatIsCurrent")
	}
	if !SeatSameAsRow(rows, "claude/claude-opus-5-5") || SeatSameAsRow(rows, "opus") || SeatSameAsRow(rows, "codex/gpt-5.6-luna") {
		t.Error("SeatSameAsRow")
	}
	if got := seatFreshHint(nil, "claude", "claude"); got != "New conversation takes over" {
		t.Errorf("hint %q", got)
	}
	w := &client.Workspace{Programs: []client.Program{{ID: "codex", Name: "Codex"}}}
	if got := seatFreshHint(w, "codex", "claude"); got != "New Codex conversation takes over" {
		t.Errorf("hint %q", got)
	}
}

// A hand-off says three things: who has the conversation, how much of it
// went along, and where the earlier session went.
func TestSeatHandoffSaid(t *testing.T) {
	from := client.Agent{ID: "s1", Program: "claude", Model: "opus"}
	same := SeatHandoffSaid(nil, from, SeatChange{Action: SeatHandoff, Program: "claude", Model: "codex/gpt-6-luna", How: "full"})
	for _, want := range []string{"claude, model gpt-6-luna", "the whole conversation went along", "earlier session is stopped and kept under the new one"} {
		if !strings.Contains(same, want) {
			t.Errorf("same program: no %q in %q", want, same)
		}
	}
	other := SeatHandoffSaid(nil, from, SeatChange{Action: SeatHandoff, Program: "codex", How: "history"})
	for _, want := range []string{"Handed to codex:", "transcript went along as context", "earlier session is stopped"} {
		if !strings.Contains(other, want) {
			t.Errorf("another program: no %q in %q", want, other)
		}
	}
}

// The program menu marks the programs whose approvals nobody has run end
// to end through the pool.
func TestSeatProgramLabel(t *testing.T) {
	for id, want := range map[string]bool{"claude": false, "codex": false, "antigravity": false, "kimi": true, "opencode": true} {
		got := SeatProgramLabel(client.Program{ID: id, Name: "X"})
		if strings.Contains(got, T("Experimental")) != want || !strings.HasPrefix(got, "X") {
			t.Errorf("%s: %q", id, got)
		}
	}
}
