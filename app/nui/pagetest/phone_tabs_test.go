//go:build !js

package pagetest

import (
	"context"
	"slices"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// tabNumbers is a phone's backend that notes the numbers on its tabs.
type tabNumbers struct {
	*nui.SourceBackend
	n map[string]int
}

func (b *tabNumbers) SetTabBadge(id string, n int) { b.n[id] = n }

// The Reports tab says how many are not read, whatever tab is open, and
// follows them as they are read.
func TestReportsTabBadge(t *testing.T) {
	nuitest.SetLang(t, "en")
	b := &tabNumbers{nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"}), map[string]int{}}
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := nuitest.Window(t, a.PhoneView("/home"), 402, 874)
	rs, err := a.Backend().Source().(client.ReportsAPI).Reports(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rs {
		if a.ReportUnread(r) {
			n++
		}
	}
	if n == 0 || b.n["reports"] != n {
		t.Fatalf("told %v, %d are not read", b.n, n)
	}
	for _, r := range rs {
		a.ReportRead(r)
	}
	nuitest.Settle(tt)
	if b.n["reports"] != 0 {
		t.Errorf("all read, yet told %v", b.n)
	}
}

// The plan is a page under Me now: an address of it opens there with the
// way back to Me, and the reports are a tab of their own, with none.
func TestPlanUnderMe(t *testing.T) {
	a, tt := u7Phone(t, "/me")
	a.TabChosen("/me")
	a.Go("/plan?tab=rules")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Calendar", "Rules")
	nuitest.Click(t, tt, "Back")
	nuitest.Want(t, tt, "Quotas", "Settings")
	_, tt = u7Phone(t, "/reports")
	if tt.HasExactText("Back") {
		t.Errorf("the reports' own tab has a way back: %q", tt.Texts())
	}
}

// The system's bar has the buttons of the page shown alone: those of the
// page under it, which the router keeps, are back with it.
func TestBarButtonsOfThePageShown(t *testing.T) {
	nuitest.SetLang(t, "en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/bar-a", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	var bar []string
	tt := nuitest.Window(t, a.PhoneViewBar("/bar-a", func(l []nui.BarAction) {
		bar = nil
		for _, x := range l {
			bar = append(bar, x.Title)
		}
	}), 402, 874)
	want := func(w ...string) {
		t.Helper()
		nuitest.Settle(tt)
		if !slices.Equal(bar, w) {
			t.Errorf("the bar has %q, want %q", bar, w)
		}
	}
	want("Find", "Add")
	a.TabChosen("/bar-a")
	a.Go("/bar-b")
	want("Filter")
	nuitest.Click(t, tt, "go back")
	want("Find", "Add")
}

func init() {
	bar := func(titles ...string) func(p *nui.Page) {
		return func(p *nui.Page) {
			q := *p
			q.SystemBar = true // a Tester has no such bar
			for _, x := range titles {
				q.BarAction(x, "plus", func() {})
			}
			nui.Btn("go back", "", nui.BtnDefault, nui.BtnSm).OnClick(p.Back)
		}
	}
	nui.Register(nui.PageDef{Head: "bar-a", Title: "A", View: bar("Find", "Add")})
	nui.Register(nui.PageDef{Head: "bar-b", Title: "B", View: bar("Filter")})
}
