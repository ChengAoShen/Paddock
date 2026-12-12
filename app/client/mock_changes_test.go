package client

import (
	"context"
	"sync"
	"testing"
)

func TestMockChangesConcurrentMutations(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	ctx := t.Context()
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			for range 100 {
				subCtx, cancel := context.WithCancel(ctx)
				changes := m.Changes(subCtx)
				cancel()
				for range changes {
				}
			}
		})
	}
	workers.Go(func() {
		for range 400 {
			if _, err := m.CreateEvent(ctx, Event{}); err != nil {
				t.Error(err)
			}
		}
	})
	workers.Wait()
}
