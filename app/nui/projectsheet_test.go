package nui_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
)

// wtSample is the sample with one project's worktrees: a conversation's
// (archive refused once for uncommitted work) and Claude Code's own. It
// records what the sheet asked.
type wtSample struct {
	*sample.Mock
	calls    []string
	pinned   map[string]bool
	archived bool
	setup    string
	kept     string
}

func (s *wtSample) ProjectWorktrees(ctx context.Context, p string) (client.ProjectWorktrees, error) {
	w := client.ProjectWorktree{Session: "s1", Name: "Fix login", Kind: "paddock", Path: "~/web/.paddock/worktrees/s1",
		Branch: "paddock/fix-login-s1abcd", Base: "main", State: client.WTAsleep, Exists: true, Ahead: 3, Behind: 1, Changes: 2, Pinned: s.pinned["s1"]}
	if s.archived {
		w.State, w.Exists, w.Changes = client.WTArchived, false, 0
	}
	cc := client.ProjectWorktree{Name: "agent-1", Kind: "claude", Path: "~/web/.claude/worktrees/agent-1", Branch: "worktree-agent-1",
		State: client.WTIdle, Exists: true, Pinned: s.pinned["~/web/.claude/worktrees/agent-1"]}
	return client.ProjectWorktrees{Project: p, Worktrees: []client.ProjectWorktree{w, cc}}, nil
}

func (s *wtSample) ArchiveWorktree(ctx context.Context, id string, confirm bool) (client.WorktreeState, error) {
	s.calls = append(s.calls, "archive:"+strconv.FormatBool(confirm))
	if !confirm {
		return client.WorktreeState{}, errors.New("archiving it would lose 2 uncommitted files: confirm to archive anyway")
	}
	s.archived = true
	return client.WorktreeState{Session: id}, nil
}

func (s *wtSample) DeleteWorktree(ctx context.Context, id string, confirm bool) (client.WorktreeState, error) {
	s.calls = append(s.calls, "delete:"+strconv.FormatBool(confirm))
	return client.WorktreeState{Session: id}, nil
}

func (s *wtSample) PinWorktree(ctx context.Context, id string, on bool) (client.WorktreeState, error) {
	s.calls = append(s.calls, "pin:"+id)
	s.pinned[id] = on
	return client.WorktreeState{Session: id, Pinned: on}, nil
}

func (s *wtSample) PinWorktreePath(ctx context.Context, path string, on bool) error {
	s.calls = append(s.calls, "pinpath:"+path)
	s.pinned[path] = on
	return nil
}

func (s *wtSample) ProjectSetup(ctx context.Context, p string) (client.ProjectSetup, error) {
	st := client.ProjectSetup{Command: s.setup}
	if s.setup != "" {
		st.Last = &client.SetupRun{Command: s.setup, OK: false, Error: "exit status 1", Output: "npm ERR! missing script"}
	}
	return st, nil
}

func (s *wtSample) SetProjectSetup(ctx context.Context, p, cmd string) (client.ProjectSetup, error) {
	s.calls = append(s.calls, "setup:"+cmd)
	s.setup = cmd
	return s.ProjectSetup(ctx, p)
}

func (s *wtSample) KeepVersion(ctx context.Context, team, session string) (client.KeepResult, error) {
	s.kept = session
	return s.Mock.KeepVersion(ctx, team, session)
}

func wtApp(t *testing.T, w int) (*wtSample, *nui.App, *ui.Tester) {
	t.Helper()
	src := &wtSample{Mock: sample.New(false), pinned: map[string]bool{}, setup: "npm install"}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	tt := ui.NewTester(a.View, w, 900)
	t.Cleanup(func() { a.Close(); b.Close() })
	for range 3 {
		tt.Frame()
	}
	a.OpenProjectWorktrees(client.Project{ID: "p-web", Name: "web"})
	tt.Frame()
	tt.Frame()
	return src, a, tt
}

// The sheet lists both kinds with their branch, state and figures, the
// setup command and its last run; archive asks before losing work, then
// sends it confirmed; pin goes by session or, for Claude Code's, by path.
func TestProjectWorktreesSheet(t *testing.T) {
	src, _, tt := wtApp(t, 1200)
	for _, s := range []string{"Project worktrees · web", "Fix login", "paddock/fix-login-s1abcd", "Asleep", "↑3 ↓1 · 2 uncommitted",
		"worktree-agent-1", "Claude Code", "Setup command", "Failed", "npm ERR! missing script"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Archive worktree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("This would lose work") {
		t.Fatalf("no question: %q", tt.Texts())
	}
	clickLast(t, tt, "Archive worktree")
	tt.Frame()
	tt.Frame()
	if len(src.calls) != 2 || src.calls[0] != "archive:false" || src.calls[1] != "archive:true" || !tt.HasText("Archived") {
		t.Fatalf("archive: %v %q", src.calls, tt.Texts())
	}
	src.calls = nil
	if err := tt.Click("Pin worktree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Pin worktree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(src.calls) != 2 || src.calls[0] != "pin:s1" || src.calls[1] != "pinpath:~/web/.claude/worktrees/agent-1" {
		t.Fatalf("pins: %v", src.calls)
	}
	src.calls = nil
	if err := tt.Click("Delete worktree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(src.calls) != 1 || src.calls[0] != "delete:false" {
		t.Fatalf("delete: %v", src.calls)
	}
}

// The sheet's switch turns messages between the project's agents and
// other teams off and on again.
func TestProjectSheetOtherTeams(t *testing.T) {
	src, _, tt := wtApp(t, 1200)
	if !tt.HasText("Other teams") {
		t.Fatalf("no section: %q", tt.Texts())
	}
	get := func() bool {
		s, _ := src.ProjectSettings(context.Background(), "p-web")
		return s.AllowOtherTeams
	}
	if !get() {
		t.Fatal("off before the switch was touched")
	}
	label := "Messages between this project's agents and other teams"
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if get() {
		t.Fatal("still on after the switch")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !get() {
		t.Fatal("still off after the second click")
	}
}

// clickLast clicks the topmost element named label (a dialog over the
// sheet names its button as the sheet's row does).
func clickLast(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

// The versions sheet puts the versions side by side; Keep this one keeps
// it and the other is archived.
func TestVersionsSheetKeep(t *testing.T) {
	src, a, tt := wtApp(t, 1200)
	a.OpenVersions("t-dark", "Dark mode")
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Compare versions · Dark mode", "Version 1", "Version 2", "web/theme.css", "Keeping one merges it into paddock/dark-mode-lead01"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Keep this one"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if src.kept != "v1a2b3" || !tt.HasText("Kept Version 1 · 1 archived") || !tt.HasText("Kept") {
		t.Fatalf("keep: %q %q", src.kept, tt.Texts())
	}
}

// Pictures of both sheets in Chinese:
// NUI_SHOTS=dir go test ./nui -run TestProjectSheetShots.
func TestProjectSheetShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	for _, w := range []int{1440, 1000, 393} {
		_, a, tt := wtApp(t, w)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt.Frame()
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "project-worktrees-zh-"+strconv.Itoa(w)+".png"), tt.Image())
		tt.SetScale(1)
		a.OpenVersions("t-dark", "深色模式")
		tt.Frame()
		tt.Frame()
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "versions-zh-"+strconv.Itoa(w)+".png"), tt.Image())
	}
}
