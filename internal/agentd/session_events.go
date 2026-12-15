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
		if parent, call, ok := m.subagentOf(id); ok {
			// a sub-agent its program ran: its own conversation
			// (subagent_events.go)
			return m.subagentEvents(ctx, parent, call, since)
		}
		if _, err := m.store.Load(id); err != nil {
			return nil, -1, fmt.Errorf("no session %s", id)
		}
		// The log is sent as it is read, a line at a time: a log of tens
		// of MB is never held whole (an app opening a long conversation
		// made the Hub hold all of it until the stream had sent it).
		last, err := m.store.LastSeq(id)
		if err != nil {
			return nil, -1, err
		}
		last = max(last, since)
		out := make(chan Event)
		go func() {
			defer close(out)
			_ = m.store.EachEvent(id, since, func(e Event) bool {
				if e.Seq > last {
					return false
				}
				select {
				case out <- e:
					return true
				case <-ctx.Done():
					return false
				}
			})
		}()
		return out, last, nil
	}
	// A running session: what was logged up to now (first) is read from
	// the log as it is sent, outside the session's lock; then subscribe
	// gives what came after it, with nothing lost or repeated, and the
	// new events.
	first, err := m.store.LastSeq(id)
	if err != nil {
		return nil, -1, err
	}
	first = max(first, since)
	out := make(chan Event)
	go func() {
		defer close(out)
		send := func(e Event) bool {
			select {
			case out <- e:
				return true
			case <-ctx.Done():
				return false
			}
		}
		ok := true
		_ = m.store.EachEvent(id, since, func(e Event) bool {
			if e.Seq > first {
				return false
			}
			ok = send(e)
			return ok
		})
		if !ok {
			return
		}
		past, live, _, err := s.subscribe(first)
		if err != nil {
			return
		}
		defer s.unsubscribe(live)
		for _, e := range past {
			if !send(e) {
				return
			}
		}
		for {
			select {
			case e, ok := <-live:
				if !ok {
					return
				}
				if !send(e) {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, first, nil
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
