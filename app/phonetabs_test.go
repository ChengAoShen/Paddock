package main

import (
	"testing"

	"paddock/app/nui"
	"paddock/app/shellicons"
)

// The phone has five tabs (SPEC §9): Overview · Board · Conversations ·
// Plan · Me, with the sidebar's names and icons (one table), in English
// and in Chinese.
func TestPhoneTabs(t *testing.T) {
	want := []string{"/home", "/board", "/sessions", "/plan", "/me"}
	for _, lang := range []string{"en", "zh"} {
		nui.SetLang(lang)
		tabs := phoneTabList()
		if len(tabs) != len(want) {
			t.Fatalf("%d tabs, want %d", len(tabs), len(want))
		}
		for i, tab := range tabs {
			if tab.route != want[i] {
				t.Errorf("tab %d is %s, want %s", i, tab.route, want[i])
			}
			if nui.Glyph(tab.symbol, "") == nil || shellicons.Glyph(tab.symbol) == nil {
				t.Errorf("tab %s has no icon for %q", tab.title, tab.symbol)
			}
			if tab.title == "" {
				t.Errorf("tab %d has no name", i)
			}
		}
		if tabs[tabMe].route != "/me" || tabs[tabBoard].route != "/board" || tabs[tabConversations].route != "/sessions" {
			t.Error("the tab constants point at the wrong tabs")
		}
	}
	nui.SetLang("en")
	if got := phoneTabList()[tabBoard].title; got != "Board" {
		t.Errorf("board tab is %q", got)
	}
	nui.SetLang("zh")
	if got := phoneTabList()[tabPlan].title; got != "计划" {
		t.Errorf("plan tab is %q", got)
	}
	nui.SetLang("en")
}

// fakeTab is a tab window that counts its builds.
type fakeTab struct{ builds int }

func (f *fakeTab) Update(fn func()) { fn(); f.builds++ }
func (f *fakeTab) Invalidate()      { f.builds++ }

// A change builds the tab shown, not the four hidden ones; a hidden tab
// builds as it is chosen, by the person or by the app (a change that
// chooses it).
func TestPhoneChangeBuildsShownTab(t *testing.T) {
	var tw tabWindows
	fakes := make([]*fakeTab, 5)
	for i := range fakes {
		fakes[i] = &fakeTab{}
		tw.wins = append(tw.wins, fakes[i])
	}
	builds := func() []int {
		var out []int
		for _, f := range fakes {
			out = append(out, f.builds)
			f.builds = 0
		}
		return out
	}
	ran := 0
	for range 3 {
		tw.update(func() { ran++ })
	}
	if got := builds(); ran != 3 || got[0] != 3 || got[1]+got[2]+got[3]+got[4] != 0 {
		t.Fatalf("3 changes on the first tab: ran %d, builds %v", ran, got)
	}
	tw.show(2)
	if got := builds(); got[2] != 1 || got[0]+got[1]+got[3]+got[4] != 0 {
		t.Fatalf("choosing tab 2: builds %v", got)
	}
	tw.update(func() {})
	if got := builds(); got[2] != 1 || got[0]+got[1]+got[3]+got[4] != 0 {
		t.Fatalf("a change with tab 2 shown: builds %v", got)
	}
	if !tw.isShown(2)() || tw.isShown(0)() {
		t.Fatal("isShown does not follow the tab shown")
	}
	// A change that chooses another tab (a push opening the Board):
	// both the old tab (its Update) and the new one build.
	tw.update(func() { tw.sel.Store(1) })
	if got := builds(); got[1] != 1 || got[2] != 1 || got[0]+got[3]+got[4] != 0 {
		t.Fatalf("a change choosing tab 1: builds %v", got)
	}
	tw.show(9) // no such tab: nothing
	if got := builds(); got[0]+got[1]+got[2]+got[3]+got[4] != 0 || tw.sel.Load() != 1 {
		t.Fatalf("an unknown tab: builds %v, shown %d", got, tw.sel.Load())
	}
}
