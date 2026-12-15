package sample

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

// The sample has a team with an advisor, a consultation and a held
// report in its executor's conversation; its advisor can be asked,
// changed, removed and added again; a new team of the template has one.
func TestMockAdvisor(t *testing.T) {
	m := New(false)
	m.SetTurnTime(10 * time.Millisecond)
	defer m.Close()
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	var task *client.Task
	for i := range w.Tasks {
		if w.Tasks[i].Advisor != nil {
			task = &w.Tasks[i]
		}
	}
	if task == nil || task.Template != client.TemplateAdvised || task.Advisor.Program != "claude" {
		t.Fatalf("no team with an advisor: %+v", task)
	}
	d, err := m.Session(ctx, task.Lead)
	if err != nil {
		t.Fatal(err)
	}
	consults, held := 0, 0
	for _, it := range d.Items {
		if it.Tool != nil && strings.HasSuffix(it.Tool.Title, "consult") {
			if model, _ := client.ConsultAnswer(it.Tool.Output); model == "claude-opus-5-5" {
				consults++
			}
		}
		if it.Note != nil && it.Note.Kind == client.NoteAdvisorHeld {
			held++
		}
	}
	if consults != 1 || held != 1 {
		t.Fatalf("consults %d held %d", consults, held)
	}
	if err := m.AskAdvisor(ctx, task.ID, task.Lead, "Anything else?"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, _ = m.Session(ctx, task.Lead)
		if n := d.Items[len(d.Items)-1].Note; n != nil && n.Kind == client.NoteAdvisorAnswer && n.Title == "Anything else?" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no answer")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := m.SetAdvisor(ctx, task.ID, client.AdvisorSpec{ReviewPlan: true, Cap: 2}); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveAdvisor(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.Role == client.RoleAdvisor && a.TaskID == task.ID {
			t.Fatal("removed advisor still there")
		}
	}
	if err := m.AddAdvisor(ctx, task.ID, client.AdvisorSpec{Program: "codex", ReviewDone: true}); err != nil {
		t.Fatal(err)
	}
	nt, err := m.CreateTask(ctx, client.NewTask{Title: "Add", Prompt: "Write add.go", ProjectPath: "web", Template: client.TemplateAdvised, Members: []client.Member{{Program: "codex", Model: "gpt-6-luna"}}})
	if err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	for _, x := range w.Tasks {
		if x.ID == nt.ID && (x.Advisor == nil || !x.Advisor.ReviewDone || x.Advisor.Model != "claude-opus-5-5") {
			t.Fatalf("new team's advisor %+v", x.Advisor)
		}
	}
}
