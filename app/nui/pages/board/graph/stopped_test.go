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

// Idle members are left out by default; every team's lead stays (so a
// project with nobody at work keeps its place), and so does an idle
// member with a working one under it; nothing goes to a region of its own.
func TestFilterAsleepHidesIdleMembersKeepsLeads(t *testing.T) {
	agents := []client.Agent{
		{ID: "lead-sleeping-with-kid", TaskID: "t1", Status: client.StatusStopped, Asleep: true},
		{ID: "mid-idle", TaskID: "t1", ParentID: "lead-sleeping-with-kid", Status: client.StatusIdle},
		{ID: "active-kid", TaskID: "t1", ParentID: "mid-idle", Status: client.StatusRunning, State: "running"},
		{ID: "idle-member", TaskID: "t1", ParentID: "lead-sleeping-with-kid", Status: client.StatusIdle},
		{ID: "asleep-member", TaskID: "t1", ParentID: "lead-sleeping-with-kid", Status: client.StatusStopped, Asleep: true},
		{ID: "solo-asleep", Status: client.StatusStopped, Asleep: true},
		{ID: "stopped-lead", TaskID: "t2", Status: client.StatusStopped},
		{ID: "stopped-kid", TaskID: "t2", ParentID: "stopped-lead", Status: client.StatusStopped},
		{ID: "idle-with-attention", TaskID: "t2", ParentID: "stopped-lead", Status: client.StatusIdle},
		{ID: "error-kid", TaskID: "t2", ParentID: "stopped-lead", Status: client.StatusError},
	}
	attn := []client.AttentionItem{{ID: "att1", SessionID: "idle-with-attention", Kind: client.AttentionMessage}}
	kept, stopped, hidden := FilterAsleep(agents, attn, false)
	got := map[string]bool{}
	for _, a := range kept {
		got[a.ID] = true
	}
	for _, id := range []string{"lead-sleeping-with-kid", "mid-idle", "active-kid", "solo-asleep", "stopped-lead", "idle-with-attention", "error-kid"} {
		if !got[id] {
			t.Errorf("%s hidden", id)
		}
	}
	for _, id := range []string{"idle-member", "asleep-member", "stopped-kid"} {
		if got[id] {
			t.Errorf("%s shown", id)
		}
	}
	if hidden != 3 || stopped != nil {
		t.Fatalf("hidden %d, stopped %v", hidden, stopped)
	}
	all, none, n := FilterAsleep(agents, attn, true)
	if n != 0 || len(all) != len(agents) || none != nil {
		t.Fatalf("shown all: %d %d %v", len(all), n, none)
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
