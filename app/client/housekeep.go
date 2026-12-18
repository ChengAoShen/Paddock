package client

import (
	"context"
	"net/http"
	"time"
)

// The Hub's housekeeping (internal/checkout housekeep.go, internal/team automerge.go): what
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
	Database      int64 `json:"database"`
	Accounts      int64 `json:"accounts"`
	Browser       int64 `json:"browser"`
	// The Hub's limits on its logs and attachments (0: none).
	LogKeepDays      int `json:"log_keep_days"`
	LogMaxMB         int `json:"log_max_mb"`
	AttachmentsMaxMB int `json:"attachments_max_mb"`
}

// StorageLimits are the limits Settings changes; a nil one is left as it was.
type StorageLimits struct {
	LogKeepDays      *int `json:"log_keep_days,omitempty"`
	LogMaxMB         *int `json:"log_max_mb,omitempty"`
	AttachmentsMaxMB *int `json:"attachments_max_mb,omitempty"`
}

// CleanupResult is what "Clean up now" removed (the Hub's
// HousekeepResult, internal/checkout housekeep.go).
type CleanupResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
	Orphans   []string         `json:"orphans,omitempty"`
	TempFiles int              `json:"temp_files"`
	TempBytes int64            `json:"temp_bytes"`
	// Caches: what the limits on logs and attachments took, and the
	// database's freed pages (all counted in Bytes).
	Caches struct {
		Conversations int   `json:"conversations,omitempty"`
		Attachments   int   `json:"attachments,omitempty"`
		Bytes         int64 `json:"bytes,omitempty"`
	} `json:"caches"`
	// Homes.Freed: the accounts' sign-in homes tidied; Browser: the
	// browser's caches emptied.
	Homes struct {
		Freed int64 `json:"freed,omitempty"`
	} `json:"homes"`
	Browser int64 `json:"browser,omitempty"`
}

// Freed is the bytes the cleanup gave back (worktrees not counted: the
// Hub does not weigh them as it removes them).
func (r CleanupResult) Freed() int64 {
	return r.TempBytes + r.Caches.Bytes + r.Homes.Freed + r.Browser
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

func (a *Agentd) SetStorageLimits(ctx context.Context, l StorageLimits) error {
	return a.do(ctx, http.MethodPut, "/v1/reclaim", l, nil)
}

func (l *Live) SetStorageLimits(ctx context.Context, lim StorageLimits) error {
	return oldHub(l.agentd.SetStorageLimits(ctx, lim))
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
