package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// failing is the sample whose Hub answers the rules and the idle stop
// with err.
type failing struct {
	*sample.Mock
	err error
}

func (f failing) ApprovalRules(ctx context.Context) ([]client.ApprovalRule, error) { return nil, f.err }
func (f failing) IdleMinutes(ctx context.Context) (int, error)                     { return 0, f.err }

func failingApp(t *testing.T, err error) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(failing{sample.New(false), err}, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(keepSource{b}, nui.Options{Start: "/settings?section=agents", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 3000)
	tt.Frame()
	tt.Frame()
	return tt
}

// Settings has the Hub's idle stop, as the Hub has it (30 minutes by
// default), and changing it reaches the Hub.
func TestIdleRow(t *testing.T) {
	a, tt := settingsAt(t, "/settings?section=agents", "en", 1440, 3000)
	if !tt.HasText("Sleep an agent after it is idle for") || !tt.HasText("30 min") {
		t.Fatalf("no idle row: %q", tt.Texts())
	}
	is := a.Backend().Source().(client.SettingsAPI)
	if err := is.SetIdleMinutes(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if n, _ := is.IdleMinutes(context.Background()); n != 0 {
		t.Fatalf("idle %d after setting never", n)
	}
}

// An old Hub (404) and an unreachable one are said plainly; the request's
// own words never show. An old Hub shows no idle row at all.
func TestSettingsHubErrorsPlain(t *testing.T) {
	tt := failingApp(t, errors.New("agentd: GET /v1/rules: 404 Not Found"))
	if !tt.HasText("This Hub cannot keep rules yet. “Always allow” is remembered by the agent itself.") {
		t.Errorf("old Hub's rules: %q", tt.Texts())
	}
	if tt.HasText("Sleep an agent after it is idle for") {
		t.Error("an idle row on a Hub that has none")
	}
	tt = failingApp(t, errors.New(`agentd: Get "http://127.0.0.1:3536/v1/rules": dial tcp: connection refused`))
	if !tt.HasText("The rules show once the Hub answers.") || !tt.HasText("Shown once the Hub answers.") {
		t.Errorf("unreachable Hub: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "agentd:") {
			t.Errorf("raw error shown: %q", s)
		}
	}
}

// Settings has the Hub's auto-merge switch and the worktree folders' card
// (both switches on until changed); changing one leaves the other alone.
func TestAutoSwitches(t *testing.T) {
	a, tt := settingsAt(t, "/settings?section=agents", "en", 1440, 3000)
	for _, s := range []string{"Merge members' branches into their lead's when done", "Clean up worktree folders automatically"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	am := a.Backend().Source().(client.SettingsAPI)
	ctx := context.Background()
	if s, _ := am.HubSwitches(ctx); !s.AutoMerge || !s.AutoClean {
		t.Fatalf("not on by default: %+v", s)
	}
	off := false
	if err := am.SetHubSwitches(ctx, &off, nil); err != nil {
		t.Fatal(err)
	}
	if s, _ := am.HubSwitches(ctx); s.AutoMerge || !s.AutoClean {
		t.Fatalf("after merge off: %+v", s)
	}
}

// The switches show in Chinese.
func TestAutoSwitchesZh(t *testing.T) {
	_, tt := settingsAt(t, "/settings?section=agents", "zh", 1440, 3000)
	if !tt.HasText("队友完成后合并到负责人的分支") || !tt.HasText("自动清理工作目录") {
		t.Errorf("no zh switches: %q", tt.Texts())
	}
}
