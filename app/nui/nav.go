package nui

import (
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"strings"
)

// The navigation panel of frame.tsx: the places, the project tree (each
// project's agent forest), the machines, and Settings at the bottom with
// the gateway's dot. On the icon rail the tree and the machines are an
// icon each that opens them beside it.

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
		// The places stay put; only the projects and machines under the
		// line scroll (the whole column scrolled, the places with it).
		ui.Column(c).Gap(2).Shrink(0).Children(func() {
			{
				attention, sessions := 0, 0
				if w != nil {
					attention, _, _, _, _ = client.AttentionCounts(w.Attention)
					for _, ag := range w.Agents {
						if ag.Role != client.RoleSubagent && !IsHistory(ag) {
							sessions++
						}
					}
				}
				a.navItem(c, k, rail, head, "/board", "board", T("Team board"), func() {
					if attention > 0 {
						badge := ui.ButtonBase(c.Key("board-attention")).Label(T("Needs your attention · {0}", attention))
						badge.Children(func() { Badge(c, attention, 18) })
						if badge.Clicked() {
							a.Go("/board?attention=1")
						}
					}
				}, attention)
				inbox := a.InboxCount()
				a.navItem(c, k, rail, head, "/sessions", "bubble", T("Conversations"), func() {
					if inbox > 0 {
						Badge(c, inbox, 18).Tooltip(T("Needs your attention · {0}", inbox))
						return
					}
					Count(c, sessions)
				}, inbox)
				a.navItem(c, k, rail, head, "/rules", "bolt", T("Rules"), nil, 0)
				a.navItem(c, k, rail, head, "/quotas", "chart", T("Subscriptions"), nil, 0)
				a.navItem(c, k, rail, head, "/routing", "routes", T("Routing & groups"), nil, 0)
				a.navItem(c, k, rail, head, "/deliverables", "photo.on.rectangle", T("Deliverables"), nil, 0)
				a.navItem(c, k, rail, head, "/agents", "cpu", T("Agent programs"), nil, 0)
				a.navItem(c, k, rail, head, "/library", "books.vertical", T("Extensions"), nil, 0)
				a.navItem(c, k, rail, head, "/browser", "globe", T("Browser"), nil, 0)
			}
		})
		if w != nil {
			ui.Box(c).Height(1).Shrink(0).Background(k.Hairline).Margin(8, 6, 4, 6)
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(2).Children(func() {
			if w == nil {
				return
			}
			if rail {
				hot := len(a.needsYou())
				a.railFlyout(c, k, "projects", "folder", T("Projects"), hot, func() { a.projectTree(c, k, w, head) })
				a.railFlyout(c, k, "machines", "device", T("Machines"), machineWarnings(w), func() { a.machineRows(c, k, w, false) })
				return
			}
			a.projectHead(c, k)
			projectsOpen := !a.nav.closed["s:projects"]
			if projectsOpen {
				navSectionScroll(c.Key("project-scroll")).Children(func() {
					a.projectTree(c, k, w, head)
				})
			}
			a.sectionHead(c, k, "s:machines", T("Machines"), machineWarnings(w), nil)
			if !a.nav.closed["s:machines"] {
				list := navSectionScroll(c.Key("machine-scroll"))
				if projectsOpen {
					list.MaxHeight(142)
				}
				list.Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						a.machineRows(c, k, w, false)
						add := ui.ButtonBase(c).Height(30).Margin(4, 10).Radius(RItem).Border(1, k.Dash).BorderStyle(ui.BorderDashed).
							Tooltip(T("Add a machine over SSH"))
						add.Children(func() {
							ui.Text(c, "＋ "+T("Add a machine over SSH")).FontSize(FSSm).TextColor(k.Text2).SingleLine()
						})
						if add.Clicked() {
							a.Go("/devices?add=ssh")
						}
					})
				})
			}
		})
		a.appUpdateRow(c, k, rail)
		if rail {
			// The rail: the gear centered as the other icons, the
			// gateway's state a dot on its corner.
			ui.Column(c).Children(func() {
				a.navItem(c, k, rail, head, "/settings", "gearshape", T("Settings"), nil, 0)
				if w != nil {
					a.gatewayDot(c, k, w, true)
				}
			})
		} else {
			// Selected, the highlight spans the row, the gateway's dot
			// included, as a project's row does.
			row := ui.Row(c).Gap(4).Radius(RItem)
			on := head == "settings" && w != nil
			if on {
				row.Background(k.AccentSoft)
			}
			row.Children(func() {
				item := a.navItem(c, k, rail, head, "/settings", "gearshape", T("Settings"), nil, 0).Grow(1)
				if on {
					item.Background(ui.Color{})
				}
				if w != nil {
					a.gatewayDot(c, k, w, false)
				}
			})
		}
	})
	a.persistNav()
}

// Place the scrollbar in the panel's right padding so scrolling and
// non-scrolling rows have the same width.
func navSectionScroll(c *ui.Context) ui.Element {
	return Scroll(c).MinHeight(36).Shrink(1).Margin(0, -ScrollGutter, 0, -4).PaddingLeft(4)
}

// navItem is a place in the sidebar (.nav): its icon, filled when on, its
// label, and what follows (a badge, a count). On the rail only the icon
// shows, with the badge over its corner.
func (a *App) navItem(c *ui.Context, k *Tokens, rail bool, head, path, icon, label string, trail func(), railBadge int) ui.Element {
	on := head == strings.TrimPrefix(path, "/")
	b := ui.ButtonBase(c).Height(34).Padding(0, 10).Gap(10).Radius(RItem).Justify(ui.Start).Label(label)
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
			if railBadge > 0 {
				if path == "/board" {
					badge := ui.ButtonBase(c.Key("rail-attention")).Absolute().Top(1).Right(2).Label(T("Needs your attention · {0}", railBadge))
					badge.Children(func() { Badge(c, railBadge, 15) })
					if badge.Clicked() {
						a.Go("/board?attention=1")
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

// sectionHead is a collapsible section of the sidebar (projects,
// machines); collapsed, it shows how many need a look.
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
