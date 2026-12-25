package nui

import (
	"maps"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The navigation panel: the page entries (nav_pages.go), the project tree
// (nav_rows.go), and Devices and Settings at the bottom. On the icon rail
// the tree is an icon that opens it beside it.

// navState is the sidebar's: collapsed to the rail (the person's choice
// at S and W), expanded in a narrow window (overlay: N, or C, where it is
// hidden or the rail until asked for; it stands beside the page like any
// other), and which rows are open.
type navState struct {
	collapsed, overlay *ui.Signal[bool]
	bp                 *ui.Signal[BP]
	// folds are the rows the person (or autoOpen) opened, true, or closed,
	// false: sections ("s:projects"), projects ("p:<id>"), agents
	// ("a:<id>") and finished members ("f:<id>"). Sections and projects
	// are open until closed, the others closed until opened.
	folds    *ui.Signal[map[string]bool]
	flyout   *ui.Signal[bool]     // the rail's projects
	pageDrag *ui.Signal[bool]     // a page entry is being dragged
	filter   *ui.Signal[string]   // the tree's filter
	search   *ui.Signal[bool]     // its box is open
	crumb    *ui.Signal[string]   // the top bar's path part whose list is open
	overTree *ui.Signal[bool]     // the pointer is over the tree: its order holds still
	order    map[string]rowOrder  // where each project and team sorts (placed)
	revealed string               // the route whose row the tree last scrolled to
	tree     treeMemo             // the agent tree of the last workspace
	welcome  func() bool          // the welcome shows: it has no sidebar (desktop)
	input    *ui.TextInputElement // the filter's box, while it is open
}

func (n *navState) init() {
	n.welcome = func() bool { return false }
	n.collapsed, n.overlay = ui.NewSignal(false), ui.NewSignal(false)
	n.bp = ui.NewSignal(BPW).OwnedWrite() // its first value is known as the window is made
	n.folds = ui.NewSignalFunc(map[string]bool{}, maps.Equal[map[string]bool])
	n.flyout, n.pageDrag, n.search, n.overTree = ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	n.filter, n.crumb = ui.NewSignal(""), ui.NewSignal("")
	n.order = map[string]rowOrder{}
}

func (n *navState) closed(key string) bool { open, ok := n.folds.Get()[key]; return ok && !open }
func (n *navState) opened(key string) bool { return n.folds.Get()[key] }

func (n *navState) setFolds(change func(f map[string]bool)) {
	f := maps.Clone(n.folds.Peek())
	change(f)
	n.folds.Set(f)
}

func (n *navState) setFold(key string, open bool) {
	n.setFolds(func(f map[string]bool) { f[key] = open })
}

// hidden, rail: how the sidebar stands now.
func (n *navState) hidden() bool { return n.welcome() || n.bp.Get() == BPN && !n.overlay.Get() }
func (n *navState) rail() bool {
	if bp := n.bp.Get(); bp >= BPS {
		return n.collapsed.Get()
	} else {
		return bp == BPC && !n.overlay.Get()
	}
}

// left is where the stage starts. Expanded, the sidebar is the same at
// every width: beside the page, which gives it the room.
func (n *navState) left() float32 {
	switch {
	case n.hidden():
		return InsetPx
	case n.rail():
		return InsetPx + RailW + InsetPx
	}
	return InsetPx + NavW + InsetPx
}

// ToggleNav collapses the sidebar to the rail or expands it (⌥⌘S).
func (a *App) ToggleNav() {
	if a.nav.bp.Peek() <= BPC {
		flip(a.nav.overlay)
	} else {
		flip(a.nav.collapsed)
	}
}

// FilterTree shows the sidebar, its projects open, and puts the focus in
// the tree's filter box (⌘⇧F).
func (a *App) FilterTree() {
	if a.nav.bp.Peek() <= BPC {
		a.nav.overlay.Set(true)
	} else {
		a.nav.collapsed.Set(false)
	}
	a.nav.setFold("s:projects", true)
	a.nav.openSearch()
}

// openSearch opens the tree's filter box and gives it the focus.
func (n *navState) openSearch() {
	n.search.Set(true)
	ui.Flush() // the box is made now
	if n.input != nil {
		n.input.Focus()
	}
}

// navPad is the room between the sidebar's edges and its rows.
const navPad = 10

func (a *App) navPanel(rail bool) {
	k := Tok()
	width, pad := float32(NavW), float32(navPad)
	if rail {
		width, pad = RailW, 6
	}
	loaded := func() bool { return a.Workspace() != nil }
	Glass(ui.Column().Style(s.Position(s.Absolute), s.Left(InsetPx), s.Top(BarH+InsetPx), s.Bottom(InsetPx), s.Width(width), s.Radius(RPanel), s.Padding(14, pad), s.Gap(2), s.ZIndex(1))).Label(T("Main navigation")).Children(func() {
		counts := ui.NewMemo(a.navCounts)
		// The places stay put; only the projects under the line scroll.
		// In a short window (1000×640) the places scroll too, so the
		// projects keep a few rows (navProjectsMin).
		Scroll().Style(s.Shrink(1), s.MinHeight(72)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() { a.navPlaces(rail, counts) })
		})
		ui.Show(loaded, func() {
			ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(k.Hairline), s.Margin(8, 6, 4, 6))
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(2), s.When(func() bool { return loaded() && !rail }, s.MinHeight(navProjectsMin))).Children(func() {
			ui.Show(loaded, func() {
				if rail {
					a.railProjects()
					return
				}
				a.projectHead()
				ui.Show(func() bool { return !a.nav.closed("s:projects") }, func() {
					// The bar is in the panel's right padding, so that rows
					// that scroll and rows that do not are as wide.
					Scroll().Style(s.MinHeight(36), s.Shrink(1), s.Margin(0, -ScrollGutter, 0, -4), s.Padding(0, ScrollGutter, 0, 4)).Children(a.projectTree)
					a.allConversations()
				})
			})
		})
		a.appUpdateRow(rail)
		// The bottom holds Devices, on a row of its own, and Settings
		// (SPEC §1, .foot): the Hub's state is no row of its own, it is the
		// red dot on Devices while offline.
		ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(k.Hairline), s.Margin(4, 6, 4, 6))
		// Its right-click menu has no Hide, only the hidden entries and the
		// default.
		ContextMenu(a.navItem(rail, NavPageOf("devices"), counts), func(m *Menu) { a.navMenu(m, "") })
		a.navItem(rail, NavPageOf("settings"), counts)
	})
	ui.Watch(func() navSaved { return a.nav.saved() }, func(m, _ navSaved) { a.SavePref("nav", m.memory()) })
}

