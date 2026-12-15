package nui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// countingSource counts workspace reads.
type countingSource struct {
	client.Source
	reads atomic.Int64
}

func (s *countingSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	s.reads.Add(1)
	return s.Source.Workspace(ctx)
}

// cachedBackend is a backend that already holds a workspace.
type cachedBackend struct {
	*SourceBackend
	w *client.Workspace
}

func (b cachedBackend) CachedWorkspace() *client.Workspace { return b.w }

// One read per change: a workspace that comes with the event is shown as
// it is, and one with nothing new keeps what the pages loaded.
func TestWorkspaceEventIsNotReadAgain(t *testing.T) {
	src := &countingSource{Source: sample.New(true)}
	b := NewSourceBackend(src, Platform{})
	defer b.Close()
	cached := &client.Workspace{Source: "hub"}
	a := New(cachedBackend{b, cached}, Options{Start: "/board", Sync: true})
	a.Attach(func(fn func()) { fn() })
	defer a.Close()
	if a.ws != cached {
		t.Fatalf("the backend's workspace was not shown at attach: %+v", a.ws)
	}
	if n := src.reads.Load(); n != 0 {
		t.Fatalf("attaching with a workspace read it again (%d reads)", n)
	}

	loaded := &entry{ready: true, used: time.Now()}
	a.cache["plan:rules"] = loaded
	next := &client.Workspace{Source: "hub", Here: "x"}
	a.onEvent(Event{Kind: EventWorkspace, Workspace: next, Unchanged: true})
	if a.ws != next || loaded.stale {
		t.Fatalf("an unchanged workspace: shown %v, page loads stale %v", a.ws == next, loaded.stale)
	}
	changed := &client.Workspace{Source: "hub", Here: "y"}
	a.onEvent(Event{Kind: EventWorkspace, Workspace: changed})
	if a.ws != changed || !loaded.stale {
		t.Fatalf("a changed workspace: shown %v, page loads stale %v", a.ws == changed, loaded.stale)
	}
	if n := src.reads.Load(); n != 0 {
		t.Fatalf("workspace events with the workspace read it again (%d reads)", n)
	}
	// An event without one (an action) still reads.
	a.onEvent(Event{Kind: EventWorkspace})
	if n := src.reads.Load(); n != 1 {
		t.Fatalf("a bare workspace event: %d reads, want 1", n)
	}
}
