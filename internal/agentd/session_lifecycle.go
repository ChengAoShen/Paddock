package agentd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"paddock/internal/worktree"
)

// Resume restarts the agent of a session that is not running, reloading
// its conversation when the agent supports session/load.
func (m *Manager) Resume(ctx context.Context, id string) (Meta, error) {
	if err := m.refusedClosed(id); err != nil {
		return Meta{}, err
	}
	if r := m.remote(id); r != nil {
		return r.Resume(ctx, id)
	}
	if t := m.term(id, TermAgent); t != nil && t.Running() {
		t.Kill() // leave terminal mode first: one program has the conversation at a time
	}
	if s := m.get(id); s != nil {
		s.mu.Lock()
		stopping := s.memberStop
		s.mu.Unlock()
		if stopping == nil {
			return s.Meta(), nil
		}
		select {
		case <-stopping:
		case <-ctx.Done():
			return Meta{}, ctx.Err()
		}
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return Meta{}, fmt.Errorf("no session %s", id)
	}
	if err := CheckSessionDir(meta); err != nil {
		return Meta{}, err
	}
	poolNow(&meta) // a direct Claude Code or Codex session of 0.0.22: on through the pool
	a, ok := m.reg.Get(meta.Agent)
	if !ok {
		return Meta{}, fmt.Errorf("unknown agent %q", meta.Agent)
	}
	if err := m.unwired(a, meta.Gateway && meta.Only == ""); err != nil {
		return Meta{}, err // unwired since it started
	}
	meta.Status, meta.Error, meta.Updated, meta.View, meta.StopReason = StatusStarting, "", time.Now().UTC(), "", ""
	meta.Outage = nil // resumed: it goes on
	s, err := newSession(m, a, meta)
	if err != nil {
		return Meta{}, err
	}
	m.mu.Lock()
	if m.live[id] != nil {
		m.mu.Unlock()
		return m.live[id].Meta(), nil
	}
	m.keptMu.Lock()
	s.takeKept() // kept.go
	kept := len(s.queue) > 0
	_ = m.store.setKept(id, nil)
	m.keptMu.Unlock()
	m.live[id] = s
	m.mu.Unlock()
	_ = m.store.Save(meta)
	s.publish(EventSession, meta)
	if kept {
		s.mu.Lock()
		s.publishQueueLocked()
		s.mu.Unlock()
	}
	s.checkSignIn() // before anything is sent
	m.goStart(s, true)
	if w := meta.Allowance; w != nil {
		// It waited for allowance when it stopped (the Hub restarted): the
		// wait goes on, or ends now when its time has come.
		s.waitForAllowance(w)
	}
	return meta, nil
}

func (m *Manager) get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live[id]
}

func (m *Manager) forget(s *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.live[s.meta.ID] == s {
		delete(m.live, s.meta.ID)
	}
}

func (m *Manager) mustLive(id string) (*Session, error) {
	if s := m.get(id); s != nil {
		return s, nil
	}
	if _, err := m.store.Load(id); err != nil {
		return nil, fmt.Errorf("no session %s", id)
	}
	if m.agentTermRunning(id) {
		return nil, fmt.Errorf("session %s is in terminal mode; switch it back to conversation mode first", id)
	}
	return nil, fmt.Errorf("session %s is not running; resume it first", id)
}

// Sessions lists all sessions, newest first. Sessions recorded as live
// but not running in this process show as exited.
func (m *Manager) Sessions() ([]Meta, error) {
	all, err := m.store.Index()
	if err != nil {
		return nil, err
	}
	r := m.router()
	list := all[:0]
	for _, meta := range all {
		if r != nil && r.Owns(meta.ID) {
			continue // the router's copy is current
		}
		if s := m.get(meta.ID); s != nil {
			meta = s.Meta()
		} else if isLive(meta.Status) {
			meta.Status = StatusExited
			if meta.Outage == nil || meta.Outage.Running {
				meta.Outage = lostOutage(meta)
			}
		}
		poolNow(&meta) // shown as it goes on when resumed (not saved here)
		list = append(list, m.withSignInNow(m.termStatus(meta)))
	}
	if r != nil {
		list = append(list, r.Sessions()...)
		sortMetas(list)
	}
	return list, nil
}

func isLive(status string) bool {
	switch status {
	case StatusStarting, StatusIdle, StatusRunning, StatusWaiting:
		return true
	}
	return false
}

// Session describes one session.
func (m *Manager) Session(id string) (Meta, error) {
	if r := m.remote(id); r != nil {
		return r.Session(id)
	}
	if s := m.get(id); s != nil {
		return m.withSignInNow(s.Meta()), nil
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return meta, fmt.Errorf("no session %s", id)
	}
	if isLive(meta.Status) {
		meta.Status = StatusExited
		if meta.Outage == nil || meta.Outage.Running {
			meta.Outage = lostOutage(meta)
		}
	}
	poolNow(&meta)
	return m.withSignInNow(m.termStatus(meta)), nil
}

// Stop ends the session's agent process. The log stays; Resume restarts it.
func (m *Manager) Stop(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.Stop(ctx, id)
	}
	if m.dropKeptWait(id) {
		return nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	s.endAllowanceWait("cancelled") // stopped by the person: the wait ends too
	s.stop()
	return nil
}

// goStart starts a session's agent in the background.
func (m *Manager) goStart(s *Session, resume bool) {
	m.starting.Add(1)
	go func() {
		defer m.starting.Done()
		s.start(resume)
	}()
}

// Close stops every live session (marking them stopped) and kills the
// terminals.
func (m *Manager) Close() {
	m.closeTerms()
	m.mu.Lock()
	for _, t := range m.waitTimers {
		t.Stop()
	}
	m.waitTimers = nil
	m.mu.Unlock()
	m.mu.Lock()
	var all []*Session
	for _, s := range m.live {
		all = append(all, s)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Add(1)
		go func() { defer wg.Done(); s.stop() }()
	}
	wg.Wait()
	// A session stopped while starting returns as soon as its agent is
	// gone; wait so nothing is written after Close.
	m.starting.Wait()
	m.saveMu.Lock()
	m.closed = true
	m.saveMu.Unlock()
}

// CheckSessionDir verifies the local working directory before starting an
// agent. A session's own worktree that was removed (housekeeping, or by
// hand) is made again at the same path (worktree.Recreate); only when that
// is impossible does it fail.
func CheckSessionDir(meta Meta) error {
	if meta.Dir == "" {
		return nil
	}
	info, err := os.Stat(meta.Dir)
	if errors.Is(err, os.ErrNotExist) && meta.Worktree != "" {
		_, rerr := os.Stat(meta.Worktree)
		if errors.Is(rerr, os.ErrNotExist) && meta.Node == "" {
			// Only on this machine: another node's folders are not here.
			_, rerr = worktree.Recreate(meta.Repo, meta.Worktree, meta.Branch, meta.ID, meta.RepoBranch)
		}
		if rerr == nil {
			info, err = os.Stat(meta.Dir)
			if errors.Is(err, os.ErrNotExist) && meta.Dir != meta.Worktree {
				// A folder inside the worktree that the branch never had.
				if err = os.MkdirAll(meta.Dir, 0o755); err == nil {
					info, err = os.Stat(meta.Dir)
				}
			}
		}
		if err != nil {
			if rerr == nil {
				rerr = err
			}
			return fmt.Errorf("its worktree was removed after its branch was merged and could not be made again (%v); start a new teammate (%s)", rerr, meta.Dir)
		}
	}
	if err != nil {
		return fmt.Errorf("session working directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("session working directory %q is not a directory", meta.Dir)
	}
	return nil
}
