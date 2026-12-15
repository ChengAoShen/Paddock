package sample

import (
	"context"
	"strings"
	"testing"

	"paddock/app/client"
)

func TestMockAttach(t *testing.T) {
	ctx := context.Background()
	m := New(false)
	var _ client.TeamAPI = m
	var _ client.TeamAPI = (*client.Live)(nil)
	w, _ := m.Workspace(ctx)
	for _, c := range []struct{ id, parent, want string }{
		{"a-lead", "a-lead", "itself"},
		{"a-lead", "a-backend", "works under"},
		{"a-backend", "a-lead", "already"},
		{"a-ci", "a-explore", "sub-agents"},
	} {
		if err := client.CanAttach(w, c.id, c.parent); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s under %s: %v, want %q", c.id, c.parent, err, c.want)
		}
		if err := m.AttachAgent(ctx, c.id, c.parent); err == nil {
			t.Errorf("%s under %s: allowed", c.id, c.parent)
		}
	}

	// A solo task's lead goes under a worker of the passkey task: its task
	// is gone, it is one of the passkey team's.
	if err := m.AttachAgent(ctx, "a-ci", "a-backend"); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	var ci *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == "a-ci" {
			ci = &w.Agents[i]
		}
	}
	if ci == nil || ci.TaskID != "t-passkey" || ci.ParentID != "a-backend" || ci.Role != client.RoleWorker {
		t.Fatalf("a-ci: %+v", ci)
	}
	for _, tk := range w.Tasks {
		if tk.ID == "t-ci" {
			t.Fatal("t-ci stayed on the board")
		}
	}
	d, _ := m.Session(ctx, "a-backend")
	if last := d.Items[len(d.Items)-1]; last.Kind != "notice" || !strings.Contains(last.Text, "now works under") {
		t.Fatalf("a-backend's last item %+v", last)
	}

	// Out again: a task of its own.
	if !client.CanDetach(w, "a-ci") || client.CanDetach(w, "a-lead") {
		t.Fatal("CanDetach")
	}
	if err := m.DetachAgent(ctx, "a-ci"); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.ID == "a-ci" && (a.ParentID != "" || a.TaskID == "t-passkey" || a.Role != client.RoleLead) {
			t.Fatalf("a-ci after detach: %+v", a)
		}
	}
}
