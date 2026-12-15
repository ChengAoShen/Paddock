package routing

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// joined is the sample as another machine's Hub, seen with perm; it
// takes the failover setting. old: a Hub from before the routing routes.
type joined struct {
	*sample.Mock
	perm string
	old  bool
	set  []string
}

func (h *joined) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Hub.Name, cp.Hub.Perm, cp.Hub.OldRouting = "hub", "Mini", h.perm, h.old
		w = &cp
	}
	return w, err
}

func (h *joined) SetFailover(ctx context.Context, mode string) error {
	h.set = append(h.set, mode)
	return nil
}

func routingApp(t *testing.T, src client.Source) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/routing", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 4000)
	tt.Frame()
	tt.Frame()
	return tt
}

// hidden are what changes routing: absent without full permission.
var hidden = []string{"New group", "Open group/coding", "Open group/auto"}

func absent(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if tt.HasText(s) {
			t.Errorf("%q shown without permission", s)
		}
	}
}

// A full device has every button from a joined machine.
func TestJoinedFailoverFull(t *testing.T) {
	src := &joined{Mock: sample.New(false), perm: "full"}
	tt := routingApp(t, src)
	if tt.HasText("Changing routing needs full permission on Mini") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range hidden {
		if !tt.HasText(s) {
			t.Errorf("%q missing with full permission", s)
		}
	}
}

// This machine as the Hub: everything.
func TestHubHasAll(t *testing.T) {
	tt := routingApp(t, sample.New(false))
	if tt.HasText("Changing routing needs full permission on") {
		t.Fatal("the Hub itself told it lacks permission")
	}
	for _, s := range hidden {
		if !tt.HasText(s) {
			t.Errorf("%q missing on the Hub", s)
		}
	}
}

// Less than full: the flow, the groups and the log work; what
// changes anything is hidden; one line says why.
func TestJoinedApprove(t *testing.T) {
	src := &joined{Mock: sample.New(false), perm: "approve"}
	tt := routingApp(t, src)
	if !tt.HasText("Changing routing needs full permission on Mini") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range []string{"Where requests go", "group/auto", "group/coding", "Recent requests"} {
		if !tt.HasText(s) {
			t.Errorf("%q missing: it stays visible", s)
		}
	}
	absent(t, tt, append(hidden, "Import routing…", "Export routing…", "Undo import")...)
	// The page has no failover switch now (each group says when to move
	// on, in its drawer); the old check for "On" only matched "One name…"
	// of the head's line. Whatever is clicked here changes nothing.
	_ = tt.Click("Off")
	tt.Frame()
	if len(src.set) != 0 {
		t.Fatalf("set %v without full permission", src.set)
	}
}

// A Hub from before the routing routes: one line says to update it.
func TestJoinedOldRouting(t *testing.T) {
	src := &joined{Mock: sample.New(false), perm: "full", old: true}
	tt := routingApp(t, src)
	if !tt.HasText("Update Paddock on Mini to manage routing from here") {
		t.Fatalf("%q", tt.Texts())
	}
	absent(t, tt, hidden...)
}

// An account's box shows its 5-hour and weekly windows together, one
// thin bar each, the 5-hour first; a used-up one says when it is back.
func TestAccountQuotaBoth(t *testing.T) {
	now := time.Now()
	t.Cleanup(func() { nui.SetLang("en") })
	for _, tc := range []struct {
		name, lang string
		fiveUsed   float64
		want       []string
	}{
		{"both", "en", 92, []string{"5h", "8%", "Week", "31%"}},
		{"localized", "zh", 92, []string{"5 小时", "8%", "周", "31%"}},
		{"used up", "en", 100, []string{"5h · Used up"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nui.SetLang(tc.lang)
			a := client.Account{Windows: []client.QuotaWindow{
				{Kind: "week", UsedPercent: 69, ResetAt: now.Add(50 * time.Hour)},
				{Kind: "5h", UsedPercent: tc.fiveUsed, ResetAt: now.Add(time.Hour)},
				{Kind: "week", Scope: "Opus", UsedPercent: 10},
			}}
			tt := ui.NewTester(func(c *ui.Context) { accountQuota(c, &a, false) }, 220, 120)
			tt.Frame()
			for _, s := range tc.want {
				found := false
				for _, got := range tt.Texts() {
					if got == s || strings.HasPrefix(got, s) {
						found = true
					}
				}
				if !found {
					t.Fatalf("want %q in %q", s, tt.Texts())
				}
			}
		})
	}
	w := boxWindows(&client.Account{Windows: []client.QuotaWindow{{Kind: "week"}, {Kind: "balance"}, {Kind: "5h"}, {Kind: "month"}}}, now)
	if len(w) != 2 || w[0].Kind != "5h" || w[1].Kind != "week" {
		t.Fatalf("box windows %v", w)
	}
}
