package agentd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Change signals: a request that is not a read, a meta written, an event
// (not the streamed text); none for a read; none after stop.
func TestOnChange(t *testing.T) {
	m := newManager(t)
	var mu sync.Mutex
	var got []string
	stop := m.OnChange(func(what string) {
		mu.Lock()
		got = append(got, what)
		mu.Unlock()
	})
	seen := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	h := m.Handler()
	serve := func(method string) {
		r := httptest.NewRequest(method, "http://127.0.0.1/v1/nothing-here", nil)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	serve(http.MethodGet)
	if s := seen(); len(s) != 0 {
		t.Fatalf("a read signalled %v", s)
	}
	serve(http.MethodPost)
	if s := seen(); !slices.Equal(s, []string{ChangeWrite}) {
		t.Fatalf("a write signalled %v", s)
	}
	if err := m.store.Save(Meta{ID: "x1"}); err != nil {
		t.Fatal(err)
	}
	if s := seen(); !slices.Equal(s, []string{ChangeMeta}) {
		t.Fatalf("a meta written signalled %v", s)
	}
	m.eventSeen(Event{Kind: EventUpdate})
	m.eventSeen(Event{Kind: EventStatus})
	if s := seen(); !slices.Equal(s, []string{ChangeEvent}) {
		t.Fatalf("events signalled %v", s)
	}
	stop()
	serve(http.MethodPost)
	if s := seen(); len(s) != 0 {
		t.Fatalf("signalled after stop: %v", s)
	}
}

// /v1/changes streams the signals; Remote.Changes follows it.
func TestChangesStream(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := r.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m.Changed(ChangeTeam)
	m.Changed(ChangeTeam) // the same moment: one
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("no change came")
	}
	select {
	case <-ch:
		t.Fatal("one moment came as two")
	case <-time.After(3 * changesSettle):
	}
	cancel()
	for range ch {
	}
}

// A write through the API notifies Changes once served; a read does
// not. An approval asked and taken notifies it too.
func TestChangesOnWritesAndApprovals(t *testing.T) {
	m := newManager(t)
	wake, stop := m.Changes().Subscribe()
	defer stop()
	h := m.Handler()
	serve := func(method, path string) {
		r := httptest.NewRequest(method, path, nil)
		r.Host = "127.0.0.1:3536"
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	woken := func() bool {
		select {
		case <-wake:
			return true
		default:
			return false
		}
	}
	serve(http.MethodGet, "/v1/agents")
	if woken() {
		t.Fatal("a read notified")
	}
	serve(http.MethodPost, "/v1/sessions/none/cancel")
	if !woken() {
		t.Fatal("a write did not notify")
	}
	m.approvalSvc.addApproval(&Approval{ID: "a1", Session: "s"})
	if !woken() {
		t.Fatal("an approval asked did not notify")
	}
	if m.approvalSvc.takeApproval("a1") == nil || !woken() {
		t.Fatal("an approval taken did not notify")
	}
	if m.AnyAlive() {
		t.Fatal("a program runs in an empty agentd")
	}
}
