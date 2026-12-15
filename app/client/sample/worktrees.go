package sample

import (
	"context"
	"sync"
	"time"

	"paddock/app/client"
)

// The sample keeps its rules and pins in memory; its worktrees are made up.
var mockWorktrees = struct {
	sync.Mutex
	rules  map[string]bool
	pinned map[string]bool
	gone   map[string]bool
}{rules: map[string]bool{client.CleanupMemberMerged: true}, pinned: map[string]bool{}, gone: map[string]bool{}}

func (m *Mock) WorktreePreview(ctx context.Context) (client.WorktreePreview, error) {
	m.mu.Lock()
	clean := m.autoClean == nil || *m.autoClean
	m.mu.Unlock()
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	rules := map[string]bool{}
	for _, r := range client.CleanupOrder {
		rules[r] = mockWorktrees.rules[r]
	}
	return client.WorktreePreview{AutoClean: clean, Cleanup: rules, Worktrees: []client.WorktreeCheck{
		{Name: "Worker 2", Kind: "paddock", Path: "~/app/.paddock/worktrees/w2", Branch: "paddock/w2", Matches: []string{client.CleanupMemberMerged, client.CleanupMerged}, Condition: client.CleanupMemberMerged},
		{Name: "Worker 3", Kind: "paddock", Path: "~/app/.paddock/worktrees/w3", Branch: "paddock/w3", Matches: []string{client.CleanupMerged},
			Blockers: []client.WorktreeBlocker{{Code: "ignored_files", Detail: "1 git-ignored files only it has", Files: []string{".env"}}}},
	}}, nil
}

func (m *Mock) WorktreeHistory(ctx context.Context) ([]client.WorktreeRun, error) {
	return []client.WorktreeRun{{Time: time.Now().Add(-2 * time.Hour), Trigger: "auto",
		Removed: []client.WorktreeCheck{{Name: "Worker 1", Kind: "paddock", Path: "~/app/.paddock/worktrees/w1", Branch: "paddock/w1", Condition: client.CleanupMemberMerged, Removed: true}},
		Blocked: []client.WorktreeCheck{}}}, nil
}

func (m *Mock) SetCleanupCondition(ctx context.Context, rule string, on bool) error {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.rules[rule] = on
	return nil
}

func (m *Mock) mockWorktree(id string) client.WorktreeState {
	return client.WorktreeState{Session: id, Path: "~/app/.paddock/worktrees/" + id, Branch: "paddock/" + id,
		Exists: !mockWorktrees.gone[id], BranchExists: true, Pinned: mockWorktrees.pinned[id]}
}

func (m *Mock) SessionWorktree(ctx context.Context, id string) (client.WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	return m.mockWorktree(id), nil
}

func (m *Mock) ArchiveWorktree(ctx context.Context, id string, confirm bool) (client.WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.gone[id] = true
	return m.mockWorktree(id), nil
}

func (m *Mock) DeleteWorktree(ctx context.Context, id string, confirm bool) (client.WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.gone[id] = true
	st := m.mockWorktree(id)
	st.BranchExists = false
	return st, nil
}

func (m *Mock) PinWorktree(ctx context.Context, id string, on bool) (client.WorktreeState, error) {
	mockWorktrees.Lock()
	defer mockWorktrees.Unlock()
	mockWorktrees.pinned[id] = on
	return m.mockWorktree(id), nil
}
