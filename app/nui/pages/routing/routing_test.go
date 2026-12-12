package routing

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// joined is the sample as another machine's Hub, seen with perm; it
// takes the failover setting. old: a Hub from before the routing routes.
type joined struct {
	*client.Mock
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
var hidden = []string{"New group", "Edit", "Delete", "Customise", "Customise a copy"}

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
	src := &joined{Mock: client.NewMock(false), perm: "full"}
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
	tt := routingApp(t, client.NewMock(false))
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
// changes anything is hidden, the failover is text; one line says why.
func TestJoinedApprove(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "approve"}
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
	if !tt.HasText("On") {
		t.Error("the failover setting is not shown")
	}
	_ = tt.Click("Off")
	tt.Frame()
	if len(src.set) != 0 {
		t.Fatalf("set %v without full permission", src.set)
	}
}

// A Hub from before the routing routes: one line says to update it.
func TestJoinedOldRouting(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "full", old: true}
	tt := routingApp(t, src)
	if !tt.HasText("Update Paddock on Mini to manage routing from here") {
		t.Fatalf("%q", tt.Texts())
	}
	absent(t, tt, hidden...)
}

func TestQuotaLineTightestWindow(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour)
	t.Cleanup(func() { nui.SetLang("en") })
	for _, tc := range []struct {
		name, lang    string
		fiveHourReset time.Time
		weekUsed      float64
		weekScope     string
		compact       bool
		want          string
	}{
		{"five-hour", "en", reset, 69, "", false, "5h · 8% left · "},
		{"localized", "zh", reset, 69, "", false, "5 小时 · 剩余 8% · "},
		{"scoped week", "en", reset, 95, "Opus", false, "Week · Opus · 5% left"},
		{"compact", "en", reset, 69, "", true, "5h · 8% left"},
		{"renewed five-hour", "en", now.Add(-time.Minute), 69, "", false, "Week · 31% left"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nui.SetLang(tc.lang)
			want := tc.want
			if tc.name == "five-hour" || tc.name == "localized" {
				want += nui.ResetText(tc.fiveHourReset)
			}
			a := client.Account{Windows: []client.QuotaWindow{
				{Kind: "week", UsedPercent: tc.weekUsed, Scope: tc.weekScope},
				{Kind: "5h", UsedPercent: 92, ResetAt: tc.fiveHourReset},
			}}
			tt := ui.NewTester(func(c *ui.Context) { quotaLine(c, &a, "", tc.compact) }, 440, 120)
			tt.Frame()
			if !tt.HasText(want) {
				t.Fatalf("want %q, got %q", want, tt.Texts())
			}
		})
	}
}
