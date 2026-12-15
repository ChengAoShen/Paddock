package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// The navigation panel of frame.tsx: the page entries (nav_pages.go), the
// project tree (each project's agent forest), and Settings at the bottom.
// On the icon rail the tree is an icon that opens it beside it.

func (a *App) navPanel(c *ui.Context, rail bool) {
	k := Tok(c)
	w := a.Workspace()
	head, _ := splitPath(a.Router.Path())
	width, pad := float32(NavW), float32(10)
	if rail {
		width, pad = RailW, 6
	}
	p := Glass(c, ui.Column(c).Absolute().Left(InsetPx).Top(BarH+InsetPx).Bottom(InsetPx).Width(width).
		Radius(RPanel).Padding(14, pad).Gap(2).ZIndex(1)).Label(T("Main navigation"))
	p.Children(func() {
		// The places stay put; only the projects under the line scroll.
		// In a short window (1000×640) the places scroll too, so the
		// projects keep a few rows (navProjectsMin).
		Scroll(c.Key("places-scroll")).Shrink(1).MinHeight(72).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				a.navPlaces(c, k, rail, head, w) // nav_pages.go
			})
		})
		if w != nil {
			ui.Box(c).Height(1).Shrink(0).Background(k.Hairline).Margin(8, 6, 4, 6)
		}
		projects := ui.Column(c).Grow(1).MinHeight(0).Gap(2)
		if w != nil && !rail {
			projects.MinHeight(navProjectsMin)
		}
		projects.Children(func() {
			if w == nil {
				return
			}
			if rail {
				hot := len(a.needsYou())
				a.railFlyout(c, k, "projects", "folder", T("Projects"), hot, func() { a.projectTree(c, k, w, head) })
				return
			}
			a.projectHead(c, k)
			if !a.nav.closed["s:projects"] {
				navSectionScroll(c.Key("project-scroll")).Children(func() {
					a.projectTree(c, k, w, head)
				})
			}
		})
		a.appUpdateRow(c, k, rail)
		// The bottom holds Devices, on a row of its own, and Settings
		// (SPEC §1, .foot): the Hub's state is no row of its own, it is the
		// red dot on Devices while offline.
		ui.Box(c).Height(1).Shrink(0).Background(k.Hairline).Margin(4, 6, 4, 6)
		n := a.navCountsOf(w)
		dev := NavPageOf("devices")
		// Its right-click menu has no Hide, only the hidden entries and the
		// default.
		devMenu := func(b ui.Element) {
			b.PopoverMenu(func(m *ui.Menu) { a.navMenu(m, a.navSide(), "") }, ContextLook(c))
		}
		a.navItem(c.Key("nav:devices"), k, rail, head, dev.Path, dev.Icon, dev.Title(false), a.navTrail(c, k, "devices", n), n.badge("devices"), devMenu)
		set := NavPageOf("settings")
		a.navItem(c, k, rail, head, set.Path, set.Icon, set.Title(false), nil, 0)
	})
	a.persistNav()
}

// navProjectsMin is the least room the project tree keeps in the
// sidebar: its head and two rows.
const navProjectsMin = 110

// Place the scrollbar in the panel's right padding so scrolling and
// non-scrolling rows have the same width.
func navSectionScroll(c *ui.Context) ui.Element {
	return Scroll(c).MinHeight(36).Shrink(1).Margin(0, -ScrollGutter, 0, -4).PaddingLeft(4)
}

// navItem is a place in the sidebar (.nav): its icon, filled when on, its
// label, and what follows (a badge, a count). On the rail only the icon
// shows, with the badge over its corner.
//
// railBadge navAlert is a red dot over the icon's corner, navWarn an
// orange one, not a number.
// prep, when given, sets the button up before its click is read (the
// sidebar's entries drag so).
func (a *App) navItem(c *ui.Context, k *Tokens, rail bool, head, path, icon, label string, trail func(), railBadge int, prep ...func(ui.Element)) ui.Element {
	on := head == strings.TrimPrefix(path, "/")
	b := ui.ButtonBase(c).Height(34).Padding(0, 10).Gap(10).Radius(RItem).Justify(ui.Start).Label(label)
	for _, f := range prep {
		f(b)
	}
	if rail {
		b.Padding(0).Justify(ui.Center).Tooltip(label)
	}
	if on {
		b.Background(k.AccentSoft).TextColor(k.AccentInk)
	} else {
		b.TextColor(k.Text)
		if b.Hovered() {
			b.Background(k.Hover)
		}
	}
	b.Children(func() {
		var glyph, text ui.Element
		if on {
			glyph = IconFill(c, icon, 16)
		} else {
			glyph = Icon(c, icon, 16)
		}
		if rail {
			if railBadge == navAlert {
				// Over the icon's top right corner (the rail's item is 52
				// wide, its 16-wide icon centered).
				Dot(c, k.Red, 8).Absolute().Top(6).Left(30).Border(1.5, k.SheetBG).PassThrough().Label(T("Hub offline"))
			} else if railBadge == navWarn {
				Dot(c, ToneDot(c, ToneWarn), 8).Absolute().Top(6).Left(30).Border(1.5, k.SheetBG).PassThrough().Label(T("Hub online, pool not answering"))
			} else if railBadge > 0 {
				if path == "/board" {
					badge := ui.ButtonBase(c.Key("rail-attention")).Absolute().Top(1).Right(2).Label(T("Needs your attention · {0}", railBadge))
					badge.Children(func() { Badge(c, railBadge, 15) })
					if badge.Clicked() {
						a.OpenNeedsYou()
					}
				} else {
					Badge(c, railBadge, 15).Absolute().Top(1).Right(2)
				}
			}
		} else {
			text = ui.Text(c, label).SingleLine().Grow(1)
			if on {
				text.FontWeight(600)
			}
		}
		if inspectButton != nil {
			inspectButton(label, b, glyph, text)
		}
		if rail {
			return
		}
		if trail != nil {
			trail()
		}
	})
	if b.Clicked() {
		a.Go(path)
	}
	return b
}

