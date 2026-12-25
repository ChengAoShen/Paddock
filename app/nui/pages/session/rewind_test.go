package session

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// rewindSample answers a preview and a restore when it is told to.
type rewindSample struct {
	*sample.Mock
	previews chan struct{}
	restore  chan struct{}
	restored *int
}

func newRewindSample() rewindSample {
	return rewindSample{sample.New(false), make(chan struct{}, 4), make(chan struct{}, 4), new(int)}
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
	select {
	case <-m.restore:
		*m.restored = n
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Restore on a checkpoint shows what would change before it does it: while
// it is read, Escape closes it; Cancel and Restore are at the right.
func TestCheckpointRewindPreview(t *testing.T) {
	m := newRewindSample()
	a, tt, until := asyncApp(t, m, "/session/a-backend")
	until("the conversation", func() bool { return tt.HasText("Changes · 3") })
	toggleChanges(a)
	until("the changes", func() bool { return tt.HasText("Checkpoints") })
	n := detail(t, m.Mock, "a-backend").Checkpoints
	nuitest.Click(t, tt, "Restore")
	nuitest.Want(t, tt, "Loading rewind preview…")
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, "Loading rewind preview…")
	nuitest.Click(t, tt, "Restore")
	m.previews <- struct{}{}
	until("the preview", func() bool { return tt.HasText("Rewind test summary") })
	nuitest.Want(t, tt, "src/rewind.go", "+3 / −2", "1 files  +3 / −2", "Diff preview is truncated.")
	// The dialog's button, the panel's behind it.
	nuitest.Click(t, tt, "Restore")
	m.restore <- struct{}{}
	until("the restore", func() bool { return !tt.HasText("Rewind test summary") })
	if *m.restored != n[len(n)-1].N {
		t.Fatalf("restored checkpoint %d, want %d", *m.restored, n[len(n)-1].N)
	}
}

// A fresh session made with the restore opens only where the person still
// waits for it.
func TestFreshRewindCompletionKeepsCurrentPage(t *testing.T) {
	for _, action := range []string{"dismiss", "navigate", "follow"} {
		t.Run(action, func(t *testing.T) {
			m := newRewindSample()
			a, tt, until := asyncApp(t, m, "/session/a-backend")
			until("the conversation", func() bool { return tt.HasText("Changes · 3") })
			toggleChanges(a)
			until("the changes", func() bool { return tt.HasText("Checkpoints") })
			nuitest.Click(t, tt, "Restore")
			m.previews <- struct{}{}
			until("the preview", func() bool { return tt.HasText("Rewind test summary") })
			nuitest.Click(t, tt, "Also start a fresh session (clear agent context)", "Restore")
			want := "/session/a-backend"
			switch action {
			case "dismiss":
				nuitest.Click(t, tt, "Cancel")
				nuitest.Gone(t, tt, "Rewind test summary")
			case "navigate":
				want = "/board"
				a.Go(want)
			}
			m.restore <- struct{}{}
			until("the fresh session", func() bool { return tt.HasText("Restored and started a fresh session") })
			got := a.Router.Path()
			if action == "follow" {
				if got == want || !strings.HasPrefix(got, "/session/") {
					t.Fatalf("the fresh session was not opened: %s", got)
				}
			} else if got != want {
				t.Fatalf("the restore went to %s, want %s", got, want)
			}
		})
	}
}
