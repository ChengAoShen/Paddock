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
// project, task and agent with its state from internal/agents. The App
// reads states and counts from it, so the sidebar, board, Overview and
// tray agree (docs/DESIGN-代码结构.md, B3).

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
}

// errNoSnapshot: the Hub is older than /v1/snapshot (it answers 404).
var errNoSnapshot = errors.New("agentd: no /v1/snapshot")

// snapRetry is how long a Hub that said it has no snapshot is not asked
// again (it may be updated meanwhile).
const snapRetry = 10 * time.Minute

// snapMaxAge is how long a snapshot is kept through reads that fail:
// past it the workspace derives states itself rather than showing ones
// that may be long out of date.
var snapMaxAge = time.Minute

// readSnapshot is the Hub's snapshot for this workspace read, within the
// workspace poll (no loop of its own). nil from a Hub without one (404):
// the workspace then derives states itself, with the same internal/agents
// functions. A read that fails otherwise (a timeout, a 500) keeps the last
// snapshot, so states do not flip between the two ways from poll to poll,
// for snapMaxAge after it was read.
func (l *Live) readSnapshot(ctx context.Context) *Snapshot {
	l.snapMu.Lock()
	if !l.noSnapAt.IsZero() && time.Since(l.noSnapAt) < snapRetry {
		l.snapMu.Unlock()
		return nil
	}
	// Reused without a fetch while nothing happened since it was read
	// (snapFresh, cleared by invalidateSnapshot) and it is under snapMaxAge.
	if l.snap != nil && l.snapFresh && time.Since(l.snapAt) < snapMaxAge {
		s := l.snap
		l.snapMu.Unlock()
		return s
	}
	gen := l.snapGen
	l.snapMu.Unlock()
	s, err := l.agentd.Snapshot(ctx)
	l.snapMu.Lock()
	defer l.snapMu.Unlock()
	switch {
	case errors.Is(err, errNoSnapshot):
		l.snap, l.snapFresh, l.noSnapAt = nil, false, time.Now()
	case err == nil:
		// A fetch that began before an invalidation is shown but not
		// kept as current: the next read fetches again.
		l.snap, l.snapAt, l.noSnapAt = s, time.Now(), time.Time{}
		l.snapFresh = gen == l.snapGen
	case l.snap != nil && time.Since(l.snapAt) > snapMaxAge:
		l.snap, l.snapFresh = nil, false
	}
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
	if res.StatusCode == http.StatusNotFound {
		return nil, errNoSnapshot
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
