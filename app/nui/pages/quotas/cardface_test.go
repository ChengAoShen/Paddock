package quotas

import (
	"context"
	"os"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/quotaview"
)

// realPool is a pool as a person has it: accounts named by long addresses,
// the vendors' own plan words, 5-hour windows not begun, Antigravity's
// windows each for some models, two dozen of them left from last week.
type realPool struct{ *sample.Mock }

func (s realPool) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	now := time.Now()
	cp := *w
	cp.OwnLogins = nil
	acct := func(p, kind, label, plan string, n int64, ws ...client.QuotaWindow) client.Account {
		return client.Account{ID: p + "/" + label, Provider: p, Kind: kind, Icon: client.IconFor(p, kind), Label: label, Plan: plan, Category: "subscription", Requests: n, Windows: ws, Read: now}
	}
	h5 := func(used float64, at time.Duration) client.QuotaWindow {
		q := client.QuotaWindow{Kind: "5h", UsedPercent: used}
		if at != 0 {
			q.ResetAt = now.Add(at)
		}
		return q
	}
	wk := func(used float64) client.QuotaWindow {
		return client.QuotaWindow{Kind: "week", UsedPercent: used, ResetAt: now.Add(60 * time.Hour)}
	}
	cp.Accounts = []client.Account{
		acct("codex", "codex", "someone@example.com", "sci_plus", 1514, h5(1, 4*time.Hour), wk(14)),
		acct("claude", "claude", "development@example.com", "team", 6385, h5(0, 0), wk(18)),
		acct("antigravity", "antigravity", "someone2002@example.com", "g1-pro-tier", 0,
			client.QuotaWindow{Kind: "5h", Scope: "gemini-2.5-flash", ResetAt: now.Add(-9 * 24 * time.Hour)},
			client.QuotaWindow{Kind: "5h", Scope: "Gemini", UsedPercent: 3, ResetAt: now.Add(5 * time.Hour)},
			client.QuotaWindow{Kind: "week", Scope: "Gemini", UsedPercent: 9, ResetAt: now.Add(100 * time.Hour)},
			client.QuotaWindow{Kind: "5h", Scope: "Claude & GPT"}, client.QuotaWindow{Kind: "week", Scope: "Claude & GPT"}),
	}
	return &cp, err
}

func TestCardWindowsOfScopedAccount(t *testing.T) {
	w, _ := realPool{sample.New(false)}.Workspace(context.Background())
	ws := cardWindows(w.Accounts[2], time.Now())
	if len(ws) != 2 || ws[0].Kind != "5h" || ws[1].Kind != "week" || ws[0].Scope != "Gemini" || ws[1].Scope != "Gemini" {
		t.Fatalf("windows %+v", ws)
	}
	for in, want := range map[string]string{"team": "Team", "sci_plus": "Sci Plus", "g1-pro-tier": "Pro", "Max 20x": "Max 20x", "": ""} {
		if got := quotaview.PlanName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The cards of a real pool, at three widths (NUI_SHOTS=<dir>).
func TestRealPoolCards(t *testing.T) {
	for name, width := range map[string]float32{"real-1440": 1440, "real-1000": 1000} {
		a, _ := nuitest.App(t, realPool{sample.New(false)}, "zh", "/quotas", nui.Platform{Sample: true, ShellVersion: "test"})
		tt := nuitest.Window(t, a.View, width, 900)
		nuitest.Settle(tt)
		if !tt.HasText("今日没有请求") {
			t.Errorf("%s: a card without its foot", name)
		}
		nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), name)
	}
}
