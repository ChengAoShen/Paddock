package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"paddock/internal/agents"
)

// The Hub's snapshot (GET /v1/snapshot, internal/team/snapshot.go): every
// project, task and agent with its state from internal/agents, and the
// Needs-You queue. The App reads states, counts and the queue from it, so
// the sidebar, board, Overview and tray agree (docs/DESIGN-代码结构.md,
// B3), and works none of them out itself (a Hub before it: oldhub.go).

// Counts are the members' states and the items waiting, as the sidebar,
// tray and Overview show them (agents.Count). Re-exported: pages may not
// import internal packages.
type Counts = agents.Counts

// State is an agent's or a task's state as the person sees it.
type State = agents.State

// The states (agents.State).
const (
	StStarting = agents.Starting
	StRunning  = agents.Running
	StNeedsYou = agents.NeedsYou
	StIdle     = agents.Idle
	StDone     = agents.Done
	StError    = agents.Error
	StStopped  = agents.Stopped
)

// Snapshot is GET /v1/snapshot's answer. The Hub encodes agents' structs,
// which carry no json tags: the keys are their Go field names
// (TestSnapshotWire).
type Snapshot struct {
	Version  int              `json:"version"`
	Built    time.Time        `json:"built"`
	Projects []agents.Project `json:"projects"`
	Tasks    []agents.Task    `json:"tasks"`
	Agents   []agents.Agent   `json:"agents"`
	// Attention is the Hub's Needs-You queue and NeedsYou its one number
	// (version 2, 0.0.22; an older snapshot has neither: oldhub.go).
	Attention []AttentionItem `json:"attention"`
	NeedsYou  int             `json:"needs_you"`
}

// hasAttention: the snapshot carries the Needs-You queue (version 2).
func (s *Snapshot) hasAttention() bool { return s != nil && s.Version >= 2 }

// snapMaxAge is how long a snapshot is reused without a fetch while
// nothing happened since it was read.
var snapMaxAge = time.Minute

// readSnapshot is the Hub's snapshot for this workspace read, within the
// workspace poll (no loop of its own). old: the Hub has none (it answered
// 404: older than 0.0.20), and the workspace derives states the old way
// (oldhub.go). A read that fails otherwise (a timeout, a 500) keeps the
// last snapshot, so states do not flip from poll to poll.
func (l *Live) readSnapshot(ctx context.Context) (snap *Snapshot, old bool) {
	l.snapMu.Lock()
	if !l.noSnapAt.IsZero() && time.Since(l.noSnapAt) < snapRetry {
		l.snapMu.Unlock()
		return nil, true
	}
	// Reused without a fetch while nothing happened since it was read
	// (snapFresh, cleared by invalidateSnapshot), this device wrote nothing
	// to the Hub since (a rename showed up to snapMaxAge late), and it is
	// under snapMaxAge.
	writes := l.writes.Load()
	if l.snap != nil && l.snapFresh && l.snapWrites == writes && time.Since(l.snapAt) < snapMaxAge {
		s := l.snap
		l.snapMu.Unlock()
		return s, false
	}
	gen := l.snapGen
	l.snapMu.Unlock()
	s, err := l.agentd.Snapshot(ctx)
	l.snapMu.Lock()
	defer l.snapMu.Unlock()
	switch {
	case errors.Is(err, errNoSnapshot):
		l.snap, l.snapFresh, l.noSnapAt = nil, false, time.Now()
		return nil, true
	case err == nil:
		// A fetch that began before an invalidation is shown but not
		// kept as current: the next read fetches again.
		l.snap, l.snapAt, l.noSnapAt = s, time.Now(), time.Time{}
		l.snapFresh = gen == l.snapGen
		l.snapWrites = writes
	}
	return l.snap, false
}

// lastSnapshot is the snapshot the last read got (nil: none yet, or the
// Hub has none).
func (l *Live) lastSnapshot() *Snapshot {
	l.snapMu.Lock()
	defer l.snapMu.Unlock()
	return l.snap
}

// invalidateSnapshot says something changed (a session's status, an
// approval, a turn's end, a local action): the next read fetches. The
// generation keeps a fetch already in flight from revalidating the cache.
func (l *Live) invalidateSnapshot() {
	l.snapMu.Lock()
	l.snapGen++
	l.snapFresh = false
	l.snapMu.Unlock()
}

// Snapshot reads the Hub's snapshot; errNoSnapshot from a Hub without one.
func (a *Agentd) Snapshot(ctx context.Context) (*Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url("/v1/snapshot"), nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if missingRoute(res.StatusCode) {
		return nil, errNoSnapshot // oldhub.go
	}
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("agentd: GET /v1/snapshot: %s", res.Status)
	}
	var s Snapshot
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&s); err != nil {
		return nil, err
	}
	return &s, nil
}
