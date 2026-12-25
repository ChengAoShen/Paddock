package quotaview_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/quotaview"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

// The details of every account of the sample, one under the other.
func init() {
	nui.Register(nui.PageDef{Head: "accounts", Title: "Accounts", MaxWidth: 340, View: func(p *nui.Page) {
		ids := nui.PickList(p, func(w *client.Workspace) []string {
			var l []string
			for _, a := range w.Accounts {
				if p.Rest == "" || p.Rest == a.ID {
					l = append(l, a.ID)
				}
			}
			return l
		})
		ui.For(ids, func(id string) string { return id }, func(id string) { quotaview.Detail(p, id) })
	}})
}

// prefs records the settings saved for accounts, and answers with fail.
type prefs struct {
	*sample.Mock
	saved []client.AccountPrefs
	fail  error
}

func (s *prefs) SetAccountPrefs(ctx context.Context, id string, p client.AccountPrefs) error {
	s.saved = append(s.saved, p)
	if s.fail != nil {
		return s.fail
	}
	return s.Mock.SetAccountPrefs(ctx, id, p)
}

func TestDetails(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/accounts")
	tt := nuitest.Window(t, a.View, 900, 6000)
	nuitest.Want(t, tt, "Claude Max", "Priority", "1M context", "Fast mode", "In the pool", "Renews", "Pause")
	nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "accounts")
	// A workspace read again with nothing new makes nothing anew.
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
}

// The renewal day is chosen on a calendar and can be cleared, and a pause
// takes its length from the menu.
func TestDetailSettings(t *testing.T) {
	src := &prefs{Mock: sample.New(false)}
	w, _ := src.Workspace(t.Context())
	id := ""
	for _, x := range w.Accounts {
		if x.Kind == "claude" && !x.Paused {
			id = x.ID
			break
		}
	}
	a, _ := nuitest.App(t, src, "en", "/accounts/"+id)
	tt := nuitest.Window(t, a.View, 900, 900)
	press := func() {
		t.Helper()
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleButton && strings.HasPrefix(e.Name, "Renews: ") {
				tt.ClickAt(ui.Point{X: e.Bounds.X + e.Bounds.W/2, Y: e.Bounds.Y + e.Bounds.H/2})
				nuitest.Settle(tt)
				return
			}
		}
		t.Fatal("no renewal button")
	}
	press()
	nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "renew-calendar")
	nuitest.Click(t, tt, "15")
	if len(src.saved) != 1 || !strings.HasSuffix(src.saved[0].Renews, "-15") {
		t.Fatalf("saved %+v", src.saved)
	}
	press()
	nuitest.Click(t, tt, "Clear")
	if len(src.saved) != 2 || src.saved[1].Renews != "" {
		t.Fatalf("saved %+v", src.saved)
	}
	nuitest.Click(t, tt, "Pause", "For 7 days")
	if n := len(src.saved); !src.saved[n-1].Paused || src.saved[n-1].PausedUntil.IsZero() {
		t.Fatalf("saved %+v", src.saved)
	}
}

// An account's line says its vendor, not the pool's code for it.
func TestSourceNamesTheVendor(t *testing.T) {
	t.Cleanup(func() { nui.SetLang("en") })
	for _, x := range [][4]string{{"claude", "claude", "Claude", "Claude"}, {"", "zhipu-coding", "Zhipu GLM", "智谱 GLM"}, {"", "my-relay", "my-relay", "my-relay"}} {
		for i, lang := range []string{"en", "zh"} {
			nui.SetLang(lang)
			if got := quotaview.Source(nil, client.Account{Kind: x[0], Provider: x[1]}); got != x[2+i] {
				t.Errorf("%s in %s: %q", x[1], lang, got)
			}
		}
	}
}
