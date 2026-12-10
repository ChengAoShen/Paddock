package client

import (
	"context"
	"net/http"
	"time"
)

// The Hub's housekeeping (internal/team housekeep.go, automerge.go): what
// its things hold on disk, cleaning up at once, and what auto-merge did
// with a member's branch.

// MemberMerge is what auto-merge did with a member's branch.
type MemberMerge struct {
	State      string    `json:"state"` // MergeMerged, MergeWaiting
	Branch     string    `json:"branch"`
	IntoBranch string    `json:"into_branch"`
	Conflicts  []string  `json:"conflicts,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Time       time.Time `json:"time,omitzero"`
}

const (
	MergeMerged  = "merged"
	MergeWaiting = "waiting"
)

// Storage is the disk Paddock's things use, in bytes.
type Storage struct {
	Worktrees     int64 `json:"worktrees"`
	WorktreeCount int   `json:"worktree_count"`
	Sessions      int64 `json:"sessions"`
	Deliverables  int64 `json:"deliverables"`
	Temp          int64 `json:"temp"`
}

// CleanupResult is what "Clean up now" removed.
type CleanupResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
	TempFiles int              `json:"temp_files"`
	TempBytes int64            `json:"temp_bytes"`
}

// Housekeeper is a source whose Hub tidies its disk.
type Housekeeper interface {
	Storage(ctx context.Context) (Storage, error)
	CleanUp(ctx context.Context) (CleanupResult, error)
}

func (a *Agentd) Storage(ctx context.Context) (Storage, error) {
	var s Storage
	err := a.do(ctx, http.MethodGet, "/v1/housekeeping/storage", nil, &s)
	return s, err
}

func (a *Agentd) CleanUp(ctx context.Context) (CleanupResult, error) {
	var r CleanupResult
	err := a.do(ctx, http.MethodPost, "/v1/housekeeping/clean", struct{}{}, &r)
	return r, err
}

func (l *Live) Storage(ctx context.Context) (Storage, error) {
	s, err := l.agentd.Storage(ctx)
	return s, oldHub(err)
}

func (l *Live) CleanUp(ctx context.Context) (CleanupResult, error) {
	r, err := l.agentd.CleanUp(ctx)
	err = oldHub(err)
	if err == nil && len(r.Worktrees) > 0 {
		l.notify(Change{Kind: "workspace"})
	}
	return r, err
}

// The sample's storage: made-up sizes; cleaning removes nothing.
func (m *Mock) Storage(ctx context.Context) (Storage, error) {
	return Storage{Worktrees: 820 << 20, WorktreeCount: 4, Sessions: 96 << 20, Deliverables: 14 << 20, Temp: 3 << 20}, nil
}

func (m *Mock) CleanUp(ctx context.Context) (CleanupResult, error) {
	return CleanupResult{Worktrees: []MemberWorktree{}}, nil
}
