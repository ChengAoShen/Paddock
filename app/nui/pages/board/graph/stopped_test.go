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

// A member the Hub put to sleep reads as idle (or done), not as stopped
// by the person: sleep is the Hub's housekeeping, a message wakes it.
func TestAsleepWord(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if w := nui.AsleepText(client.Agent{Asleep: true, Status: client.StatusStopped}); w != "空闲" {
		t.Fatalf("zh %q", w)
	}
	if w := nui.AsleepText(client.Agent{Asleep: true, Status: client.StatusStopped, ReportStatus: "done"}); w != "完成" {
		t.Fatalf("zh done %q", w)
	}
}

func TestFilterAsleepHidesSleepingAndKeepsActiveAncestors(t *testing.T) {
	agents := []client.Agent{
		{ID: "lead-sleeping-with-kid", TaskID: "t1", Status: client.StatusStopped, Asleep: true},
		{ID: "active-kid", TaskID: "t1", ParentID: "lead-sleeping-with-kid", Status: client.StatusRunning},
		{ID: "asleep-in-working-team", TaskID: "t1", ParentID: "lead-sleeping-with-kid", Status: client.StatusStopped, Asleep: true},
		{ID: "solo-asleep", Status: client.StatusStopped, Asleep: true},
		{ID: "stopped-lead", TaskID: "t2", Status: client.StatusStopped},
		{ID: "stopped-kid", TaskID: "t2", ParentID: "stopped-lead", Status: client.StatusStopped},
		{ID: "asleep-with-attention", Status: client.StatusStopped, Asleep: true},
	}
	attn := []client.AttentionItem{{ID: "att1", SessionID: "asleep-with-attention", Kind: client.AttentionMessage}}

	kept, stopped, hidden := FilterAsleep(agents, attn, false)
	if hidden != 1 {
		t.Fatalf("expected 1 hidden sleeping agent (in a team that works), got %d (kept=%+v)", hidden, kept)
	}
	gotIDs := map[string]bool{}
	for _, a := range kept {
		gotIDs[a.ID] = true
	}
	for _, want := range []string{"lead-sleeping-with-kid", "active-kid", "asleep-with-attention", "solo-asleep", "stopped-lead", "stopped-kid"} {
		if !gotIDs[want] {
			t.Fatalf("expected %q to remain visible, kept=%v", want, gotIDs)
		}
	}
	if gotIDs["asleep-in-working-team"] {
		t.Fatalf("a sleeping agent of a team that works should be hidden, kept=%v", gotIDs)
	}
	// Teams all asleep stay whole, marked for the Stopped region.
	for id, want := range map[string]bool{"solo-asleep": true, "stopped-lead": true, "stopped-kid": true,
		"lead-sleeping-with-kid": false, "active-kid": false, "asleep-with-attention": false} {
		if stopped[id] != want {
			t.Errorf("%s stopped %v, want %v", id, stopped[id], want)
		}
	}

	all, none, hiddenAll := FilterAsleep(agents, attn, true)
	if hiddenAll != 0 || len(all) != len(agents) || none != nil {
		t.Fatalf("ShowAsleep=true should keep all agents in place: len=%d hidden=%d stopped=%v", len(all), hiddenAll, none)
	}
}

// Grouped by project, teams all asleep go to one Stopped region, last
// and folded (a strip with its count) until the person opens it; then
// their teams show in it.
func TestStoppedRegionFoldedLast(t *testing.T) {
	tasks := []client.Task{{ID: "t1", ProjectID: "p1", Title: "Works"}, {ID: "t2", ProjectID: "p2", Title: "Travel"}}
	agents := []client.Agent{
		{ID: "a1", TaskID: "t1", Role: client.RoleLead, Status: client.StatusRunning},
		{ID: "a2", TaskID: "t2", Role: client.RoleLead, Status: client.StatusStopped},
	}
	inp := &Input{Agents: agents, Tasks: tasks, Projects: []client.Project{{ID: "p1", Name: "Paddock"}, {ID: "p2", Name: "Travel"}},
		GroupBy: ByProject, Stopped: map[string]bool{"a2": true}, Names: map[string]string{StoppedRegion: "已停止"}}
	L := Compute(inp, nil)
	var regions []*Group
	for _, g := range L.Groups {
		if g.Level == "region" {
			regions = append(regions, g)
		}
	}
	if len(regions) != 2 || regions[1].Key != StoppedRegion || regions[1].Title != "已停止" || !regions[1].Collapsed {
		for _, g := range regions {
			t.Logf("%s %q collapsed %v", g.Key, g.Title, g.Collapsed)
		}
		t.Fatal("no folded Stopped region last")
	}
	if L.ByID["sum:"+StoppedRegion] == nil || L.ByID["a2"] != nil {
		t.Fatal("the folded Stopped region is not one strip")
	}
	if L.GroupByKey["p:p2"] != nil {
		t.Fatal("the stopped project kept a region of its own")
	}
	inp.Fold = map[string]bool{"g:" + StoppedRegion: true}
	// its team shows (as its summary card while the team is folded)
	if L := Compute(inp, nil); L.ByID["a2"] == nil && L.ByID["sum:t:t2"] == nil {
		t.Fatal("opened, the Stopped region does not show its team")
	}
}
