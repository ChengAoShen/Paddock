package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func u7Phone(t *testing.T, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.PhoneView(path), 390, 844)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

// Me holds what the five tabs do not (SPEC §9): the resources, the
// deliverables and Settings; each row opens its page with a way back.
func TestPhoneMeHoldsTheRest(t *testing.T) {
	_, tt := u7Phone(t, "/me")
	for _, s := range []string{"Resources", "Quotas", "Routing", "Agent programs", "Devices", "Extensions", "Deliverables", "Settings"} {
		if !tt.HasText(nui.T(s)) {
			t.Errorf("no %q on Me: %q", s, tt.Texts())
		}
	}
	if err := tt.Click(nui.T("Quotas")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText(nui.T("Back")) {
		t.Errorf("Quotas under Me has no way back: %q", tt.Texts())
	}
}
