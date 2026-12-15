package quotas

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// programSample adds saved accounts of two programs that sign in with
// their own login (Kimi Code and Copilot CLI), as the gateway lists them.
type programSample struct{ *sample.Mock }

func (s programSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	reset := time.Now().Add(3 * time.Hour)
	cp := *w
	cp.Accounts = append(append([]client.Account(nil), w.Accounts...),
		client.Account{ID: "home-kimi/own", Provider: "home-kimi", Kind: "home-kimi", Label: "Kimi Code", Own: true, Icon: "kimi", Category: "subscription",
			Windows: []client.QuotaWindow{{Kind: "5h", UsedPercent: 30, ResetAt: reset}, {Kind: "week", UsedPercent: 55, ResetAt: reset.Add(72 * time.Hour)}}},
		client.Account{ID: "home-kimi/k2", Provider: "home-kimi", Kind: "home-kimi", Label: "Kimi Code 1", Icon: "kimi", Category: "subscription", Removable: true,
			Windows: []client.QuotaWindow{{Kind: "5h", UsedPercent: 5, ResetAt: reset}, {Kind: "week", UsedPercent: 12, ResetAt: reset.Add(72 * time.Hour)}}},
		client.Account{ID: "home-copilot/octo", Provider: "home-copilot", Kind: "home-copilot", Label: "octo", Icon: "githubcopilot", Category: "subscription", Removable: true,
			Windows: []client.QuotaWindow{{Kind: "month", Scope: "premium", UsedPercent: 75, ResetAt: reset.Add(200 * time.Hour)}}},
	)
	cp.Direct = append(append([]client.DirectPick(nil), w.Direct...),
		client.DirectPick{Kind: "home-kimi", Next: "home-kimi/k2", AutoSwitch: true, Accounts: []client.DirectAccount{
			{Provider: "home-kimi", ID: "k2", Label: "Kimi Code 1", Usable: true}, {Provider: "home-kimi", ID: "own", Label: "Kimi Code", Own: true, Usable: true}}},
		client.DirectPick{Kind: "home-copilot", Next: "home-copilot/octo", AutoSwitch: true, Accounts: []client.DirectAccount{
			{Provider: "home-copilot", ID: "octo", Label: "octo", Usable: true}}},
	)
	return &cp, err
}

// The programs' saved accounts are listed by program, with who the next
// conversation takes, and the note that conversations do not move.
func TestProgramAccounts(t *testing.T) {
	client.SetLanguage("en", false)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(programSample{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "en" })
	tt := ui.NewTester(a.View, 1440, 3000)
	for range 4 {
		tt.Frame()
	}
	for _, s := range []string{"Kimi Code", "GitHub Copilot CLI", "New conversations take turns"} {
		if !shows(tt, s) {
			t.Errorf("%q not shown", s)
		}
	}
	if dir := os.Getenv("SUBS_SHOTS"); dir != "" {
		for _, lang := range []string{"en", "zh"} {
			client.SetLanguage(lang, false)
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			tt.SetScale(2)
			for range 4 {
				tt.Frame()
			}
			nuitest.SavePNG(t, filepath.Join(dir, "programs-"+lang+".png"), tt.Image())
		}
	}
}
