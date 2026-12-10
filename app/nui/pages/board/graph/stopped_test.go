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
