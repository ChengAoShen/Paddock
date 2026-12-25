package nui

import (
	"slices"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Phones: the system's tab bar is the shell's (app/phone.go, a window per
// tab); each tab's window shows PhoneView of its root page, with a router
// of its own. Pages see Page.Phone and lay out for a narrow screen:
// a large title, rows at least 44 high, sheets instead of menus.

// phoneRoots are the pages a tab opens on, or reaches without a back bar
// (main.tsx phoneRoots): the tabs' pages; the pages under Me show a way
// back to it.
var phoneRoots = map[string]bool{"board": true, "home": true, "reports": true, "sessions": true, "me": true, "session": true,
	"onboarding": true}

// PhoneMaxWidth is the widest a phone page's column grows: on an iPad's
// screen the page stays a readable column in the middle; on a phone
// (under this wide) it changes nothing.
const PhoneMaxWidth = 760

// PhoneView is the content of a phone tab's window, starting at path
// ("/board", "/sessions", "/quotas", "/me").
func (a *App) PhoneView(path string) func() { return a.PhoneViewBar(path, nil) }

// PhoneViewBar is PhoneView in a window whose navigation bar is the
// system's: the bar shows the page's title and the back button (the
// router's pages are the system's stack of screens), so the pages show
// neither, and setBar is told the buttons the page shown puts at the
// bar's end, each time they change.
func (a *App) PhoneViewBar(path string, setBar func([]BarAction)) func() {
	return a.PhoneViewTab(path, setBar, nil)
}

// PhoneViewTab is PhoneViewBar in a tab of the phone's tab bar: shown
// says whether the tab is the one chosen (nil: always), for the drawings
// that move by themselves to stop while it is not (ViewShown).
func (a *App) PhoneViewTab(path string, setBar func([]BarAction), shown func() bool) func() {
	router := ui.NewRouter(path)
	router.Transition = ui.PageNone
	router.SystemStack = true
	root, _ := splitPath(path)
	if a.tabs == nil {
		a.tabs = map[string]*ui.Router{}
	}
	a.tabs[path] = router
	return func() {
		if a.tabRouter == nil {
			a.tabRouter = router
		}
		setShown(shown)
		a.Root(func() { a.phoneTab(router, root, setBar) })
	}
}

// TabChosen tells that the phone's tab made for path (PhoneViewTab) is the
// one shown: Go opens pages in it, and dialogs and toasts show there. A
// press in a tab says so too.
func (a *App) TabChosen(path string) {
	if r := a.tabs[path]; r != nil {
		a.tabRouter = r
	}
}

func (a *App) phoneTab(router *ui.Router, root string, setBar func([]BarAction)) {
	c := ui.Current()
	k := Tok()
	c.Root().Style(s.Background(k.SheetBG)).OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress {
			a.tabRouter = router // the tab the person acts in
		}
	})
	safe := c.SafeArea()
	bar := ui.NewSignalFunc([]BarAction(nil), func(x, y []BarAction) bool {
		return slices.EqualFunc(x, y, func(x, y BarAction) bool { return x.Title == y.Title && x.Symbol == y.Symbol })
	}).OwnedWrite()
	size := c.Size()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		router.View(func(r *ui.Route) {
			// The system's bar has the title and the back button where it
			// shows the router's pages as its stack.
			sys := ui.Untrack(router.InSystemStack)
			head, _ := splitPath(r.Path())
			p := a.newPage(r, router, func() float32 { return min(size.Get().Width, PhoneMaxWidth) - 2*PageSide })
			p.Phone, p.SystemBar, p.bar = true, sys, bar
			d, ok := Lookup(head)
			if ok && d.PhoneScreen {
				p.makePage()
				return
			}
			back := func() bool { return !sys && (head != root && !phoneRoots[head] || router.CanGoBack()) }
			if !sys {
				ui.Shortcut(0, ui.KeyEscape, func() {
					if router.CanGoBack() {
						router.Back()
					}
				})
			}
			at := ui.NewScrollState()
			Scroll().TrackScroll(at).Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Padding(8, 16-ScrollGutter, 24, 16), s.Gap(8), s.Width(s.Fill), s.MaxWidth(PhoneMaxWidth), s.AlignSelf(s.Center)).Children(func() {
					ui.Show(back, func() { phoneBack(router, 36, 18, 16) })
					if head != "onboarding" {
						a.updatingMark()
					}
					a.hubNotice()
					// The sample on a phone says so on every page, as the
					// desktop's top bar does.
					sample := func() bool {
						w := a.Workspace()
						return w != nil && w.Source == "mock" && head != "onboarding" && !a.platform.NoSampleChip
					}
					chip := func() {
						ui.Show(sample, func() {
							ui.ButtonBase().Style(s.Height(26), s.Padding(0, 12), s.Gap(6), s.Radius(13), s.Background(k.AccentSoft), s.TextColor(k.AccentInk)).Label(T("Sample workspace")).Children(func() {
								Icon("sparkle", 13)
								ui.Text(T("Sample workspace")).Style(s.FontSize(FSSm), s.FontWeight(600), s.SingleLine(true))
							}).OnClick(func() {
								if head != "me" {
									router.Push("/me")
								}
							})
						})
					}
					if ok && d.PhoneLeadRow && r.Path() == "/"+head {
						p.chip = chip
					} else {
						// Its row too only then: empty, it moved every page of a
						// paired phone down.
						ui.Show(sample, func() { ui.Row().Style(s.Padding(4, 0, 0, 0), s.Align(s.Start)).Children(chip) })
					}
					p.makePage()
				})
			})
			// Under the floating tab bar the page fades into the
			// background, as the system's scroll edge does, rather than
			// showing rows cut off through the glass. And under the bar
			// above (the status bar, the system's title) nothing of the
			// page shows: rows scrolled up went through the board's large
			// title. Below it they fade.
			top, bottom := func() float32 { return safe.Get().Top }, func() float32 { return safe.Get().Bottom }
			ui.Show(func() bool { return top() > 0 }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(func() float32 { return -top() }), s.Height(top), s.Background(k.SheetBG)).PassThrough(true)
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(18)).PassThrough(true).
					Material(glass.ScrollEdge{Background: k.SheetBG})
			})
			ui.Show(func() bool { return bottom() > 0 }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(func() float32 { return -bottom() }), s.Height(func() float32 { return bottom() + 18 })).PassThrough(true).
					Material(glass.ScrollEdge{Bottom: true, Background: k.SheetBG})
			})
			// The large title scrolled past (44) without a system bar shows
			// again, small, in a bar that stays.
			if !sys {
				ui.Show(func() bool { return at.Y() > 44 }, func() {
					ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(40), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.Background(k.SheetBG), s.BorderColor(k.Hairline), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Show(back, func() { phoneBack(router, 32, 16, 14) })
						ui.Text(router.Title).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.TextAlign(s.Center))
					})
				})
			}
		})
	})
	if setBar != nil {
		ui.Watch(func() string { // told as it changes, not at first for none
			sig := ""
			for _, b := range bar.Get() {
				sig += b.Title + "\x00" + b.Symbol + "|"
			}
			return sig
		}, func(sig, was string) {
			if sig != was {
				setBar(bar.Peek())
			}
		})
	}
	if PhoneReports != nil {
		PhoneReports(a)
	}
	a.newMenuLayer(router, true)
	a.overlays(router, false)
}

// PhoneReports keeps the Reports tab's number (set by kit, which reads the
// reports): every tab's window does, for the one shown runs.
var PhoneReports func(a *App)

// phoneBack is a phone page's own way back, where the system shows none.
func phoneBack(router *ui.Router, h, icon, text float32) {
	ui.ButtonBase().Style(s.Height(h), s.Gap(2), s.Justify(s.Start), s.TextColor(tokens.AccentInk), s.FontSize(text)).Label(T("Back")).Children(func() {
		Icon("chevron.left", icon)
		ui.Text(T("Back"))
	}).OnClick(router.Back)
}
