package settings_test

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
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
	for lang, say := range map[string][2]string{"en": {"Add a subscription or an API key to turn it on", "Add an account"}, "zh": {"添加订阅或 API 密钥后才能打开", "添加账号"}} {
		m := sample.New(false)
		a, tt := settingsOn(t, noSubSource{m}, "/settings?section=bot", lang, 1440, 3000)
		nuitest.Want(t, tt, say[0], say[1])
		_ = tt.Click(nui.T("Turn Secretary Bot on"))
		nuitest.Settle(tt)
		if w, _ := m.Workspace(context.Background()); w.Secretary.Enabled {
			t.Fatalf("%s: the grey switch turned the Bot on", lang)
		}
		nuitest.Click(t, tt, say[1])
		if a.Router.Path() != "/quotas" {
			t.Fatalf("%s: %q leads to %s", lang, say[1], a.Router.Path())
		}
	}
}

// Turned on, its settings show, and what is chosen reaches the Hub.
func TestSecretarySettings(t *testing.T) {
	m := sample.New(false)
	_, tt := settingsOn(t, m, "/settings?section=bot", "en", 1440, 3000)
	nuitest.Gone(t, tt, "What it may do")
	clickSwitch(t, tt, "Turn Secretary Bot on")
	nuitest.Want(t, tt, "Agent program", "What it may do", "Standing grants", "Start agents")
	nuitest.Click(t, tt, "Advise only", "Answer routine approvals and questions")
	clickSwitch(t, tt, "Let it stop and resume agents")
	w, _ := m.Workspace(context.Background())
	if s := w.Secretary; !s.Enabled || s.Act != client.SecretaryAnswer || !s.Control {
		t.Errorf("saved %+v", s.SecretarySettings)
	}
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
	m := sample.New(false)
	m.SetSecretaryBilling("key")
	a, tt := settingsOn(t, m, "/settings?section=bot", "en", 1440, 3000)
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
