package settings_test

import (
	"context"
	"testing"

	"paddock/app/client"
)

// The worktree folders' card: the master switch and each rule (only the
// teammate-merged one on by default), what would go and what is kept with
// why, and the history; a rule changed reaches the Hub.
func TestWorktreeFoldersCard(t *testing.T) {
	a, tt := settingsAt(t, "/settings?section=agents", "en", 1440, 4000)
	for _, s := range []string{"Worktree folders", "Clean up worktree folders automatically",
		"A teammate finished and its branch merged cleanly", "All its commits are merged", "Unchanged for a day", "Inactive for 30 days",
		"Would go: A teammate finished and its branch merged cleanly", "Ignored files only it has: .env", "Removed 1, kept 0"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Remove merged worktrees after 7 days asleep") {
		t.Error("the old timer switch is still there")
	}
	w := a.Backend().Source().(client.WorktreeAPI)
	ctx := context.Background()
	pv, _ := w.WorktreePreview(ctx)
	if !pv.Cleanup[client.CleanupMemberMerged] || pv.Cleanup[client.CleanupMerged] || pv.Cleanup[client.CleanupInactive] {
		t.Fatalf("defaults %+v", pv.Cleanup)
	}
	if err := w.SetCleanupCondition(ctx, client.CleanupInactive, true); err != nil {
		t.Fatal(err)
	}
	defer w.SetCleanupCondition(ctx, client.CleanupInactive, false)
	if pv, _ := w.WorktreePreview(ctx); !pv.Cleanup[client.CleanupInactive] {
		t.Error("the rule did not change")
	}
}

// In Chinese.
func TestWorktreeFoldersCardZh(t *testing.T) {
	_, tt := settingsAt(t, "/settings?section=agents", "zh", 1440, 4000)
	for _, s := range []string{"工作目录", "自动清理工作目录", "队友汇报完成，且分支已干净合并", "30 天没有活动"} {
		if !tt.HasText(s) {
			t.Errorf("no %q", s)
		}
	}
}
