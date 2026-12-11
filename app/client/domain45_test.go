package client

import (
	"context"
	"testing"
	"time"
)

func TestMockDomain45Contracts(t *testing.T) {
	ctx := context.Background()
	m := NewMock(false)
	defer m.Close()

	// Rewind preview
	pv, err := m.PreviewRestore(ctx, "a-backend", 2)
	if err != nil || pv.Checkpoint != 2 || len(pv.Files) == 0 {
		t.Fatalf("PreviewRestore: %+v %v", pv, err)
	}

	// Share links
	s, err := m.CreateShare(ctx, "d1", ShareOptions{Passcode: "secret"})
	if err != nil || s.ID == "" || s.URL == "" {
		t.Fatalf("CreateShare: %+v %v", s, err)
	}
	list, err := m.Shares(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("Shares: %+v %v", list, err)
	}
	if err := m.RevokeShare(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.Shares(ctx); len(list) != 0 {
		t.Fatalf("expected 0 shares after revoke, got %d", len(list))
	}

	// Scheduled Events & Project Memory
	ev, err := m.CreateEvent(ctx, Event{ProjectID: "p1", Title: "Demo", DeadlineAt: time.Now().UTC().Add(12 * time.Hour)})
	if err != nil || ev.ID == "" {
		t.Fatalf("CreateEvent: %+v %v", ev, err)
	}
	if _, err := m.UpdateEvent(ctx, ev.ID, map[string]any{"status": "running"}); err != nil {
		t.Fatal(err)
	}
	if evs, err := m.Events(ctx, "p1"); err != nil || len(evs) != 1 || evs[0].Status != "running" {
		t.Fatalf("Events: %+v %v", evs, err)
	}
	if err := m.SetDeliverableEvent(ctx, "d1", ev.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteEvent(ctx, ev.ID); err != nil {
		t.Fatal(err)
	}

	mem, err := m.SaveProjectMemory(ctx, "p1", "# Notes\n- Ship cleanly")
	if err != nil || mem.Content == "" {
		t.Fatalf("SaveProjectMemory: %+v %v", mem, err)
	}
	got, err := m.ProjectMemory(ctx, "p1")
	if err != nil || got.Content != mem.Content {
		t.Fatalf("ProjectMemory: %+v %v", got, err)
	}
}
