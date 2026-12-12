package agentd

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// StopIdle is Meta.StopReason of a session Paddock stopped because it had
// been idle a while (a team member that finished its part): its process
// ended to free the machine; its conversation and log stay and the next
// message resumes it. A session stopped by the person has no reason.
const StopIdle = "idle"

// StopRequest is POST /v1/sessions/{id}/stop's optional body.
type StopRequest struct {
	// Reason is StopIdle when Paddock stops an idle session; empty for a
	// stop by the person.
	Reason string `json:"reason,omitempty"`
	Force  bool   `json:"force,omitempty"`
}

// viewers counts the clients that follow a session's events through the
// API (an app with its conversation open) and when the last one left.
type viewers struct {
	mu   sync.Mutex
	open map[string]int
	last map[string]time.Time
}

func (v *viewers) add(id string, d int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.open == nil {
		v.open, v.last = map[string]int{}, map[string]time.Time{}
	}
	v.open[id] += d
	if v.open[id] <= 0 {
		delete(v.open, id)
	}
	v.last[id] = time.Now()
}

// forget drops what is known of a session removed for good.
func (v *viewers) forget(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.open, id)
	delete(v.last, id)
}

// Viewed reports whether a client has the session's conversation open now
// and when one last had it (zero when none has since agentd started).
func (m *Manager) Viewed(id string) (open bool, last time.Time) {
	m.views.mu.Lock()
	defer m.views.mu.Unlock()
	return m.views.open[id] > 0, m.views.last[id]
}

// WorktreeDir is the folder of session worktrees ("" for each
// repository's own .paddock/worktrees).
func (m *Manager) WorktreeDir() string { return m.opts.WorktreeDir }

// StopIdleSession stops an idle session's agent process with the reason
// StopIdle. It refuses a session that is not idle: a turn, an approval or
// a start in progress is never cut short by it.
func (m *Manager) StopIdleSession(ctx context.Context, id string) error {
	return m.StopMember(ctx, id, false)
}

// StopMember ends a team member while leaving its saved session resumable.
func (m *Manager) StopMember(ctx context.Context, id string, force bool) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, http.MethodPost, "stop", StopRequest{Reason: StopIdle, Force: force})
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	if force {
		s.endAllowanceWait("cancelled")
	}
	return s.stopFor(StopIdle, force)
}

// stopBy is the stop route: the person's stop, or Paddock's idle stop.
func (m *Manager) stopBy(ctx context.Context, id string, req StopRequest) error {
	if req.Reason == StopIdle {
		return m.StopMember(ctx, id, req.Force)
	}
	return m.Stop(ctx, id)
}

// stopFor claims the session under the same lock that starts turns.
func (s *Session) stopFor(reason string, force bool) error {
	s.mu.Lock()
	termsLocked := false
	idle := s.meta.Status == StatusIdle && !s.running && !s.compacting && len(s.queue) == 0 && !s.tasksRunningLocked()
	if !force && idle {
		// Hold terminal registration steady until the idle stop is claimed.
		s.m.mu.Lock()
		for key, term := range s.m.terms {
			if strings.HasPrefix(key, s.meta.ID+"/") && term.Running() {
				idle = false
				break
			}
		}
		termsLocked = true
	}
	if s.stopped || s.memberStop != nil || final(s.meta.Status) || (!force && !idle) {
		if termsLocked {
			s.m.mu.Unlock()
		}
		s.mu.Unlock()
		return errors.New("the session is not idle (use force to stop a running member)")
	}
	s.meta.StopReason = reason
	done := make(chan struct{})
	s.memberStop = done
	if termsLocked {
		s.m.mu.Unlock()
	}
	s.mu.Unlock()
	s.stop()
	close(done)
	return nil
}
