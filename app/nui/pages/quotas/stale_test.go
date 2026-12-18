package quotas

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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
	dir := os.Getenv("SUBS_SHOTS")
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"stale-wide", 1440, 1000, false}, {"stale-phone", 393, 2000, true}} {
		t.Run(s.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			var asked atomic.Int32
			b := nui.NewSourceBackend(staleSample{sample.New(false), &asked}, nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView("/quotas")
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			for range 6 {
				tt.Frame()
			}
			for i := 0; i < 100 && asked.Load() == 0; i++ {
				time.Sleep(5 * time.Millisecond)
			}
			if n := asked.Load(); n != 1 {
				t.Fatalf("asked for a read %d times", n)
			}
			if dir != "" {
				nuitest.SavePNG(t, filepath.Join(dir, "subs-"+s.name+".png"), tt.Image())
			}
		})
	}
}
