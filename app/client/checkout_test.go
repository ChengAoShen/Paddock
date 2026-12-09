package client

import (
	"path/filepath"
	"testing"
)

// A session working in another session's worktree (a review workflow's
// reviewer, which has no repo of its own) is in that repo's project, not
// in a project named after the worktree's id.
func TestCheckoutOf(t *testing.T) {
	repo := filepath.FromSlash("/w/proj")
	for dir, want := range map[string]string{
		filepath.FromSlash("/w/proj/.paddock/worktrees/8d7705384ac0"): repo,
		filepath.FromSlash("/w/proj/.paddock/worktrees/8d77/sub"):     repo,
		repo: repo,
		"":   "",
	} {
		if got := checkoutOf(dir); got != want {
			t.Errorf("checkoutOf(%q) = %q, want %q", dir, got, want)
		}
	}
}
