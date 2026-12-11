package agentd

import (
	"context"
	"fmt"
)

// Events streams a session's events after since: first those logged,
// then new ones as they happen. The channel closes when ctx ends, the
// session stops, or the reader falls too far behind (reconnect with the
// last seq seen).
func (m *Manager) Events(ctx context.Context, id string, since int64) (<-chan Event, error) {
	if r := m.remote(id); r != nil {
		return r.Events(ctx, id, since)
	}
	s := m.get(id)
	if s == nil {
		if _, err := m.store.Load(id); err != nil {
			return nil, fmt.Errorf("no session %s", id)
		}
		past, err := m.store.ReadEvents(id, since)
		if err != nil {
			return nil, err
		}
		out := make(chan Event)
		go func() {
			defer close(out)
			for _, e := range past {
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			}
		}()
		return out, nil
	}
	past, live, err := s.subscribe(since)
	if err != nil {
		return nil, err
	}
	out := make(chan Event)
	go func() {
		defer close(out)
		defer s.unsubscribe(live)
		for _, e := range past {
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
		for {
			select {
			case e, ok := <-live:
				if !ok {
					return
				}
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// Publish adds an event to a running session's log and stream (used by
// extensions, e.g. kind "bus" for team messages). It reports whether the
// session is running.
func (m *Manager) Publish(id, kind string, data any) bool {
	if r := m.remote(id); r != nil {
		return r.Publish(id, kind, data)
	}
	s := m.get(id)
	if s == nil {
		return false
	}
	s.publish(kind, data)
	return true
}
