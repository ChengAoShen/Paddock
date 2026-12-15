package sample

import (
	"context"
	"sync"
	"testing"

	"paddock/app/client"
)

func TestMockChangesConcurrentMutations(t *testing.T) {
	m := New(false)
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
			if _, err := m.CreateDeadline(ctx, client.Deadline{}); err != nil {
				t.Error(err)
			}
		}
	})
	workers.Wait()
}
