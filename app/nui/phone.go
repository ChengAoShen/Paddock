package nui

import (
	"github.com/egoist/mygo/ui"
)

// Phones: the system's tab bar is the shell's (app/phone.go, a window per
// tab); each tab's window shows PhoneView of its root page, with a router
// of its own. Pages see Page.Phone and lay out for a narrow screen:
// a large title, rows at least 44 high, sheets instead of menus.

// phoneRoots are the pages a tab opens on, or reaches without a back bar
// (main.tsx phoneRoots).
var phoneRoots = map[string]bool{"board": true, "sessions": true, "quotas": true, "me": true, "session": true,
	"onboarding": true, "new": true, "deliverables": true}

// PhoneView is the content of a phone tab's window, starting at path
// ("/board", "/sessions", "/quotas", "/me").
func (a *App) PhoneView(path string) func(c *ui.Context) {
	router := ui.NewRouter(path)
	router.Transition = ui.TransitionNone
	root, _ := splitPath(path)
	return func(c *ui.Context) {
		a.applyTheme(c)
		k := Tok(c)
		c.Root().Background(k.SheetBG)
		ui.Column(c).Fill().Children(func() {
			router.View(c, func(r *ui.Route) {
				head, _ := splitPath(r.Path())
				if d, ok := Lookup(head); ok && d.PhoneScreen {
					a.buildPage(c, r, router, true)
					return
				}
				Scroll(c).Grow(1).Children(func() {
					ui.Column(c).Padding(8, 16-ScrollGutter, 24, 16).Gap(8).Children(func() {
						if head != root && !phoneRoots[head] || router.CanGoBack() {
							b := ui.ButtonBase(c).Height(36).Gap(2).Justify(ui.Start).TextColor(k.AccentInk).Label(T("Back"))
							b.Children(func() {
								Icon(c, "chevron.left", 18)
								ui.Text(c, T("Back")).FontSize(16)
							})
							if b.Clicked() {
								router.Back()
							}
						}
						// The sample on a phone says so on every page, as the
						// desktop's top bar does.
						if w := a.Workspace(); w != nil && w.Source == "mock" && head != "onboarding" {
							ui.Row(c).Padding(4, 0, 0, 0).Children(func() {
								b := ui.ButtonBase(c).Height(26).Padding(0, 12).Gap(6).Radius(13).Background(k.AccentSoft).
									Label(T("Sample workspace"))
								b.Children(func() {
									Icon(c, "sparkle", 13).TextColor(k.AccentInk)
									ui.Text(c, T("Sample workspace")).FontSize(FSSm).FontWeight(600).TextColor(k.AccentInk).SingleLine()
								})
								if b.Clicked() && head != "me" {
									router.Push("/me")
								}
							})
						}
						a.buildPage(c, r, router, true)
					})
				})
			})
		})
		a.overlays(c)
	}
}