// navProjectsMin is the least room the project tree keeps in the
// sidebar: its head, two rows and the way to every conversation.
const navProjectsMin = 140

// navItem is a place in the sidebar (.nav): its icon, filled when on, its
// label, and what follows (a badge, a count). On the rail only the icon
// shows, with the badge over its corner.
func (a *App) navItem(rail bool, pg NavPage, counts *ui.Memo[navCounts]) ui.Element {
	k := Tok()
	label := pg.Title(false)
	on := func() bool { head, _ := splitPath(a.Router.Path()); return head == strings.TrimPrefix(pg.Path, "/") }
	b := ui.ButtonBase().Style(s.Height(34), s.Padding(0, 10), s.Gap(10), s.Radius(RItem), s.Justify(s.Start), s.TextColor(k.Text), s.Hover(s.Background(k.Hover)),
		s.When(on, s.Background(k.AccentSoft), s.TextColor(k.AccentInk), s.FontWeight(600), s.Hover(s.Background(k.AccentSoft)))).Label(label)
	if rail {
		b.Style(s.Padding(0), s.Justify(s.Center)).Tooltip(label)
	}
	b.Children(func() {
		var glyph, text ui.Element
		ui.Show(on, func() { glyph = IconFill(pg.Icon, 16) }, func() { glyph = Icon(pg.Icon, 16) })
		if !rail {
			text = ui.Text(label).Style(s.SingleLine(true), s.Grow(1))
		}
		if InspectButton != nil {
			InspectButton(label, b, glyph, text)
		}
		if rail {
			a.railBadge(pg.ID, counts)
		} else {
			a.navTrail(pg.ID, counts)
		}
	})
	return b.OnClick(func() { a.Go(pg.Path) })
}