// sectionHead is a collapsible section of the sidebar (projects); collapsed, it shows how many need a look.
func (a *App) sectionHead(c *ui.Context, k *Tokens, key, label string, badge int, extra func()) {
	open := !a.nav.closed[key]
	ui.Row(c).Gap(4).Margin(18, 10, 6, 10).AlignItems(ui.Center).Shrink(0).Children(func() {
		b := ui.ButtonBase(c).Gap(4).TextColor(k.Text3).Label(label).Shrink(0)
		b.Children(func() {
			if open {
				Icon(c, "chevron.down", 10)
			} else {
				Icon(c, "chevron.right", 10)
			}
			ui.Text(c, label).FontSize(FSXs).FontWeight(600).LetterSpacing(0.44)
		})
		if b.Clicked() {
			a.nav.closed[key] = open
		}
		if !open && badge > 0 {
			Badge(c, badge, 16)
		}
		ui.Spacer(c)
		if extra != nil {
			extra()
		}
	})
}

// twisty is the small open/close arrow of a tree row (.tw); nil space
// when the row has no children.
func twisty(c *ui.Context, k *Tokens, has, open bool, label string) bool {
	if !has {
		ui.Box(c).Size(16, 16).Shrink(0)
		return false
	}
	b := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Shrink(0).TextColor(k.Text3).Label(label)
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() {
		if open {
			Icon(c, "chevron.down", 10)
		} else {
			Icon(c, "chevron.right", 10)
		}
	})
	return b.Clicked()
}

// railFlyout is an icon of the rail opening a panel beside it.
func (a *App) railFlyout(c *ui.Context, k *Tokens, id, icon, label string, badge int, content func()) {
	open := a.nav.flyout == id
	b := ui.ButtonBase(c).Height(34).Radius(RItem).Center().Label(label).Tooltip(label)
	if open {
		b.Background(k.AccentSoft).TextColor(k.AccentInk)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		if open {
			IconFill(c, icon, 16)
		} else {
			Icon(c, icon, 16)
		}
		if badge > 0 {
			Badge(c, badge, 15).Absolute().Top(1).Right(2)
		}
	})
	if b.Clicked() {
		if open {
			a.nav.flyout = ""
		} else {
			a.nav.flyout = id
		}
	}
	shown := a.nav.flyout == id
	ui.PopoverBase(c, b, &shown, func(panel ui.Element) {
		// Beside the icon, clear of the rail's panel (frame.tsx .sidefly).
		panel.AttachTo(b, ui.AnchorTopRight, ui.AnchorTopLeft).Margin(-8, 0, 0, 6+InsetPx+2)
		Glass(c, panel.Width(280).MaxHeight(420).Padding(10, 8).Radius(RPanel).Gap(2)).Background(k.SheetBG.Alpha(.96)).Children(func() {
			if id == "projects" {
				a.projectHead(c, k)
				if a.nav.closed["s:projects"] {
					return
				}
			} else {
				SectLabel(c, label).Padding(0, 6, 6, 6)
			}
			Scroll(c).Shrink(1).Children(func() { ui.Column(c).Gap(2).Children(content) })
		})
	})
	if !shown && open {
		a.nav.flyout = ""
	}
}

// Keep shortcuts available in the command palette alongside the sidebar destinations.
func init() {
	type pg = struct{ head, icon, path string }
	// The plan's rules are its second tab (/plan?tab=rules); the browser is
	// inside Extensions.
	palettePages = append(palettePages, pg{"home", "grid_view", ""}, pg{"plan", "schedule", ""}, pg{"quotas", "gauge", ""}, pg{"browser", "globe", "/library/browser"})
}
