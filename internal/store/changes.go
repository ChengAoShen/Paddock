package store

import "paddock/internal/changed"

// SetChanges has the store notify sig on the writes that change what
// needs the person (a message sent, a team event, a deliverable, a
// planned event): the team layer passes agentd's Changes, which its
// loops wait on.
func (s *Store) SetChanges(sig *changed.Signal) { s.changes.Store(sig) }

// changed notifies the signal SetChanges gave, if any.
func (s *Store) changed() {
	if sig := s.changes.Load(); sig != nil {
		sig.Notify()
	}
}

// DeadlinesChanged is notified on every write of a planned event (its
// creation, an edit, a claim, its end, its removal): the planner's runner
// waits on it to arm its timer again.
func (s *Store) DeadlinesChanged() *changed.Signal { return &s.deadlines }

// deadlineWritten notifies DeadlinesChanged and the general signal.
func (s *Store) deadlineWritten() {
	s.deadlines.Notify()
	s.changed()
}