// projectHead is the projects' section head: it folds them, and collapsed
// it shows how many need a look; the tree's filter, all the conversations,
// and ＋.
func (a *App) projectHead() {
	k := Tok()
	const key = "s:projects"
	label := T("Projects")
	open := func() bool { return !a.nav.closed(key) }
	ui.Row().Style(s.Gap(4), s.Margin(18, 10, 6, 10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.ButtonBase().Style(s.Gap(4), s.TextColor(k.Text3), s.NoShrink(true)).Label(label).Children(func() {
			Icon(chevron(open), 10)
			ui.Text(label).Style(s.FontSize(FSXs), s.FontWeight(600), s.LetterSpacing(0.44))
		}).OnClick(func() { a.nav.setFold(key, a.nav.closed(key)) })
		hot := ui.NewMemo(func() int { return client.NeedsYouOf(a.Workspace()) })
		ui.Show(func() bool { return !open() && hot.Get() > 0 }, func() { Badge(hot, 16) })
		ui.Spacer()
		ui.Show(open, func() {
			searching := func() bool { return a.nav.search.Get() || a.nav.filter.Get() != "" }
			ui.Show(searching, a.treeFilterBox, func() {
				tip := T("Filter the projects")
				ui.ButtonBase().Style(smallBtn).Label(tip).Tooltip(tip + KeysText(" (⌘⇧F)")).
					Children(func() { Icon("magnifyingglass", 11) }).OnClick(a.nav.openSearch)
			})
		})
		var add ui.Element
		add = ui.ButtonBase().Style(smallBtn).Label(T("New project")).Tooltip(T("New project")).
			Children(func() { ui.Text("＋").Style(s.FontSize(13)) }).OnClick(func() { a.OpenNew(NewAt{Pane: NewProjectPane, Anchor: add.Bounds()}) })
	})
}

// treeFilterBox is the filter in the Projects head's row, before its ＋:
// a magnifying glass that opens, when clicked (or ⌘⇧F), into a box that
// narrows the tree to the rows whose name, program or state holds what is
// typed. Escape clears it; empty and left, it folds back to the glass.
func (a *App) treeFilterBox() {
	k := Tok()
	n := &a.nav
	clear := func() { n.filter.Set(""); n.search.Set(false) }
	ui.Row().Style(s.Height(22), s.Grow(8), s.MinWidth(0), s.Margin(0, 2, 0, 6), s.Padding(0, 2, 0, 6), s.Gap(4), s.Radius(RBtn), s.Background(k.Well)).
		Tooltip(T("Filter the projects") + KeysText(" (⌘⇧F)")).Children(func() {
		Icon("magnifyingglass", 11).Style(s.TextColor(k.Text3))
		in := ui.TextInputBase(n.filter)
		in.Style(s.Grow(1), s.MinWidth(0), s.FontSize(FSXs), s.CaretColor(k.Accent)).Label(T("Filter the projects")).
			OnShortcut(0, ui.KeyEscape, clear).
			OnFocus(func(on bool) {
				if !on && n.filter.Peek() == "" {
					n.search.Set(false)
				}
			})
		n.input = in
		ui.OnCleanup(func() { n.input = nil })
		ui.Show(func() bool { return n.filter.Get() != "" }, func() {
			ui.ButtonBase().Style(smallBtn).Label(T("Clear")).Tooltip(T("Clear") + " (Esc)").Children(func() { Icon("xmark", 9) }).OnClick(clear)
		})
	})
}

// railProjects is the rail's folder, which opens the tree beside it.
func (a *App) railProjects() {
	k := Tok()
	open, label := a.nav.flyout, T("Projects")
	hot := ui.NewMemo(func() int { return client.NeedsYouOf(a.Workspace()) })
	b := ui.ButtonBase().Style(s.Height(34), s.Radius(RItem), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(k.Hover)),
		s.When(open, s.Background(k.AccentSoft), s.TextColor(k.AccentInk), s.Hover(s.Background(k.AccentSoft)))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Show(open, func() { IconFill("folder", 16) }, func() { Icon("folder", 16) })
		ui.Show(func() bool { return hot.Get() > 0 }, func() {
			Badge(hot, 15).Style(s.Position(s.Absolute), s.Top(1), s.Right(2))
		})
	}).OnClick(func() { flip(open) })
	ui.PopoverBase(b, open, func(panel ui.Element) {
		// Beside the icon, clear of the rail's panel (.sidefly).
		Glass(panel.Style(s.Width(280), s.MaxHeight(420), s.Padding(10, 8), s.Radius(RPanel), s.Gap(2))).Style(s.Background(k.SheetBG.Alpha(.96)), s.Y(-8))
		a.projectHead()
		ui.Show(func() bool { return !a.nav.closed("s:projects") }, func() {
			Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(a.projectTree)
			a.allConversations()
		})
	}, ui.Placement{Side: ui.SideRight, Offset: 6 + InsetPx + 2})
	ui.OnCleanup(func() { open.Set(false) })
}

// Keep shortcuts available in the command palette alongside the sidebar destinations.
func init() {
	type pg = struct{ head, icon, path string }
	// The plan's rules are its second tab (/plan?tab=rules); the browser is
	// inside Extensions.
	palettePages = append(palettePages, pg{"home", "grid_view", ""}, pg{"plan", "schedule", ""}, pg{"quotas", "gauge", ""}, pg{"browser", "globe", "/library/browser"})
}
