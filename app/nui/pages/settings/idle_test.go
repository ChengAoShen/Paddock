package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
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
	_, tt := settingsOn(t, failing{sample.New(false), err}, "/settings?section=agents", "en", 1440, 3000)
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
	nuitest.Click(t, tt, "30 min", "Never")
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

// Settings has the Hub's auto-merge switch, on until changed; changing it
// leaves the auto-clean alone.
func TestAutoSwitches(t *testing.T) {
	a, tt := settingsAt(t, "/settings?section=agents", "en", 1440, 3000)
	nuitest.Want(t, tt, "Merge members' branches into their lead's when done")
	nuitest.Gone(t, tt, "Clean up worktree folders automatically") // in Storage & diagnostics
	am := a.Backend().Source().(client.SettingsAPI)
	ctx := context.Background()
	if s, _ := am.HubSwitches(ctx); !s.AutoMerge || !s.AutoClean {
		t.Fatalf("not on by default: %+v", s)
	}
	clickSwitch(t, tt, "Merge members' branches into their lead's when done")
	if s, _ := am.HubSwitches(ctx); s.AutoMerge || !s.AutoClean {
		t.Fatalf("after merge off: %+v", s)
	}
}

// The switch shows in Chinese.
func TestAutoSwitchesZh(t *testing.T) {
	_, tt := settingsAt(t, "/settings?section=agents", "zh", 1440, 3000)
	if !tt.HasText("队友完成后合并到负责人的分支") {
		t.Errorf("no zh switches: %q", tt.Texts())
	}
}
