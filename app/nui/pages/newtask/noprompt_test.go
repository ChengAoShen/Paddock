package newtask

import (
	"context"
	"testing"

	"paddock/app/client"
)

// A single agent, an executor + advisor and a lead + workers need no
// prompt (they open idle); versions, a pipeline and a goal do.
func TestPromptOptionalForSingleAgent(t *testing.T) {
	w, err := client.NewMock(false).Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f := newForm()
	f.project = w.Projects[0].ID
	f.members = membersFor(w, f.workflow())
	if m := f.missing(w); m != "" {
		t.Fatalf("a single agent with no prompt: %q", m)
	}
	f.wfID = kLeadWorkers
	f.members = membersFor(w, f.workflow())
	if m := f.missing(w); m != "" {
		t.Fatalf("lead + workers with no prompt: %q", m)
	}
	f.prompt = "Add passkeys"
	if m := f.missing(w); m != "" {
		t.Fatalf("lead + workers with a prompt: %q", m)
	}
	for _, id := range []string{kVariants, kGoal, kPipeline} {
		g := newForm()
		g.project, g.wfID = f.project, id
		g.members = membersFor(w, g.workflow())
		g.stages = []stage{{Name: "a", Members: g.members}}
		if m := g.missing(w); m == "" {
			t.Errorf("%s with no prompt can start", id)
		}
	}
}
