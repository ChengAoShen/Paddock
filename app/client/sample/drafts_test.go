package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

// The mock keeps drafts as the Hub does: a tree of drafts is a task of
// its own in its folder's project, a draft under a running agent shows
// in that agent's task; launching starts parents first and the drafts go.
func TestMockDrafts(t *testing.T) {
	m := New(false)
	defer m.Close()
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	if len(w.Agents) == 0 {
		t.Fatal("no sample agents")
	}
	host := w.Agents[0]
	lead, err := m.PutDraft(ctx, client.Draft{Name: "Planner", Program: "claude", Dir: "/tmp/newproj"})
	if err != nil {
		t.Fatal(err)
	}
	member, err := m.PutDraft(ctx, client.Draft{Name: "Tests", Program: "codex", Parent: lead.ID})
	if err != nil {
		t.Fatal(err)
	}
	under, err := m.PutDraft(ctx, client.Draft{Name: "Docs", Program: "claude", Parent: host.ID})
	if err != nil || under.Team != host.TaskID {
		t.Fatalf("draft under a running agent %+v %v", under, err)
	}
	if _, err := m.PutDraft(ctx, client.Draft{ID: lead.ID, Program: "claude", Parent: member.ID}); err == nil {
		t.Fatal("a cycle was taken")
	}
	if _, err := m.PutDraft(ctx, client.Draft{Program: "claude", Role: client.DraftAdvisor}); err == nil {
		t.Fatal("an advisor under no one was taken")
	}

	w, _ = m.Workspace(ctx)
	byID := map[string]client.Agent{}
	for _, a := range client.DraftAgents(w) {
		byID[a.ID] = a
	}
	if a := byID[lead.ID]; !a.Draft || a.Role != client.RoleLead || a.TaskID != "draft:"+lead.ID {
		t.Fatalf("lead draft %+v", a)
	}
	if a := byID[member.ID]; a.ParentID != lead.ID || a.TaskID != "draft:"+lead.ID || a.Role != client.RoleWorker {
		t.Fatalf("member draft %+v", a)
	}
	if a := byID[under.ID]; a.TaskID != host.TaskID || a.ParentID != host.ID {
		t.Fatalf("draft under the agent %+v", a)
	}
	if ts := client.DraftTasks(w); len(ts) != 1 || ts[0].ID != "draft:"+lead.ID || ts[0].ProjectID != "p:/tmp/newproj" {
		t.Fatalf("draft tasks %+v", ts)
	}
	if ps := client.DraftProjects(w); len(ps) != 1 || ps[0].Name != "newproj" {
		t.Fatalf("draft projects %+v", ps)
	}
	if ids := client.DraftTree(w, member.ID); len(ids) != 2 {
		t.Fatalf("tree %v", ids)
	}
	if ids := client.DraftsOfTask(w, host.TaskID); len(ids) != 1 || ids[0] != under.ID {
		t.Fatalf("drafts of the task %v", ids)
	}

	// Launch the member: its lead starts first.
	if err := m.LaunchDrafts(ctx, []string{member.ID}); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	if len(w.Drafts) != 1 || w.Drafts[0].ID != under.ID {
		t.Fatalf("drafts left %+v", w.Drafts)
	}
	var l, mem *client.Agent
	for i := range w.Agents {
		switch w.Agents[i].ID {
		case "a-" + lead.ID:
			l = &w.Agents[i]
		case "a-" + member.ID:
			mem = &w.Agents[i]
		}
	}
	if l == nil || mem == nil || l.Role != client.RoleLead || mem.ParentID != l.ID || mem.TaskID != l.TaskID {
		t.Fatalf("launched %+v %+v", l, mem)
	}

	// Removing a draft.
	if err := m.DeleteDraft(ctx, under.ID); err != nil {
		t.Fatal(err)
	}
	if w, _ = m.Workspace(ctx); len(w.Drafts) != 0 {
		t.Fatalf("drafts %+v", w.Drafts)
	}
}

// The Graph's own children: the sample lead's dev server, running, shows
// as a background task under it; the test run that ended minutes ago
// does not; ids split back into session and task.
func TestBackgroundAgents(t *testing.T) {
	m := New(false)
	defer m.Close()
	w, _ := m.Workspace(context.Background())
	got := client.BackgroundAgents(w, time.Now())
	var dev *client.Agent
	for i := range got {
		if got[i].BgTask == "bg-dev" {
			dev = &got[i]
		}
		if got[i].BgTask == "bg-test" {
			t.Fatalf("an ended task long over shows: %+v", got[i])
		}
	}
	if dev == nil || dev.Role != client.RoleSubagent || dev.Status != client.StatusRunning || !dev.BgCanStop || dev.Activity != "page reload src/routes/signin/+page.svelte" {
		t.Fatalf("dev server %+v (of %+v)", dev, got)
	}
	if s, tk := client.BgTaskOf(dev.ID); s != dev.ParentID || tk != "bg-dev" {
		t.Fatalf("BgTaskOf(%q) = %q %q", dev.ID, s, tk)
	}
	// An ended one stays a while.
	for sid, ts := range w.BgTasks {
		for i := range ts {
			if ts[i].ID == "bg-test" {
				ts[i].Ended = time.Now().Add(-time.Minute)
				w.BgTasks[sid] = ts
			}
		}
	}
	n := 0
	for _, a := range client.BackgroundAgents(w, time.Now()) {
		if a.BgTask == "bg-test" && a.Ended && a.Status == client.StatusDone {
			n++
		}
	}
	if n != 1 {
		t.Fatal("a task that just ended does not linger")
	}
}
