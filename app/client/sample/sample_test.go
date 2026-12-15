package sample

import (
	"bytes"
	"context"
	"image/png"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

func TestMockIsConsistent(t *testing.T) {
	m := New(false)
	defer m.Close()
	ctx := context.Background()
	w, err := m.Workspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tasks := map[string]bool{}
	for _, task := range w.Tasks {
		tasks[task.ID] = true
	}
	agents := map[string]client.Agent{}
	for _, a := range w.Agents {
		agents[a.ID] = a
	}
	for _, a := range w.Agents {
		if !tasks[a.TaskID] {
			t.Errorf("agent %s has unknown task %s", a.ID, a.TaskID)
		}
		if a.ParentID != "" {
			if _, ok := agents[a.ParentID]; !ok {
				t.Errorf("agent %s has unknown parent %s", a.ID, a.ParentID)
			}
		}
		if a.Icon == "" || a.Status == "" {
			t.Errorf("agent %s lacks icon or status", a.ID)
		}
		d, err := m.Session(ctx, a.ID)
		if err != nil {
			t.Fatalf("session %s: %v", a.ID, err)
		}
		if len(d.Items) == 0 || len(d.Team) == 0 {
			t.Errorf("session %s is empty", a.ID)
		}
	}
	for _, ap := range w.Approvals {
		if _, ok := agents[ap.SessionID]; !ok {
			t.Errorf("approval %s for unknown session", ap.ID)
		}
		if len(ap.Options) == 0 {
			t.Errorf("approval %s has no options", ap.ID)
		}
	}
	// The sample covers what the screens and the brief ask for.
	want := map[string]bool{"openai": false, "claude": false, "githubcopilot": false, "zhipu": false, "minimax": false, "hunyuan": false, "kimi": false, "deepseek": false}
	for _, a := range w.Accounts {
		if _, ok := want[a.Icon]; ok {
			want[a.Icon] = true
		}
	}
	for icon, ok := range want {
		if !ok {
			t.Errorf("no %s account in the sample", icon)
		}
	}
	programs := map[string]bool{}
	for _, a := range w.Agents {
		programs[a.Program] = true
	}
	for _, p := range []string{"claude", "codex", "antigravity"} {
		if !programs[p] {
			t.Errorf("no %s agent in the sample", p)
		}
	}
	for _, d := range w.Deliverables {
		mime, b, err := m.File(ctx, "dlv:"+d.ID)
		if err != nil || len(b) == 0 {
			t.Fatalf("deliverable %s: %v", d.ID, err)
		}
		switch d.Kind {
		case "image":
			if _, err := png.Decode(bytes.NewReader(b)); err != nil {
				t.Errorf("%s is not a PNG: %v", d.ID, err)
			}
		case "pdf":
			if !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b, []byte("startxref")) {
				t.Errorf("%s is not a PDF", d.ID)
			}
		}
		if mime == "" {
			t.Errorf("%s has no type", d.ID)
		}
	}
}

func TestMockActions(t *testing.T) {
	m := New(false)
	m.delay = 10 * time.Millisecond
	defer m.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := m.Changes(ctx)

	// Backend has three requests waiting; it goes on after the last.
	for _, id := range []string{"ap-5", "ap-6", "ap-2"} {
		if err := m.Answer(ctx, id, "allow"); err != nil {
			t.Fatal(err)
		}
	}
	w, _ := m.Workspace(ctx)
	for _, ap := range w.Approvals {
		if ap.ID == "ap-2" {
			t.Fatal("answered approval still pending")
		}
	}
	for _, a := range w.Agents {
		if a.ID == "a-backend" && a.Status != client.StatusRunning {
			t.Fatalf("backend after approval: %s", a.Status)
		}
	}
	if err := m.Answer(ctx, "ap-2", "allow"); err == nil {
		t.Fatal("answered twice")
	}
	select {
	case <-changes:
	case <-time.After(time.Second):
		t.Fatal("no change after an answer")
	}

	if err := m.Prompt(ctx, "a-lead", client.PromptInput{Text: "also add a test", Images: []client.ImageInput{{Data: "iVBORw0KGgo=", Mime: "image/png"}}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	d, _ := m.Session(ctx, "a-lead")
	last := d.Items[len(d.Items)-1]
	if last.Kind != "agent" || !strings.Contains(last.Text, "screenshot") {
		t.Fatalf("no reply to the prompt: %+v", last)
	}

	task, err := m.CreateTask(ctx, client.NewTask{Prompt: "Add dark mode to settings", Template: "lead-workers",
		Members: []client.Member{{Program: "claude", Model: "claude-sonnet-5-5"}, {Program: "codex", Model: "gpt-6.2-sol"}}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	w, _ = m.Workspace(ctx)
	if w.Tasks[0].ID != task.ID || w.Tasks[0].Status != client.StatusRunning {
		t.Fatalf("new task: %+v", w.Tasks[0])
	}
	n := 0
	for _, a := range w.Agents {
		if a.TaskID == task.ID {
			n++
		}
	}
	// As the daemon does: the lead only; the worker is planned until the
	// lead starts it.
	if n != 1 || len(w.Tasks[0].Planned) != 1 {
		t.Fatalf("new task has %d agents, %d planned", n, len(w.Tasks[0].Planned))
	}
	if pa := client.PlannedAgents(w); len(pa) != 1 || !pa[0].Planned || pa[0].ParentID != w.Tasks[0].Lead || pa[0].Program != "codex" {
		t.Fatalf("planned agents: %+v", pa)
	}
	// A worker the lead starts takes the placeholder's place.
	w.Agents = append(w.Agents, client.Agent{ID: "w1", TaskID: task.ID, ParentID: w.Tasks[0].Lead, Name: "Reviewer of the tests", Role: client.RoleWorker, Program: "codex"})
	if left := client.StillPlanned(w, w.Tasks[0]); len(left) != 0 || len(client.PlannedAgents(w)) != 0 {
		t.Fatalf("still planned after the lead started a codex worker: %+v", left)
	}
	if _, err := m.CreateTask(ctx, client.NewTask{Prompt: "x"}); err == nil {
		t.Fatal("task without agents accepted")
	}
}
