package settings_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// noSubSource is the sample with no subscription account in the pool, as
// the Hub says it (SecretaryState.subscription false).
type noSubSource struct{ *sample.Mock }

func (s noSubSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err == nil && w.Secretary != nil {
		no := false
		w.Secretary.Subscription = &no
	}
	return w, err
}

// SPEC-界面 §8: without a subscription the Bot cannot be turned on; the
// switch is grey, says why and leads to adding one. Turning it does
// nothing.
func TestSecretarySwitchNeedsSubscription(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		nui.SetLang(lang)
		client.SetLanguage(lang, lang == "en")
		nui.SyncReads = true
		m := sample.New(false)
		b := nui.NewSourceBackend(noSubSource{m}, nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(keepSource{b}, nui.Options{Start: "/settings?section=bot", Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTester(a.View, 1440, 3000)
		tt.Frame()
		tt.Frame()
		why, add := "Add a subscription or an API key to turn it on", "Add an account"
		if lang == "zh" {
			why, add = "添加订阅或 API 密钥后才能打开", "添加账号"
		}
		if !tt.HasText(why) || !tt.HasText(add) {
			t.Fatalf("%s: no %q and %q: %q", lang, why, add, tt.Texts())
		}
		_ = tt.Click(nui.T("Turn Secretary Bot on"))
		tt.Frame()
		tt.Frame()
		w, _ := m.Workspace(context.Background())
		if w.Secretary.Enabled {
			t.Fatalf("%s: the grey switch turned the Bot on", lang)
		}
		if err := tt.Click(add); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.Router.Path() != "/quotas" {
			t.Fatalf("%s: %q leads to %s", lang, add, a.Router.Path())
		}
		a.Close()
		b.Close()
	}
	nui.SyncReads = false
	nui.SetLang("en")
	client.SetLanguage("en", true)
}

// With a subscription (or a Hub that does not say) the switch works.
func TestSecretarySwitchWithSubscription(t *testing.T) {
	_, tt := settingsAt(t, "/settings?section=bot", "en", 1440, 3000)
	if tt.HasText("Add a subscription to turn it on") {
		t.Fatalf("greyed with a subscription: %q", tt.Texts())
	}
}

// With API keys only the Bot turns on too; before it does, Settings says
// it is billed per token, roughly what a day costs, and offers a cheaper
// model of its program, which the switch then uses.
func TestSecretaryKeyOnlyCost(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	m := sample.New(false)
	m.SetSecretaryBilling("key")
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(keepSource{b}, nui.Options{Start: "/settings?section=bot", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 3000)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("billed per token") {
		t.Fatalf("no cost note: %q", tt.Texts())
	}
	if _, ok := client.SecretaryDayCost("claude-opus-5-5"); !ok {
		t.Fatal("no day cost for claude-opus-5-5")
	}
	if cheap, _ := client.CheaperSecretaryModel(a.Workspace(), "claude", "claude-opus-5-5"); cheap == "" {
		t.Error("no cheaper model than claude-opus-5-5 for Claude Code")
	}
}
