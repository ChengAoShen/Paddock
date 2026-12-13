package client

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// A conversation's worktree and the Hub's auto-clean rules
// (internal/team wtlife.go, docs/WORKTREES.md).

// The auto-clean rules, in the order the Hub tries them.
const (
	RuleMemberMerged = "member_merged" // on by default
	RuleMerged       = "merged"
	RuleUnchanged    = "unchanged_1d"
	RuleInactive     = "inactive_30d"
)

// WorktreeRuleNames are the rules in order.
var WorktreeRuleNames = []string{RuleMemberMerged, RuleMerged, RuleUnchanged, RuleInactive}

// WorktreeBlocker is why a worktree is kept.
type WorktreeBlocker struct {
	Code   string   `json:"code"`
	Detail string   `json:"detail,omitempty"`
	Files  []string `json:"files,omitempty"`
}

// WorktreeCheck is one worktree as the rules see it.
type WorktreeCheck struct {
	Session    string            `json:"session,omitempty"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"` // paddock | claude
	Path       string            `json:"path"`
	Branch     string            `json:"branch,omitempty"`
	LastActive time.Time         `json:"last_active,omitzero"`
	Matches    []string          `json:"matches,omitempty"`
	Rule       string            `json:"rule,omitempty"`
	Blockers   []WorktreeBlocker `json:"blockers,omitempty"`
	Removed    bool              `json:"removed,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// Removable: a rule that is on takes it and nothing keeps it.
func (c WorktreeCheck) Removable() bool { return c.Rule != "" && len(c.Blockers) == 0 }

// WorktreePreview is what the rules would do now.
type WorktreePreview struct {
	AutoClean bool            `json:"auto_clean"`
	Rules     map[string]bool `json:"rules"`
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

// WorktreeAPI is a source whose Hub has the worktree rules.
type WorktreeAPI interface {
	WorktreePreview(ctx context.Context) (WorktreePreview, error)
	WorktreeHistory(ctx context.Context) ([]WorktreeRun, error)
	SetWorktreeRule(ctx context.Context, rule string, on bool) error
	SessionWorktree(ctx context.Context, id string) (WorktreeState, error)
	// ArchiveWorktree and DeleteWorktree refuse what would lose work
	// unless confirm.
	ArchiveWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error)
	DeleteWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error)
	PinWorktree(ctx context.Context, id string, on bool) (WorktreeState, error)
}

var (
	_ WorktreeAPI = (*Live)(nil)
	_ WorktreeAPI = (*Mock)(nil)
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

func (a *Agentd) SetWorktreeRule(ctx context.Context, rule string, on bool) error {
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

func (l *Live) SetWorktreeRule(ctx context.Context, rule string, on bool) error {
	return oldHub(l.agentd.SetWorktreeRule(ctx, rule, on))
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

// The sample keeps its rules and pins in memory; its worktrees are made up.
var mockWorktrees = struct {
	sync.Mutex
	rules  map[string]bool
	pinned map[string]bool
	gone   map[string]bool
}{rules: map[string]bool{RuleMemberMerged: true}, pinned: map[string]bool{}, gone: map[string]bool{}}

func (m *Mock) WorktreePreview(ctx context.Context) (WorktreePreview, error) {
	m.mu.Lock()
	clean := m.autoClean == nil || *m.autoClean
	m.mu.Unlock()
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	rules := map[string]bool{}
	for _, r := range WorktreeRuleNames {
		rules[r] = mockWorktrees.rules[r]
	}
	return WorktreePreview{AutoClean: clean, Rules: rules, Worktrees: []WorktreeCheck{
		{Name: "Worker 2", Kind: "paddock", Path: "~/app/.paddock/worktrees/w2", Branch: "paddock/w2", Matches: []string{RuleMemberMerged, RuleMerged}, Rule: RuleMemberMerged},
		{Name: "Worker 3", Kind: "paddock", Path: "~/app/.paddock/worktrees/w3", Branch: "paddock/w3", Matches: []string{RuleMerged},
			Blockers: []WorktreeBlocker{{Code: "ignored_files", Detail: "1 git-ignored files only it has", Files: []string{".env"}}}},
	}}, nil
}

func (m *Mock) WorktreeHistory(ctx context.Context) ([]WorktreeRun, error) {
	return []WorktreeRun{{Time: time.Now().Add(-2 * time.Hour), Trigger: "auto",
		Removed: []WorktreeCheck{{Name: "Worker 1", Kind: "paddock", Path: "~/app/.paddock/worktrees/w1", Branch: "paddock/w1", Rule: RuleMemberMerged, Removed: true}},
		Blocked: []WorktreeCheck{}}}, nil
}

func (m *Mock) SetWorktreeRule(ctx context.Context, rule string, on bool) error {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.rules[rule] = on
	return nil
}

func (m *Mock) mockWorktree(id string) WorktreeState {
	return WorktreeState{Session: id, Path: "~/app/.paddock/worktrees/" + id, Branch: "paddock/" + id,
		Exists: !mockWorktrees.gone[id], BranchExists: true, Pinned: mockWorktrees.pinned[id]}
}

func (m *Mock) SessionWorktree(ctx context.Context, id string) (WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	return m.mockWorktree(id), nil
}

func (m *Mock) ArchiveWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.gone[id] = true
	return m.mockWorktree(id), nil
}

func (m *Mock) DeleteWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.gone[id] = true
	st := m.mockWorktree(id)
	st.BranchExists = false
	return st, nil
}

func (m *Mock) PinWorktree(ctx context.Context, id string, on bool) (WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.pinned[id] = on
	return m.mockWorktree(id), nil
}
