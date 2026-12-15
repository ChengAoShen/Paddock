package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// A conversation's worktree and the Hub's cleanup conditions
// (internal/checkout wtlife.go, docs/WORKTREES.md).

// The cleanup conditions, in the order the Hub tries them.
const (
	CleanupMemberMerged = "member_merged" // on by default
	CleanupMerged       = "merged"
	CleanupUnchanged    = "unchanged_1d"
	CleanupInactive     = "inactive_30d"
)

// CleanupOrder are the conditions in order.
var CleanupOrder = []string{CleanupMemberMerged, CleanupMerged, CleanupUnchanged, CleanupInactive}

// WorktreeBlocker is why a worktree is kept.
type WorktreeBlocker struct {
	Code   string   `json:"code"`
	Detail string   `json:"detail,omitempty"`
	Files  []string `json:"files,omitempty"`
}

// WorktreeCheck is one worktree as the conditions see it.
type WorktreeCheck struct {
	Session    string            `json:"session,omitempty"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"` // paddock | claude
	Path       string            `json:"path"`
	Branch     string            `json:"branch,omitempty"`
	LastActive time.Time         `json:"last_active,omitzero"`
	Matches    []string          `json:"matches,omitempty"`
	Condition  string            `json:"rule,omitempty"`
	Blockers   []WorktreeBlocker `json:"blockers,omitempty"`
	Removed    bool              `json:"removed,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// Removable: a condition that is on takes it and nothing keeps it.
func (c WorktreeCheck) Removable() bool { return c.Condition != "" && len(c.Blockers) == 0 }

// WorktreePreview is what the conditions would do now.
type WorktreePreview struct {
	AutoClean bool            `json:"auto_clean"`
	Cleanup   map[string]bool `json:"rules"`
	Worktrees []WorktreeCheck `json:"worktrees"`
}

// WorktreeRun is one auto-clean run.
type WorktreeRun struct {
	Time    time.Time       `json:"time"`
	Trigger string          `json:"trigger"` // auto | manual
	Removed []WorktreeCheck `json:"removed"`
	Blocked []WorktreeCheck `json:"blocked"`
}

// WorktreeState is a conversation's worktree.
type WorktreeState struct {
	Session      string   `json:"session"`
	Path         string   `json:"path"`
	Branch       string   `json:"branch,omitempty"`
	Exists       bool     `json:"exists"`
	BranchExists bool     `json:"branch_exists"`
	Pinned       bool     `json:"pinned"`
	Changes      int      `json:"changes"`
	Unmerged     int      `json:"unmerged"`
	Lost         []string `json:"lost,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// WorktreeAPI is a source whose Hub has the worktree conditions.
type WorktreeAPI interface {
	WorktreePreview(ctx context.Context) (WorktreePreview, error)
	WorktreeHistory(ctx context.Context) ([]WorktreeRun, error)
	SetCleanupCondition(ctx context.Context, rule string, on bool) error
	SessionWorktree(ctx context.Context, id string) (WorktreeState, error)
	// ArchiveWorktree and DeleteWorktree refuse what would lose work
	// unless confirm.
	ArchiveWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error)
	DeleteWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error)
	PinWorktree(ctx context.Context, id string, on bool) (WorktreeState, error)
}

var (
	_ WorktreeAPI = (*Live)(nil)
)

func (a *Agentd) WorktreePreview(ctx context.Context) (WorktreePreview, error) {
	var p WorktreePreview
	err := a.do(ctx, http.MethodGet, "/v1/housekeeping/worktrees/preview", nil, &p)
	return p, err
}

func (a *Agentd) WorktreeHistory(ctx context.Context) ([]WorktreeRun, error) {
	var out struct {
		Runs []WorktreeRun `json:"runs"`
	}
	err := a.do(ctx, http.MethodGet, "/v1/housekeeping/worktrees/history", nil, &out)
	return out.Runs, err
}

func (a *Agentd) SetCleanupCondition(ctx context.Context, rule string, on bool) error {
	return a.do(ctx, http.MethodPut, "/v1/reclaim", map[string]any{"rules": map[string]bool{rule: on}}, nil)
}

func (a *Agentd) worktreeOp(ctx context.Context, method, id, op string, body any) (WorktreeState, error) {
	var st WorktreeState
	path := "/v1/sessions/" + url.PathEscape(id) + "/worktree"
	if op != "" {
		path += "/" + op
	}
	err := a.do(ctx, method, path, body, &st)
	return st, err
}

func (a *Agentd) SessionWorktree(ctx context.Context, id string) (WorktreeState, error) {
	return a.worktreeOp(ctx, http.MethodGet, id, "", nil)
}

func (a *Agentd) ArchiveWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	return a.worktreeOp(ctx, http.MethodPost, id, "archive", map[string]bool{"confirm": confirm})
}

func (a *Agentd) DeleteWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	return a.worktreeOp(ctx, http.MethodPost, id, "delete", map[string]bool{"confirm": confirm})
}

func (a *Agentd) PinWorktree(ctx context.Context, id string, on bool) (WorktreeState, error) {
	return a.worktreeOp(ctx, http.MethodPut, id, "pin", map[string]bool{"pinned": on})
}

func (l *Live) WorktreePreview(ctx context.Context) (WorktreePreview, error) {
	p, err := l.agentd.WorktreePreview(ctx)
	return p, oldHub(err)
}

func (l *Live) WorktreeHistory(ctx context.Context) ([]WorktreeRun, error) {
	r, err := l.agentd.WorktreeHistory(ctx)
	return r, oldHub(err)
}

func (l *Live) SetCleanupCondition(ctx context.Context, rule string, on bool) error {
	return oldHub(l.agentd.SetCleanupCondition(ctx, rule, on))
}

func (l *Live) SessionWorktree(ctx context.Context, id string) (WorktreeState, error) {
	st, err := l.agentd.SessionWorktree(ctx, id)
	return st, oldHub(err)
}

func (l *Live) ArchiveWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	st, err := l.agentd.ArchiveWorktree(ctx, id, confirm)
	if err == nil {
		l.notify(Change{Kind: "session", SessionID: id})
	}
	return st, oldHub(err)
}

func (l *Live) DeleteWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	st, err := l.agentd.DeleteWorktree(ctx, id, confirm)
	if err == nil {
		l.notify(Change{Kind: "session", SessionID: id})
	}
	return st, oldHub(err)
}

func (l *Live) PinWorktree(ctx context.Context, id string, on bool) (WorktreeState, error) {
	st, err := l.agentd.PinWorktree(ctx, id, on)
	return st, oldHub(err)
}
