package graph

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// A stopped session (every one is, after agentd restarts) is in a region
// of its own, called Stopped (已停止), never Done (完成): it waits to be
// resumed.
func TestStoppedIsNotDone(t *testing.T) {
	stopped := &client.Agent{ID: "a", Status: client.StatusStopped}
	done := &client.Agent{ID: "b", Status: client.StatusDone}
	none := map[string]int{}
	if got := rankNames[Rank(stopped, none)]; got != "stopped" {
		t.Fatalf("stopped is in %q", got)
	}
	if got := rankNames[Rank(done, none)]; got != "done" {
		t.Fatalf("done is in %q", got)
	}
	if got := statusOf([]*client.Agent{stopped}, none); got != "stopped" {
		t.Fatalf("a group of stopped ones reads %q", got)
	}
	if got := statusOf([]*client.Agent{stopped, done}, none); got != "stopped" {
		t.Fatalf("stopped and done read %q", got)
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if w := stateWord("stopped"); w != "已停止" {
		t.Fatalf("zh %q", w)
	}
}

// A member the Hub put to sleep reads as the sidebar and the
// conversation's head say (休眠中), not as stopped by the person.
func TestAsleepWord(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if w := nui.AsleepText(client.Agent{Asleep: true, Status: client.StatusStopped}); w != "休眠中" {
		t.Fatalf("zh %q", w)
	}
}

func TestFilterAsleepHidesSleepingAndKeepsActiveAncestors(t *testing.T) {
	agents := []client.Agent{
		{ID: "lead-sleeping-with-kid", Status: client.StatusStopped, Asleep: true},
		{ID: "active-kid", ParentID: "lead-sleeping-with-kid", Status: client.StatusRunning},
		{ID: "solo-asleep", Status: client.StatusStopped, Asleep: true},
		{ID: "solo-stopped", Status: client.StatusStopped},
		{ID: "asleep-with-attention", Status: client.StatusStopped, Asleep: true},
	}
	attn := []client.AttentionItem{{ID: "att1", SessionID: "asleep-with-attention", Kind: client.AttentionReview}}

	kept, hidden := FilterAsleep(agents, attn, false)
	if hidden != 2 {
		t.Fatalf("expected 2 hidden sleeping agents, got %d (kept=%+v)", hidden, kept)
	}
	gotIDs := map[string]bool{}
	for _, a := range kept {
		gotIDs[a.ID] = true
	}
	for _, want := range []string{"lead-sleeping-with-kid", "active-kid", "asleep-with-attention"} {
		if !gotIDs[want] {
			t.Fatalf("expected %q to remain visible, kept=%v", want, gotIDs)
		}
	}
	if gotIDs["solo-asleep"] || gotIDs["solo-stopped"] {
		t.Fatalf("sleeping agents without active kids/attention should be hidden, kept=%v", gotIDs)
	}

	all, hiddenAll := FilterAsleep(agents, attn, true)
	if hiddenAll != 0 || len(all) != len(agents) {
		t.Fatalf("ShowAsleep=true should keep all agents: len=%d hidden=%d", len(all), hiddenAll)
	}
}
