package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

// Adding an agent to the sample's solo task makes a team of it: the new
// agent is under the lead, starts, and answers after the usual delay.
func TestMockAddAgent(t *testing.T) {
	m := New(false)
	m.SetTurnTime(20 * time.Millisecond)
	defer m.Close()
	ctx := context.Background()
	var ad client.TeamAPI = m
	if _, err := ad.AddAgent(ctx, "a-flaky", client.AddAgentInput{Program: "codex", Task: "  "}); err == nil {
		t.Fatal("an empty task was accepted")
	}
	if _, err := ad.AddAgent(ctx, "nope", client.AddAgentInput{Task: "x"}); err == nil {
		t.Fatal("an unknown session was accepted")
	}
	count := func() (n int) {
		w, _ := m.Workspace(ctx)
		for _, a := range w.Agents {
			if a.TaskID == "t-flaky" {
				n++
			}
		}
		return n
	}
	before := count()
	id, err := ad.AddAgent(ctx, "a-flaky", client.AddAgentInput{Program: "codex", Model: "gpt-5", Name: "Reviewer", Task: "Review the polling change"})
	if err != nil || id == "" {
		t.Fatalf("add: %q %v", id, err)
	}
	if count() != before+1 {
		t.Fatalf("agents %d, want %d", count(), before+1)
	}
	w, _ := m.Workspace(ctx)
	var added client.Agent
	for _, a := range w.Agents {
		if a.ID == id {
			added = a
		}
	}
	if added.TaskID != "t-flaky" || added.ParentID != "a-flaky" || added.Name != "Reviewer" || added.Program != "codex" || added.Role != client.RoleWorker {
		t.Fatalf("added %+v", added)
	}
	for _, a := range w.Agents {
		if a.ID == "a-flaky" && a.Role != client.RoleLead {
			t.Fatalf("the solo agent is %q, not the lead", a.Role)
		}
	}
	d, err := m.Session(ctx, id)
	if err != nil || len(d.Items) == 0 || d.Items[0].Text != "Review the polling change" || len(d.Team) != before+1 {
		t.Fatalf("session %+v %v", d, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, _ = m.Session(ctx, id)
		if !d.Busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the new agent never answered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if last := d.Items[len(d.Items)-1]; last.Kind != "agent" {
		t.Fatalf("last item %+v", last)
	}
	// A second one from the teammate joins the same lead.
	id2, err := ad.AddAgent(ctx, id, client.AddAgentInput{Task: "Write the tests"})
	if err != nil || id2 == id {
		t.Fatalf("second: %q %v", id2, err)
	}
	w, _ = m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.ID == id2 && (a.ParentID != "a-flaky" || a.Program != "codex") {
			t.Fatalf("second %+v", a)
		}
	}
}

// A single agent starts with no prompt, idle with nothing said, called
// after the project; two agents need a prompt.
func TestMockCreateTaskWithoutPrompt(t *testing.T) {
	m := New(false)
	defer m.Close()
	ctx := context.Background()
	one := client.Member{Role: client.RoleLead, Program: "claude"}
	task, err := m.CreateTask(ctx, client.NewTask{ProjectPath: "/p/web", Template: "solo", Members: []client.Member{one}})
	if err != nil || task.Title == "" || task.Status != client.StatusIdle {
		t.Fatalf("solo: %+v %v", task, err)
	}
	d, err := m.Session(ctx, task.Lead)
	if err != nil || len(d.Items) != 0 || d.Busy || d.Agent.Status != client.StatusIdle {
		t.Fatalf("session %+v %v", d, err)
	}
	if _, err := m.CreateTask(ctx, client.NewTask{ProjectPath: "/p/web", Template: "lead-workers", Members: []client.Member{one, {Role: client.RoleWorker, Program: "codex"}}}); err == nil {
		t.Fatal("a team with no prompt started")
	}
}
