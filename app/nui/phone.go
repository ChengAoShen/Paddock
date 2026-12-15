package nui

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// Phones: the system's tab bar is the shell's (app/phone.go, a window per
// tab); each tab's window shows PhoneView of its root page, with a router
// of its own. Pages see Page.Phone and lay out for a narrow screen:
// a large title, rows at least 44 high, sheets instead of menus.

// phoneRoots are the pages a tab opens on, or reaches without a back bar
// (main.tsx phoneRoots): the five tabs' pages; the pages under Me show
// a way back to it.
var phoneRoots = map[string]bool{"board": true, "home": true, "plan": true, "sessions": true, "me": true, "session": true,
	"onboarding": true}

type phoneScrollState struct {
	scroll ui.ScrollState
	title  string
}

// PhoneMaxWidth is the widest a phone page's column grows: on an iPad's
// screen the page stays a readable column in the middle; on a phone
// (under this wide) it changes nothing.
const PhoneMaxWidth = 760

// PhoneView is the content of a phone tab's window, starting at path
// ("/board", "/sessions", "/quotas", "/me").
func (a *App) PhoneView(path string) func(c *ui.Context) { return a.PhoneViewBar(path, nil) }

// PhoneViewBar is PhoneView in a window whose navigation bar is the
// system's: the bar shows the page's title and the back button (the
// router's pages are the system's stack of screens), so the pages show
// neither, and setBar is told the buttons the page shown puts at the
// bar's end, each time they change.
func (a *App) PhoneViewBar(path string, setBar func([]BarAction)) func(c *ui.Context) {
	return a.PhoneViewTab(path, setBar, nil)
}

// PhoneViewTab is PhoneViewBar in a tab of the phone's tab bar: shown
// says whether the tab is the one chosen (nil: always), for the drawings
// that move by themselves to stop while it is not (ViewShown).
func (a *App) PhoneViewTab(path string, setBar func([]BarAction), shown func() bool) func(c *ui.Context) {
	router := ui.NewRouter(path)
	router.Transition = ui.TransitionNone
	router.SystemStack = true
	root, _ := splitPath(path)
	sent := ""
	return func(c *ui.Context) {
		buildingShown = shown
		a.tabRouter = router // App.Go opens pages in this tab
		a.syncEvents()
		a.applyTheme(c)
		phoneMenus = true
		k := Tok(c)
		c.Root().Background(k.SheetBG)
		// The system's bar has the title and the back button where it
		// shows the router's pages as its stack.
		sys := router.InSystemStack(c)
		var actions []BarAction
		var bar *[]BarAction
		if sys {
			bar = &actions
		}
		ui.Column(c).Fill().Children(func() {
			router.View(c, func(r *ui.Route) {
				head, _ := splitPath(r.Path())
				if d, ok := Lookup(head); ok && d.PhoneScreen {
					a.buildPageBar(c, r, router, true, bar)
					return
				}
				// Under the floating tab bar the page fades into the
				// background, as the system's scroll edge does, rather than
				// showing rows cut off through the glass.
				// And under the bar above (the status bar, the system's
				// title) nothing of the page shows: rows scrolled up went
				// through the board's large title. Below it they fade.
				if top, _, _, _ := c.SafeArea(); top > 0 {
					defer func() {
						ui.Box(c).Absolute().Left(0).Right(0).Top(-top).Height(top).PassThrough().Background(k.SheetBG)
						ui.Box(c).Absolute().Left(0).Right(0).Top(0).Height(18).PassThrough().
							Material(glass.ScrollEdge{Background: k.SheetBG})
					}()
				}
				if _, _, sb, _ := c.SafeArea(); sb > 0 {
					defer func() {
						ui.Box(c).Absolute().Left(0).Right(0).Bottom(-sb).Height(sb + 18).PassThrough().
							Material(glass.ScrollEdge{Bottom: true, Background: k.SheetBG})
					}()
				}
				sc := Scroll(c).Grow(1)
				ps := ui.Local(sc, "phone-scroll:"+r.Path(), func() phoneScrollState { return phoneScrollState{} })
				sc.TrackScroll(&ps.scroll)
				sc.Children(func() {
					ui.Column(c).Padding(8, 16-ScrollGutter, 24, 16).Gap(8).FillWidth().MaxWidth(PhoneMaxWidth).AlignSelf(ui.Center).Children(func() {
						if !sys && (head != root && !phoneRoots[head] || router.CanGoBack()) {
							b := ui.ButtonBase(c).Height(36).Gap(2).Justify(ui.Start).TextColor(k.AccentInk).Label(T("Back"))
							b.Children(func() {
								Icon(c, "chevron.left", 18)
								ui.Text(c, T("Back")).FontSize(16)
							})
							if b.Clicked() {
								router.Back()
							}
						}
						if head != "onboarding" {
							a.updatingMark(c)
						}
						if head != "board" { // the board says it among its notices
							a.hubNotice(c)
						}
						// The sample on a phone says so on every page, as the
						// desktop's top bar does.
						a.leadChip = nil
						if w := a.Workspace(); w != nil && w.Source == "mock" && head != "onboarding" && !a.Platform().NoSampleChip {
							chip := func(c *ui.Context) {
								b := ui.ButtonBase(c).Height(26).Padding(0, 12).Gap(6).Radius(13).Background(k.AccentSoft).
									Label(T("Sample workspace"))
								b.Children(func() {
									Icon(c, "sparkle", 13).TextColor(k.AccentInk)
									ui.Text(c, T("Sample workspace")).FontSize(FSSm).FontWeight(600).TextColor(k.AccentInk).SingleLine()
								})
								if b.Clicked() && head != "me" {
									router.Push("/me")
								}
							}
							if d, ok := Lookup(head); ok && d.PhoneLeadRow && r.Path() == "/"+head {
								a.leadChip = chip
							} else {
								ui.Row(c).Padding(4, 0, 0, 0).Children(func() { chip(c) })
							}
						}
						a.buildPageBarTitle(c, r, router, true, bar, &ps.title)
					})
				})
				// Collapsible large title: once the user scrolls past the inline
				// large title (Y > 44) without a native system bar, show a compact
				// sticky header bar with the collapsed title.
				if !sys && ps.scroll.Y > 44 && ps.title != "" {
					ui.Row(c.Key("collapsed-title")).Absolute().Top(0).Left(0).Right(0).Height(40).
						Padding(0, 16).Gap(8).AlignItems(ui.Center).Background(k.SheetBG).
						BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
						if head != root && !phoneRoots[head] || router.CanGoBack() {
							b := ui.ButtonBase(c).Height(32).Gap(2).TextColor(k.AccentInk).Label(T("Back"))
							b.Children(func() {
								Icon(c, "chevron.left", 16)
								ui.Text(c, T("Back")).FontSize(14)
							})
							if b.Clicked() {
								router.Back()
							}
						}
						ui.Text(c, ps.title).FontSize(16).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).TextAlign(ui.Center)
					})
				}
			})
		})
		if sys && setBar != nil {
			sig := "|"
			for _, b := range actions {
				sig += b.Title + "\x00" + b.Symbol + "|"
			}
			if sig != sent {
				sent = sig
				setBar(actions)
			}
		}
		a.newMenuLayer(c, router, true)
		a.overlays(c, false)
	}
}
