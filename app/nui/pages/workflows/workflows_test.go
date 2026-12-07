package workflows_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/workflows"
)

// A badge opens its controls; Pause pauses the workflow.
func TestMenuPauses(t *testing.T) {
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	src := client.NewMock(false)
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	defer a.Close()
	ws, _ := src.Workspace(context.Background())
	var id string
	for _, f := range ws.Workflows {
		if workflows.KeepsGoing(f.Kind) && !f.Paused && !f.Disabled {
			id = f.ID
			break
		}
	}
	if id == "" {
		t.Skip("no running workflow in the sample")
	}
	var opened string
	tt := ui.NewTester(func(c *ui.Context) {
		w := a.Workspace()
		ui.Column(c).Padding(20).Children(func() {
			for i := range w.Workflows {
				if f := &w.Workflows[i]; f.ID == id {
					workflows.Menu(c, a, f, func(task string) { opened = task })
				}
			}
		})
	}, 800, 600)
	tt.Frame()
	if err := tt.Click(nui.T(workflows.Kinds[kindOf(ws, id)].Name)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Pause") || !tt.HasText("Run now") {
		t.Fatalf("no controls: %q", tt.Texts())
	}
	if err := tt.Click("Pause"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	list, _ := src.Workflows(context.Background())
	for _, f := range list {
		if f.ID == id && !f.Paused {
			t.Errorf("%s not paused", id)
		}
	}
	_ = opened
}

func kindOf(w *client.Workspace, id string) string {
	for _, f := range w.Workflows {
		if f.ID == id {
			return f.Kind
		}
	}
	return ""
}
