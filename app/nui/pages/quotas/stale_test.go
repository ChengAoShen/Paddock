package quotas

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/quotaview"
)

// staleSample is the sample just after the Hub started: Codex's windows
// kept from before (read 3 minutes ago), Claude's unreadable, Copilot's
// not read yet. It counts the page's requests for a read.
type staleSample struct {
	*sample.Mock
	asked *atomic.Int32
}

func (s staleSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Accounts = append([]client.Account(nil), w.Accounts...)
	for i := range cp.Accounts {
		a := &cp.Accounts[i]
		switch a.ID {
		case "codex/pro":
			a.Stale, a.Read = true, time.Now().Add(-3*time.Minute)
		case "claude/max":
			a.Error = "Claude sign-in expired (Claude Code renews it on its next run)"
		case "copilot/pro-plus":
			a.Windows = nil
		}
	}
	return &cp, err
}

func (s staleSample) RefreshUsage(context.Context) (bool, error) {
	s.asked.Add(1)
	return false, nil
}

func (s staleSample) RefreshUsageNow(context.Context) (bool, error) {
	s.asked.Add(100)
	return true, nil
}

func TestUsageNote(t *testing.T) {
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	w := &client.Workspace{}
	w.Hub.Name = "mini"
	read := time.Now().Add(-3 * time.Minute)
	for _, c := range []struct {
		a         client.Account
		line, tip string
	}{
		{client.Account{Category: "subscription", Windows: []client.QuotaWindow{{Kind: "5h"}}, Stale: true, Read: read}, "上次读取：3 分钟前", read.Format("2006-01-02 15:04")},
		{client.Account{Category: "subscription", Windows: []client.QuotaWindow{{Kind: "5h"}}, Read: read}, "", ""},
		{client.Account{Category: "subscription"}, "mini 正在读取这个账号的用量。", ""},
		{client.Account{Category: "payg"}, "", ""},
		{client.Account{Provider: "claude", Category: "subscription", Error: "Claude sign-in expired (Claude Code renews it on its next run)"},
			"暂时读不到用量 · 下次用它时会自动续上", "Claude sign-in expired (Claude Code renews it on its next run)"},
		{client.Account{Provider: "claude", Own: true, Category: "subscription", Error: "Claude sign-in refused: x"},
			"登录已失效。请在 mini 本机的终端（不要用 SSH）运行：claude auth login", "Claude sign-in refused: x"},
		{client.Account{Provider: "claude", Category: "subscription", Error: "Claude sign-in refused: x"},
			"登录已失效。请用「添加订阅」重新登录这个账号。", "Claude sign-in refused: x"},
	} {
		line, tip := quotaview.UsageNote(w, c.a)
		if !strings.HasPrefix(line, c.line) || (c.line == "" && line != "") || tip != c.tip {
			t.Errorf("%+v: %q (%q), want %q (%q)", c.a, line, tip, c.line, c.tip)
		}
	}
}

// The page asks the Hub for a read once when it opens, not every frame;
// TestStaleShots renders it (SUBS_SHOTS=<dir>).
func TestStaleCards(t *testing.T) {
	for name, phone := range map[string]bool{"stale-wide": false, "stale-phone": true} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			a, _ := nuitest.App(t, staleSample{sample.New(false), &asked}, "zh", "/quotas", nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
			view, w := a.View, float32(1440)
			if phone {
				view, w = a.PhoneView("/quotas"), 402
			}
			tt := nuitest.Window(t, view, w, 1600)
			frameUntil(t, tt, func() bool { return asked.Load() > 0 })
			nuitest.Settle(tt)
			if n := asked.Load(); n != 1 {
				t.Fatalf("asked for a read %d times", n)
			}
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "quotas-"+name)
		})
	}
}
