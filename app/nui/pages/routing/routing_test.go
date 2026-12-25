package routing

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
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
	a, _ := nuitest.App(t, src, "en", "/routing")
	return nuitest.Window(t, a.View, 1440, 4000)
}

// hidden are what changes routing: absent without full permission.
var hidden = []string{"New group", "Open coding", "Open auto"}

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
	for _, s := range []string{"Where requests go", "auto", "coding", "Recent requests"} {
		if !tt.HasText(s) {
			t.Errorf("%q missing: it stays visible", s)
		}
	}
	absent(t, tt, append(hidden, "Import routing…", "Export routing…", "Undo import")...)
	// The page has no failover switch now (each group says when to move
	// on, in its drawer); the old check for "On" only matched "One name…"
	// of the head's line. Whatever is clicked here changes nothing.
	_ = tt.Click("Off")
	nuitest.Settle(tt)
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
		{"both", "en", 92, []string{"5 hours", "8%", "This week", "31%"}},
		{"localized", "zh", 92, []string{"5 小时", "8%", "本周", "31%"}},
		{"used up", "en", 100, []string{"5 hours · Used up"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nui.SetLang(tc.lang)
			a := client.Account{Windows: []client.QuotaWindow{
				{Kind: "week", UsedPercent: 69, ResetAt: now.Add(50 * time.Hour)},
				{Kind: "5h", UsedPercent: tc.fiveUsed, ResetAt: now.Add(time.Hour)},
				{Kind: "week", Scope: "Opus", UsedPercent: 10},
			}}
			tt := nuitest.Window(t, func() { quotaOf(&a, false).draw() }, 220, 120)
			nuitest.Settle(tt)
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

// The diagram draws the accounts with requests; the rest are counted.
func TestFlowOnlyUsedAccounts(t *testing.T) {
	w, _ := sample.New(false).Workspace(t.Context())
	g := client.FoldFlow(w, "1h")
	u := usedOnly(g)
	if len(u.idle) == 0 || len(u.idle)+len(u.Cols[client.ColAccount]) != len(g.Cols[client.ColAccount]) {
		t.Fatalf("%d drawn, idle %v", len(u.Cols[client.ColAccount]), u.idle)
	}
	for _, n := range u.Cols[client.ColAccount] {
		if n.Requests+n.Refused == 0 {
			t.Errorf("%s has no request", n.Label)
		}
	}
	nuitest.Want(t, routingApp(t, sample.New(false)), strconv.Itoa(len(usedOnly(client.FoldFlow(w, "1h")).idle))+" more not used")
}

// The log says an account whole, without its provider's code.
func TestLogAccountWhole(t *testing.T) {
	w := &client.Workspace{Accounts: []client.Account{{ID: "codex/pro", Label: "ChatGPT Pro"}}}
	for want, r := range map[string]client.RouteEntry{
		"ChatGPT Pro": {Provider: "codex", AccountID: "pro", Account: "codex · ChatGPT Pro"},
		"Old one":     {Provider: "codex", AccountID: "gone", Account: "codex · Old one"},
	} {
		if got := accountName(w, r); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The log's table is as wide as its card.
func TestLogFillsItsCard(t *testing.T) {
	tt := routingApp(t, sample.New(false))
	end, _ := tt.Find("Tokens")
	flow, _ := tt.Find("Today")
	if gap := flow.X + flow.W - end.X - end.W; gap > 40 {
		t.Errorf("the table ends %v before the page's card", gap)
	}
}
