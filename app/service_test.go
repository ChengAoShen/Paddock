package main

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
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
	old := shellTestSource{Source: client.NewMock(false), changes: func(context.Context) <-chan client.Change {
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
	old := shellTestSource{Source: client.NewMock(false), read: func(context.Context) (*client.Workspace, error) {
		close(started)
		<-release
		return &client.Workspace{Source: "old"}, nil
	}}
	current := &client.Workspace{Source: "current"}
	next := shellTestSource{Source: client.NewMock(false), read: func(context.Context) (*client.Workspace, error) {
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
