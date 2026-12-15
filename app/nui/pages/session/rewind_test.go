package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

type rewindSample struct {
	*sample.Mock
	restores chan int
	previews chan struct{}
}

func (m rewindSample) PreviewRestore(ctx context.Context, id string, n int) (*client.RewindPreview, error) {
	select {
	case <-m.previews:
		return &client.RewindPreview{Summary: "Rewind test summary", Files: []client.RewindFile{{Path: "src/rewind.go", Status: "modified", Added: 3, Deleted: 2}}, TotalAdded: 3, TotalDeleted: 2, Patch: "-before\n+after", Truncated: true}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (m rewindSample) Restore(ctx context.Context, id string, n int) error {
	m.restores <- n
	return nil
}
func TestCheckpointRewindPreview(t *testing.T) {
	restores, previews := make(chan int, 2), make(chan struct{}, 2)
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return rewindSample{m, restores, previews} }, "/session/a-backend", false)
	updates := make(chan func(), 256)
	a.Attach(func(f func()) { updates <- f })
	d := &client.SessionDetail{Agent: client.Agent{ID: "a-backend"}}
	p := &nui.Page{App: a}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			checkpoint(c, p, &state{}, d, client.Checkpoint{N: 2})
			rewindDialog(c, p, d)
		})
	}, 1000, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	until := func(label string) {
		t.Helper()
		timeout := time.After(time.Second)
		for !tt.HasText(label) {
			select {
			case f := <-updates:
				f()
				tt.Frame()
			case <-timeout:
				t.Fatalf("missing %q in %q", label, tt.Texts())
			}
		}
	}
	tt.Frame()
	click("Restore")
	if !tt.HasText("Loading rewind preview…") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Loading rewind preview…") {
		t.Fatal("Escape left preview open")
	}
	click("Restore")
	previews <- struct{}{}
	until("Rewind test summary")
	for _, label := range []string{"src/rewind.go", "+3 / −2", "1 files  +3 / −2", "Diff preview is truncated."} {
		if !tt.HasText(label) {
			t.Errorf("missing %q in %q", label, tt.Texts())
		}
	}
	// Choose the modal button while the other Restore button is behind it.
	click("Restore")
	select {
	case n := <-restores:
		if n != 2 {
			t.Fatalf("restored checkpoint %d", n)
		}
	default:
		t.Fatal("Restore was not called")
	}
}

func TestFreshRewindCompletionKeepsCurrentPage(t *testing.T) {
	for _, action := range []string{"dismiss", "navigate", "follow"} {
		t.Run(action, func(t *testing.T) {
			a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
				return rewindSample{Mock: m, restores: make(chan int, 1)}
			}, "/session/a-backend", false)
			updates := make(chan func(), 256)
			a.Attach(func(f func()) { updates <- f })
			d := &client.SessionDetail{Agent: client.Agent{ID: "a-backend", Program: "codex"}}
			p := &nui.Page{App: a, Router: a.Router}
			dialog := &rewindState{open: true, freshSession: true, checkpoint: 2}
			pageStateOf(a).rewinds[d.Agent.ID] = dialog
			tt := ui.NewTester(func(c *ui.Context) { rewindDialog(c, p, d) }, 1000, 800)
			tt.Frame()
			if err := tt.Click("Restore"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !dialog.restoring {
				t.Fatal("restore callback was not queued")
			}
			want := a.Router.Path()
			switch action {
			case "dismiss":
				if err := tt.Click("Cancel"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if dialog.open {
					t.Fatal("Cancel left dialog open")
				}
			case "navigate":
				want = "/board"
				a.Router.Push(want)
			}
			timeout := time.After(3 * time.Second)
			for dialog.restoring {
				select {
				case f := <-updates:
					f()
				case <-timeout:
					t.Fatal("restore did not complete")
				}
			}
			if action == "follow" {
				if got := a.Router.Path(); got == want || !strings.HasPrefix(got, "/session/") {
					t.Fatalf("fresh session was not opened: %s", got)
				}
			} else if got := a.Router.Path(); got != want {
				t.Fatalf("completed restore navigated to %s, want %s", got, want)
			}
		})
	}
}
