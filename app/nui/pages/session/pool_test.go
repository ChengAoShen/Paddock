package session

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The header's usage tooltip says, for a pooled session, what part of
// each window of its account the session used.
func TestPoolTip(t *testing.T) {
	nui.SetLang("en")
	uses := []client.PoolUse{{Account: "claude · Claude Max", Requests: 4, Windows: []client.WindowShare{
		{Kind: "5h", Used: 81, Share: 23}, {Kind: "week", Scope: "Opus", Used: 54, Share: 4.2}}},
		{Account: "codex · ChatGPT Pro", Requests: 2, TokensIn: 1500, TokensOut: 100}}
	got := poolTip(uses)
	want := "\nThis conversation used 23% of claude · Claude Max's 5h window, 81% in all" +
		"\nThis conversation used 4.2% of claude · Claude Max's Week · Opus window, 54% in all" +
		"\nThis conversation used 1.6k tokens of codex · ChatGPT Pro"
	if got != want {
		t.Errorf("poolTip =\n%q, want\n%q", got, want)
	}
	if poolTip(nil) != "" {
		t.Error("a direct session has no pool line")
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := poolTip(uses[:1]); !strings.Contains(got, "本对话用了 claude · Claude Max 5 小时窗口的 23%") {
		t.Errorf("zh %q", got)
	}
}

// The sample's pooled Lead has its account and use of it in the header.
func TestHeaderPoolUse(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	d, err := m.Session(context.Background(), "a-lead")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.PoolUse) != 1 || !strings.Contains(poolTip(d.PoolUse), "of claude · Claude Max's 5h window") {
		t.Fatalf("mock pool use %+v", d.PoolUse)
	}
	// In the line where the header has the room, else in its tooltip (the
	// line leaves out what does not fit, whole).
	found := false
	for _, x := range tt.AccessAll() {
		if strings.Contains(x.Name, "claude · Claude Max") || strings.Contains(x.Description, "claude · Claude Max") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no account in the header: %q", tt.Texts())
	}
}
