package nui_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// subSource is the sample with the Hub's word on a subscription account
// (SecretaryState.subscription), nil for a Hub that does not say.
type subSource struct {
	*sample.Mock
	sub *bool
}

func (s subSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err == nil && w.Secretary != nil {
		w.Secretary.Subscription = s.sub
	}
	return w, err
}

// The sidebar's pinned Secretary Bot row, off (SPEC-界面 §8): it says Not
// on once and its button leads to what turns it on: Settings with a
// subscription, the quotas page without one.
func TestSidebarSecretaryOffRow(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name        string
		sub         *bool
		label, path string
	}{
		{"subscription", &yes, "Turn it on", "/settings"},
		{"none", &no, "Add an account", "/quotas"},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, lang := range []string{"en", "zh"} {
				nui.SetLang(lang)
				client.SetLanguage(lang, lang == "en")
				b := nui.NewSourceBackend(subSource{sample.New(false), c.sub}, nui.Platform{Sample: true, ShellVersion: "test"})
				a := nui.New(b, nui.Options{Start: "/board", Sync: true})
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				tt := ui.NewTester(a.View, 1440, 900)
				tt.Frame()
				tt.Frame()
				// the button alone: 没打开 by 打开 said it twice
				if tt.HasText(nui.T("Not on")) || !tt.HasText(nui.T(c.label)) {
					t.Fatalf("%s: the off row: want %q and no %q: %q", lang, nui.T(c.label), nui.T("Not on"), tt.Texts())
				}
				if err := tt.Click(nui.T(c.label)); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if got := a.Router.Path(); got != c.path {
					t.Fatalf("%s: %q leads to %s, want %s", lang, nui.T(c.label), got, c.path)
				}
				a.Close()
				b.Close()
			}
			nui.SetLang("en")
			client.SetLanguage("en", true)
		})
	}
}

// A Hub that does not say whether there is a subscription (older, or its
// gateway has not answered yet): the accounts' billing kind decides, a
// coding plan counting as the Hub counts it ("plan"), pay-as-you-go not.
func TestSecretaryOffActionBilling(t *testing.T) {
	nui.SetLang("en")
	for _, c := range []struct {
		name  string
		accts []client.Account
		want  string
	}{
		{"coding plan", []client.Account{{Category: "coding-plan", Billing: "plan"}}, "/settings?section=bot"},
		{"old gateway coding plan", []client.Account{{Category: "coding-plan"}}, "/settings?section=bot"},
		{"subscription", []client.Account{{Category: "subscription", Billing: "plan"}}, "/settings?section=bot"},
		{"category says subscription, billing payg", []client.Account{{Category: "subscription", Billing: "payg"}}, "/quotas"},
		{"payg", []client.Account{{Category: "payg", Billing: "payg"}}, "/quotas"},
		{"nothing", nil, "/quotas"},
	} {
		w := &client.Workspace{Secretary: &client.Secretary{}, Accounts: c.accts}
		if _, got := nui.SecretaryOffAction(w); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
