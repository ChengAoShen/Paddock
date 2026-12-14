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
	ch, _, err := m.EventsFrom(ctx, id, since)
	return ch, err
}

// EventsFrom is Events that also says the seq of the last event logged
// when the stream began (-1 when unknown, a session of another machine):
// the stream's backlog ends there. An app opening a conversation folds
// the backlog out of sight and shows it once that seq is in, rather than
// show it building up from the first message.
func (m *Manager) EventsFrom(ctx context.Context, id string, since int64) (<-chan Event, int64, error) {
	if r := m.remote(id); r != nil {
		ch, err := r.Events(ctx, id, since)
		return ch, -1, err
	}
	s := m.get(id)
	if s == nil {
		if _, err := m.store.Load(id); err != nil {
			return nil, -1, fmt.Errorf("no session %s", id)
		}
		past, err := m.store.ReadEvents(id, since)
		if err != nil {
			return nil, -1, err
		}
		last := since
		if n := len(past); n > 0 {
			last = max(last, past[n-1].Seq)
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
		return out, last, nil
	}
	past, live, last, err := s.subscribe(since)
	if err != nil {
		return nil, -1, err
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
	return out, last, nil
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
