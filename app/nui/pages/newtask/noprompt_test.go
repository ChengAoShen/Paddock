package newtask

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// A single agent needs no prompt; every other workflow does.
func TestPromptOptionalForSingleAgent(t *testing.T) {
	w, err := client.NewMock(false).Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f := newForm()
	f.project = w.Projects[0].ID
	f.members = membersFor(w, f.workflow(), f.starts)
	if m := f.missing(w); m != "" {
		t.Fatalf("a single agent with no prompt: %q", m)
	}
	f.wfID = kLeadWorkers
	f.members = membersFor(w, f.workflow(), f.starts)
	if m := f.missing(w); m != nui.T("Write a prompt to start.") {
		t.Fatalf("lead + workers with no prompt: %q", m)
	}
	f.prompt = "Add passkeys"
	if m := f.missing(w); m != "" {
		t.Fatalf("lead + workers with a prompt: %q", m)
	}
	// A title alone is no prompt.
	f.prompt, f.title = "", "Passkeys"
	if m := f.missing(w); m == "" {
		t.Fatal("lead + workers with only a title")
	}
	for _, id := range []string{kVariants, kReview, kLoop, kPipeline, kWatch} {
		g := newForm()
		g.project, g.wfID = f.project, id
		g.members = membersFor(w, g.workflow(), g.starts)
		g.stages = []stage{{Name: "a", Members: g.members}}
		g.ref = "pr"
		g.until = "judge"
		if m := g.missing(w); m == "" {
			t.Errorf("%s with no prompt can start", id)
		}
	}
}
