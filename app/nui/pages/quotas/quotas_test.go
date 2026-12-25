package quotas

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/app/nui/quotaview"
)

// The sessions on an account are named by their agent and name; an id
// the workspace no longer has stays an id.
func TestSessionsTip(t *testing.T) {
	w := &client.Workspace{Agents: []client.Agent{{ID: "a1", ProgramName: "Claude Code", Name: "Lead"}}}
	if got, want := quotaview.SessionsTip(w, []string{"a1", "gone"}), "Claude Code · Lead\ngone"; got != want {
		t.Fatalf("%q want %q", got, want)
	}
}

// The 1M chip's tooltip says which models the plan includes it for, and
// which only on usage credits, which the pool does not spend.
func TestLongTip(t *testing.T) {
	nui.SetLang("en")
	a := client.Account{Long: []string{"claude-opus-4-6"}, LongCredits: []string{"claude-sonnet-4-6"}}
	want := "Included for claude-opus-4-6\nUsage credits only for claude-sonnet-4-6, so the pool uses the standard window"
	if got := quotaview.LongTip(a); got != want {
		t.Fatalf("%q", got)
	}
	if quotaview.LongTip(client.Account{}) != "" {
		t.Fatal("a plan with no 1M variant")
	}
}

// A resting card says why in the language of the page: the pool's failure
// kinds are mapped, an unknown reason is left as it came.
func TestRestReason(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	for in, want := range map[string]string{"weekly limit reached": "额度已用完", "quota": "额度已用完", "something new": "something new"} {
		if got := quotaview.RestReason(in); got != want {
			t.Fatalf("%q: %q want %q", in, got, want)
		}
	}
}

// What the page is for is the tip of its title, right by it; whose pool it
// is stays the line under it.
func TestHeadTipBesideTitle(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/quotas")
	tt := nuitest.Window(t, a.View, 1440, 900)
	nuitest.Want(t, tt, "Studio Mac's pool, shared by every machine")
	h := heading(t, tt, "Quotas")
	tt.MoveTo(ui.Point{X: 900, Y: h.Y + h.H/2}) // the head beside the title has none
	tt.Advance(2 * time.Second)
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleTooltip {
			t.Errorf("a tip far from the title: %q at %v", x.Name, x.Bounds)
		}
	}
	nuitest.TipBesideRect(t, tt, h, "All your subscriptions and keys in one pool. When one runs out, the next takes over.")
}

// heading is where the page's title is (the sidebar's row says it too).
func heading(t *testing.T, tt *ui.Tester, title string) ui.Rect {
	t.Helper()
	for _, x := range tt.AccessAll() {
		if x.Name == title && x.Bounds.X > 250 {
			return x.Bounds
		}
	}
	t.Fatalf("no title %q", title)
	return ui.Rect{}
}

// With no account, a phone's page says so, as a computer's does.
func TestNoAccounts(t *testing.T) {
	for _, phone := range []bool{false, true} {
		a, _ := nuitest.App(t, noAccounts{sample.New(false)}, "en", "/quotas", nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
		view, w := a.View, float32(1200)
		if phone {
			view, w = a.PhoneView("/quotas"), 402
		}
		nuitest.Want(t, nuitest.Window(t, view, w, 900), "No accounts")
	}
}

type noAccounts struct{ *sample.Mock }

func (s noAccounts) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Accounts, cp.OwnLogins = nil, nil
		w = &cp
	}
	return w, err
}

// The details name the account once on a phone too.
func TestPhoneDetailNameOnce(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/quotas", nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/quotas"), 402, 2600)
	count := func() (n int) {
		for _, s := range tt.Texts() {
			if s == "ChatGPT Pro" {
				n++
			}
		}
		return n
	}
	was := count()
	nuitest.Click(t, tt, "ChatGPT Pro")
	if n := count() - was; n != 1 {
		t.Fatalf("the details say the name %d times", n)
	}
}
