package nui_test

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
)

// cleanSample is the sample with a team's member worktrees: one clean
// and merged, one with uncommitted changes, one with commits not merged,
// one still working.
type cleanSample struct {
	*client.Mock
	removed [][]string
}

func (s *cleanSample) CleanWorktrees(ctx context.Context, task string, dry bool, remove []string) ([]client.MemberWorktree, error) {
	ws := []client.MemberWorktree{
		{Session: "a-backend", Name: "Backend", Branch: "paddock/3f9a1c2b7d4e", Path: "~/code/web/.paddock/worktrees/3f9a1c2b7d4e", Safe: true},
		{Session: "a-frontend", Name: "Frontend", Branch: "paddock/8b2e5d0a9c17", Path: "~/code/web/.paddock/worktrees/8b2e5d0a9c17", Changes: 2},
		{Session: "a-review", Name: "Security review", Branch: "paddock/c41d7e9f2a06", Path: "~/code/web/.paddock/worktrees/c41d7e9f2a06", Unmerged: 3},
		{Session: "a-docs2", Name: "Docs", Branch: "paddock/e7a03b5c8d21", Path: "~/code/web/.paddock/worktrees/e7a03b5c8d21", Blocked: "running"},
	}
	if !dry {
		s.removed = append(s.removed, remove)
		for i := range ws {
			ws[i].Removed = slices.Contains(remove, ws[i].Session)
		}
	}
	return ws, nil
}

func cleanApp(t *testing.T, w int) (*cleanSample, *nui.App, *ui.Tester) {
	t.Helper()
	src := &cleanSample{Mock: client.NewMock(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/session/a-lead", Sync: true})
	tt := ui.NewTester(a.View, w, 900)
	t.Cleanup(func() { a.Close(); b.Close() })
	for range 3 {
		tt.Frame()
	}
	a.OpenCleanWorktrees("t-passkey", "Passkey sign-in")
	tt.Frame()
	tt.Frame()
	return src, a, tt
}

// The dialog lists each copy with why; only the clean, merged one is
// ticked, and removing sends only what is ticked. Ticking the dirty one
// says what will be lost and sends it too.
func TestCleanWorktreesDialog(t *testing.T) {
	src, _, tt := cleanApp(t, 1200)
	for _, s := range []string{"Clean up finished members' copies", "Clean and merged", "Has uncommitted changes", "3 commits not merged", "Still working", "Remove 1 copy"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Remove the copy of Frontend"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("The uncommitted changes will be lost.") || !tt.HasText("Remove 2 copies") {
		t.Fatalf("after ticking Frontend: %q", tt.Texts())
	}
	if err := tt.Click("Remove 2 copies"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(src.removed) != 1 || !slices.Equal(src.removed[0], []string{"a-backend", "a-frontend"}) {
		t.Fatalf("removed %v", src.removed)
	}
	if tt.HasText("Has uncommitted changes") {
		t.Fatal("the dialog stayed open")
	}
}

// Pictures of the clean dialog in Chinese, wide and narrow:
// NUI_SHOTS=dir go test ./nui -run TestCleanWorktreesShots.
func TestCleanWorktreesShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	client.Language, client.EnglishRoles = "zh", false
	nui.SetLang("zh")
	defer func() {
		nui.SetLang("en")
		client.Language, client.EnglishRoles = "en", true
	}()
	for _, w := range []int{1440, 1000, 520} {
		_, a, tt := cleanApp(t, w)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt.Frame()
		if err := tt.Click("删除 审查 的副本"); err != nil {
			_ = tt.Click("删除 Security review 的副本")
		}
		tt.Frame()
		tt.SetScale(2)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "clean-dialog-zh-"+strconv.Itoa(w)+".png"))
		if err == nil {
			png.Encode(f, tt.Image())
			f.Close()
		}
	}
}
