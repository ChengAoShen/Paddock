package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

type shellTestSource struct {
	client.Source
	changes func(context.Context) <-chan client.Change
	read    func(context.Context) (*client.Workspace, error)
}

func (s shellTestSource) Changes(ctx context.Context) <-chan client.Change {
	return s.changes(ctx)
}

func (s shellTestSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	return s.read(ctx)
}

func waitForSourceTest(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("source operation did not finish")
	}
}

func TestSourceSwitchStopsWatcherWithOpenChanges(t *testing.T) {
	subscribed, done := make(chan struct{}), make(chan struct{})
	changes := make(chan client.Change)
	old := shellTestSource{Source: sample.New(false), changes: func(context.Context) <-chan client.Change {
		close(subscribed)
		return changes
	}}
	var p Paddock
	ctx, gen := p.switchSource(old)
	go func() {
		defer close(done)
		p.watchSource(ctx, old, gen)
	}()
	waitForSourceTest(t, subscribed)
	p.switchSource(nil)
	defer p.cancel()
	waitForSourceTest(t, done)
}

func TestSourceSwitchDiscardsStaleRefresh(t *testing.T) {
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	old := shellTestSource{Source: sample.New(false), read: func(context.Context) (*client.Workspace, error) {
		close(started)
		<-release
		return &client.Workspace{Source: "old"}, nil
	}}
	current := &client.Workspace{Source: "current"}
	next := shellTestSource{Source: sample.New(false), read: func(context.Context) (*client.Workspace, error) {
		return current, nil
	}}
	defer next.Close()
	events, badges := make(chan struct{}, 2), make(chan struct{}, 2)
	unsubscribe := (nuiBackend{}).Subscribe(func(e nui.Event) {
		if e.Kind == nui.EventWorkspace {
			events <- struct{}{}
		}
	})
	defer unsubscribe()
	p := &Paddock{onChange: func() { badges <- struct{}{} }}
	ctx, gen := p.switchSource(old)
	go func() {
		defer close(done)
		p.refresh(ctx, old, gen)
	}()
	waitForSourceTest(t, started)
	ctx, gen = p.switchSource(next)
	defer p.cancel()
	p.refresh(ctx, next, gen)
	close(release)
	waitForSourceTest(t, done)
	if p.cached() != current || len(events) != 1 || len(badges) != 1 {
		t.Fatalf("cache = %p, current = %p, workspace events = %d, badge updates = %d",
			p.cached(), current, len(events), len(badges))
	}
}

// A change the source tells with the workspace it read is passed on to the
// pages as it is: no read here, and the pages are told when it shows
// nothing new (they keep what they loaded).
func TestChangeWithWorkspaceIsNotReadAgain(t *testing.T) {
	var reads atomic.Int32
	changes := make(chan client.Change, 2)
	src := shellTestSource{Source: sample.New(false),
		changes: func(context.Context) <-chan client.Change { return changes },
		read: func(context.Context) (*client.Workspace, error) {
			reads.Add(1)
			return &client.Workspace{Source: "read"}, nil
		}}
	events := make(chan nui.Event, 4)
	unsubscribe := (nuiBackend{}).Subscribe(func(e nui.Event) {
		if e.Kind == nui.EventWorkspace {
			events <- e
		}
	})
	defer unsubscribe()
	var p Paddock
	ctx, gen := p.switchSource(src)
	defer p.cancel()
	go p.watchSource(ctx, src, gen)
	w1 := &client.Workspace{Source: "hub", Here: "a"}
	w2 := &client.Workspace{Source: "hub", Here: "a", Updated: time.Now()} // only its clock moved
	changes <- client.Change{Kind: "workspace", Workspace: w1}
	changes <- client.Change{Kind: "workspace", Workspace: w2}
	for i, want := range []struct {
		w         *client.Workspace
		unchanged bool
	}{{w1, false}, {w2, true}} {
		select {
		case e := <-events:
			if e.Workspace != want.w || e.Unchanged != want.unchanged {
				t.Fatalf("event %d: workspace %p (want %p), unchanged %v (want %v)", i, e.Workspace, want.w, e.Unchanged, want.unchanged)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("event %d did not come", i)
		}
	}
	if n := reads.Load(); n != 0 {
		t.Fatalf("changes with their workspace read it %d times", n)
	}
	if p.cached() != w2 {
		t.Fatal("the shell's cache is not the last workspace")
	}
}

// Every Hub notification asks for a reload: while one runs, the rest are
// folded into a single one after it instead of each reading the whole
// workspace from the Hub at once (the Hub spent its time in GC).
func TestRefreshSoonFoldsBurst(t *testing.T) {
	var reads atomic.Int32
	started, release := make(chan struct{}, 1), make(chan struct{})
	src := shellTestSource{Source: sample.New(false), read: func(context.Context) (*client.Workspace, error) {
		if reads.Add(1) == 1 {
			started <- struct{}{}
			<-release
		}
		return &client.Workspace{Source: "burst"}, nil
	}}
	var p Paddock
	p.switchSource(src)
	defer p.cancel()
	p.refreshSoon()
	waitForSourceTest(t, started)
	for range 50 {
		p.refreshSoon()
	}
	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.mu.Lock()
		busy := p.soonBusy
		p.mu.Unlock()
		if !busy && reads.Load() >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("reloads still running: %d reads", reads.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := reads.Load(); n != 2 {
		t.Fatalf("a burst of 51 asks read the workspace %d times, want 2", n)
	}
	if w := p.cached(); w == nil || w.Source != "burst" {
		t.Fatalf("cache = %+v", w)
	}
}
