package main

import (
	"slices"
	"testing"

	"paddock/app/nui"
	"paddock/app/shellicons"
)

// The phone has four tabs (SPEC §9): Overview · Board · Reports · Me, with the sidebar's names and icons (one table), in English
// and in Chinese.
func TestPhoneTabs(t *testing.T) {
	want := []string{"/home", "/board", "/reports", "/me"}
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
		if tabs[tabMe].route != "/me" || tabs[tabBoard].route != "/board" || tabs[tabReports].route != "/reports" {
			t.Error("the tab constants point at the wrong tabs")
		}
	}
	nui.SetLang("en")
	if got := phoneTabList()[tabBoard].title; got != "Board" {
		t.Errorf("board tab is %q", got)
	}
	nui.SetLang("zh")
	if got := phoneTabList()[tabReports].title; got != "汇报" {
		t.Errorf("reports tab is %q", got)
	}
	nui.SetLang("en")
}

// A page opened from outside goes to the tab it belongs to: the plan, now a
// row of Me, there; a conversation to the Board.
func TestPhoneTabOf(t *testing.T) {
	for path, want := range map[string]int{"/home": tabOverview, "/board?view=timeline": tabBoard, "/session/a-lead": tabBoard, "/sessions": tabBoard,
		"/reports": tabReports, "/plan?event=e1": tabMe, "/quotas": tabMe, "/me": tabMe, "/settings?section=general": tabMe} {
		if got := nui.PhoneTabOf(path); got != want {
			t.Errorf("%s: tab %d, want %d", path, got, want)
		}
	}
}

// fakeTab is a tab window that counts what runs and paints in it.
type fakeTab struct{ updates, paints int }

func (f *fakeTab) Update(fn func()) { f.updates++; fn() }
func (f *fakeTab) Invalidate()      { f.paints++ }

// A change runs in the window of the tab shown; a tab chosen, by the
// person or by the app, is told to the App and paints again, so that its
// moving drawings go on.
func TestPhoneTabShown(t *testing.T) {
	var tw tabWindows
	var chosen []int
	tw.chosen = func(i int) { chosen = append(chosen, i) }
	fakes := make([]*fakeTab, 4)
	for i := range fakes {
		fakes[i] = &fakeTab{}
		tw.wins = append(tw.wins, fakes[i])
	}
	want := func(what string, w ...fakeTab) {
		t.Helper()
		for i, f := range fakes {
			if *f != w[i] {
				t.Errorf("%s: tab %d is %+v, want %+v", what, i, *f, w[i])
			}
			*f = fakeTab{}
		}
	}
	ran := 0
	tw.update(func() { ran++ })
	want("a change on the first tab", fakeTab{updates: 1}, fakeTab{}, fakeTab{}, fakeTab{})
	tw.show(2)
	want("tab 2 chosen", fakeTab{}, fakeTab{}, fakeTab{paints: 1}, fakeTab{})
	if !tw.isShown(2)() || tw.isShown(0)() {
		t.Error("isShown does not follow the tab shown")
	}
	// a change that chooses another tab (a push opening the Board)
	tw.update(func() { ran++; tw.show(1) })
	want("a change choosing tab 1", fakeTab{}, fakeTab{paints: 1}, fakeTab{updates: 1}, fakeTab{})
	tw.show(9) // no such tab
	want("no such tab", fakeTab{}, fakeTab{}, fakeTab{}, fakeTab{})
	if ran != 2 || !slices.Equal(chosen, []int{2, 1}) {
		t.Errorf("ran %d, chosen %v", ran, chosen)
	}
}
