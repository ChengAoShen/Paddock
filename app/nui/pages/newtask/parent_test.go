package newtask_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// recordAdds is the sample, noting each agent added to a team.
type recordAdds struct {
	*client.Mock
	from  []string
	added []client.AddAgentInput
}

func (r *recordAdds) AddAgent(ctx context.Context, id string, in client.AddAgentInput) (string, error) {
	r.from, r.added = append(r.from, id), append(r.added, in)
	return r.Mock.AddAgent(ctx, id, in)
}

// /new?parent=id starts agents under a running agent: no project or
// workflow to choose, the prompt is its task, and Start adds it to that
// agent's team under it, then opens it.
func TestStartUnderParent(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	src := &recordAdds{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 2)
	nui.AddAgentUnder(a, "a-backend")
	frames(tt, 3)
	if p, q := a.Router.Path(), a.Router.Query("parent"); p != "/new" || q != "a-backend" {
		t.Fatalf("went to %q parent %q", p, q)
	}
	if !tt.HasText("Works under") || !tt.HasText("It works under Backend and reports to it") || tt.HasText("Workflow") {
		t.Fatalf("not a form under Backend: %q", tt.Texts())
	}
	if !tt.HasText("Say what it should do.") {
		t.Errorf("an empty task is not called missing: %q", tt.Texts())
	}
	if err := tt.Click("Start"); err == nil {
		frames(tt, 2)
	}
	if len(src.added) != 0 {
		t.Fatalf("started with no task: %+v", src.added)
	}
	typeInto(t, tt, "What to change, where, and how to know it is done", "Check the redirect")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if len(src.added) != 1 || src.from[0] != "a-backend" || src.added[0].Parent != "a-backend" || src.added[0].Task != "Check the redirect" {
		t.Fatalf("added %+v from %q", src.added, src.from)
	}
	w := a.Workspace()
	var got client.Agent
	for _, ag := range w.Agents {
		if ag.ParentID == "a-backend" && ag.TaskDesc == "Check the redirect" || ag.ParentID == "a-backend" && got.ID == "" {
			got = ag
		}
	}
	if got.ID == "" || a.Router.Path() != "/session/"+got.ID {
		t.Fatalf("went to %q, added %+v", a.Router.Path(), got)
	}

	// An agent the workspace does not have: no parent, the plain start page.
	nui.AddAgentUnder(a, "zz-unknown")
	frames(tt, 3)
	if tt.HasText("Works under") {
		t.Errorf("an unknown agent gave a parent: %q", tt.Texts())
	}
}
