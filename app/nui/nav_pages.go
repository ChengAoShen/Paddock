package nui

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The sidebar's page entries (navlayout.go keeps their arrangement): two
// groups under small labels, Work and Resources (SPEC-界面 §1), and
// Devices on a row of its own above Settings. Every grouped entry drags
// within its group to reorder; a drop on the other group is not taken.
// The right-click menu hides an entry, brings hidden ones back and
// restores the default. Devices carries the Hub's offline dot and does
// not hide.
//
// navPages is the one table of the pages' names and icons: the sidebar,
// the phone's tabs (app/phone.go) and the phone's Me rows read it.

// NavPage is a page entry: its id, route, icon and English label (T
// translates it). Short is the phone tab's shorter name, when it has one.
// A tab's icon is an SF Symbol's name too (iOS draws the tab's own),
// which iconNames maps to the same Material symbol.
type NavPage struct {
	ID, Path, Icon, Label, Short string
}

// Title is the entry's name, translated; on a phone tab its short one.
func (n NavPage) Title(tab bool) string {
	if tab && n.Short != "" {
		return T(n.Short)
	}
	return T(n.Label)
}

var navPages = []NavPage{
	{ID: "home", Path: "/home", Icon: "square.grid.2x2", Label: "Overview"},
	// The report page (汇报): what the agents did, without opening a
	// conversation (pages/reports).
	{ID: "reports", Path: "/reports", Icon: "checkmark.circle", Label: "Reports"},
	{ID: "board", Path: "/board", Icon: "point.3.connected.trianglepath.dotted", Label: "Team board", Short: "Board"},
	{ID: "sessions", Path: "/sessions", Icon: "bubble.left.and.bubble.right", Label: "Conversations"},
	// The plan (SPEC §5): the id stays "schedule", as stored layouts name
	// it; the page is /plan.
	{ID: "schedule", Path: "/plan", Icon: "calendar", Label: "Plan"},
	{ID: "deliverables", Path: "/deliverables", Icon: "photo.on.rectangle", Label: "Deliverables"},
	{ID: "quotas", Path: "/quotas", Icon: "gauge", Label: "Quotas"},
	{ID: "routing", Path: "/routing", Icon: "routes", Label: "Routing"},
	{ID: "agents", Path: "/agents", Icon: "terminal", Label: "Agent programs"},
	{ID: "library", Path: "/library", Icon: "books.vertical", Label: "Extensions"},
	{ID: "devices", Path: "/devices", Icon: "laptopcomputer.and.iphone", Label: "Devices"},
	{ID: "settings", Path: "/settings", Icon: "gearshape", Label: "Settings"},
	{ID: "me", Path: "/me", Icon: "person.crop.circle", Label: "Me"},
}

// NavPageOf is the entry id names (the zero NavPage for none).
func NavPageOf(id string) NavPage {
	for _, n := range navPages {
		if n.ID == id {
			return n
		}
	}
	return NavPage{}
}

// PhoneTabs are the phone's four tabs, in order (SPEC §9): results are
// read more often on a phone than the plan, which is a row of Me.
// Conversations are reached from the Board.
var PhoneTabs = []string{"home", "board", "reports", "me"}

// PhoneTabOf is the tab, by its place in PhoneTabs, that path belongs to:
// a tab's own page, the Board for a conversation and the list of them, Me
// for the rest. A push or a link opens its page there.
func PhoneTabOf(path string) int {
	head, _ := splitPath(path)
	for i, id := range PhoneTabs {
		if NavPageOf(id).Path == "/"+head {
			return i
		}
	}
	if head == "session" || head == "sessions" {
		return slices.Index(PhoneTabs, "board")
	}
	return slices.Index(PhoneTabs, "me")
}

// PhoneMeRows are the Me tab's rows: the sidebar's entries the tabs do not
// show, in the sidebar's default order, in two groups (the rest of Work,
// then Resources), then Devices and Settings.
func PhoneMeRows() (work, res, end []string) {
	d := DefaultNav()
	for _, id := range d.Work {
		if !slices.Contains(PhoneTabs, id) && id != "sessions" { // sessions: from the Board
			work = append(work, id)
		}
	}
	return work, d.Res, []string{"devices", "settings"}
}

// navDrag is the value a sidebar entry drags (its id): typed apart from
// the project tree's rows, so neither drops into the other.
type navDrag string

// navCounts are the numbers the entries carry.
type navCounts struct {
	attention, inbox, sessions, machines int
	// hubOff: the Hub does not answer; Devices shows a red dot.
	// poolOff: the Hub answers but its pool (the gateway) does not, so
	// every request fails; Devices shows an orange dot.
	hubOff, poolOff bool
}

// navCounts reads them, followed.
func (a *App) navCounts() navCounts {
	var n navCounts
	n.inbox = a.InboxCount()
	w := a.Workspace()
	if w == nil {
		return n
	}
	n.attention = client.NeedsYouOf(w)
	for _, ag := range w.Agents {
		if ag.Role != client.RoleSubagent && !IsHistory(ag) {
			n.sessions++
		}
	}
	n.machines = machineWarnings(w)
	n.hubOff = !w.Hub.Online
	n.poolOff = w.Hub.Online && !w.Hub.Gateway
	return n
}

// badge is what an entry shows on the rail: a count, or navAlert for the
// red dot.
func (n navCounts) badge(id string) int {
	switch id {
	case "board":
		return n.attention
	case "sessions":
		return n.inbox
	case "devices":
		if n.hubOff {
			return navAlert
		}
		if n.poolOff {
			return navWarn
		}
		return n.machines
	}
	return 0
}

// navAlert is a rail badge that is a red dot, not a number: the Hub is
// offline.
const navAlert = -1

// navWarn is a rail badge that is an orange dot: the Hub answers, its
// pool does not.
const navWarn = -2

// navSide is the arrangement this device kind shows.
func (a *App) navSide() NavSet {
	l := ParseNavLayout(a.Settings().NavLayout)
	return (*l.Side(a.Platform().Phone)).Effective()
}

// saveNavSide stores this device kind's arrangement (nil: the default).
func (a *App) saveNavSide(s *NavSet) {
	phone := a.Platform().Phone
	a.SaveSettings(func(set *Settings) {
		l := ParseNavLayout(set.NavLayout)
		*l.Side(phone) = s
		set.NavLayout = l.String()
	})
}

// navPlaces are the page entries: Work, then Resources.
func (a *App) navPlaces(rail bool, counts *ui.Memo[navCounts]) {
	k := Tok()
	set := ui.NewMemoFunc(a.navSide, func(x, y NavSet) bool {
		return slices.Equal(x.Work, y.Work) && slices.Equal(x.Res, y.Res) && slices.Equal(x.Hidden, y.Hidden)
	})
	move := func(from string, res bool, before string) {
		if next, ok := set.Peek().MoveNav(from, res, before); ok {
			a.saveNavSide(&next)
		}
	}
	// takes has el take an entry of its group dropped on it, before the
	// entry before ("": at the end); over tells it where it would land.
	takes := func(el ui.Element, res bool, before string, over *ui.Signal[bool]) {
		el.OnDragOver(func(from navDrag, in bool) { over.Set(in && set.Peek().InRes(string(from)) == res) }).
			OnDrop(func(from navDrag, _ ui.Point) {
				over.Set(false)
				if string(from) != before {
					move(string(from), res, before)
				}
			})
	}
	group := func(res bool, label string, ids func(NavSet) []string) {
		switch {
		case rail && res:
			ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(k.Hairline), style.Margin(6, 8))
		case !rail:
			// .sgrp: small faint text; the second one 10 below the first's
			// last entry. Its right-click menu reaches the hidden entries
			// even when a whole group is hidden.
			l := ui.Row().Style(style.Height(22), style.Padding(0, 10), style.Align(style.Center), style.NoShrink(true)).Label(label) // a whole height: the rows under it stay on whole pixels
			if res {
				l.Style(style.Margin(10, 0, 0, 0))
			}
			ContextMenu(l, func(m *Menu) { a.navMenu(m, "") }).Children(func() {
				ui.Text(label).Style(style.FontSize(FSXs), style.TextColor(k.Text3))
			})
		}
		ui.For(func() []string { v := set.Get(); return v.Visible(ids(v)) }, func(id string) string { return id }, func(id string) {
			b := ContextMenu(a.navItem(rail, NavPageOf(id), counts), func(m *Menu) { a.navMenu(m, id) })
			if rail {
				return
			}
			over, dragged := ui.NewSignal(false), ui.NewSignal(false)
			b.Drag(navDrag(id)).OnDragging(func(on bool) { dragged.Set(on); a.nav.pageDrag.Set(on) }).
				Style(style.When(dragged, style.Opacity(.5)), style.When(over, style.Shadow(style.BoxShadow{Y: -2, Color: k.Accent})))
			takes(b, res, id, over)
		})
		if rail {
			return
		}
		ui.Show(a.nav.pageDrag, func() {
			// After the group's last entry. It takes no room (its height and
			// the column's gap of 2 are given back above it, over the last
			// row's foot): showing it mid-drag must not push the rows below
			// down, or the row under the pointer changes.
			over := ui.NewSignal(false)
			takes(ui.Box().Style(style.Height(8), style.Margin(-10, 0, 0, 0), style.Radius(2), style.When(over, style.Background(k.Accent))), res, "", over)
		})
	}
	group(false, T("Work"), func(v NavSet) []string { return v.Work })
	group(true, T("Resources"), func(v NavSet) []string { return v.Res })
}

// navTrail is what follows an entry's label: the counts, and on Devices
// the Hub's red dot while it is offline, an orange one while it answers
// but its pool does not (nothing while both answer).
func (a *App) navTrail(id string, counts *ui.Memo[navCounts]) {
	k := Tok()
	tip := func(word string, n func(navCounts) int) func() string {
		return func() string { return T(word, n(counts.Get())) }
	}
	switch id {
	case "sessions":
		inbox := func(n navCounts) int { return n.inbox }
		ui.Show(func() bool { return counts.Get().inbox > 0 }, func() {
			Badge(func() int { return counts.Get().inbox }, 18).Tooltip(tip("Needs your attention · {0}", inbox))
		}, func() {
			Count(func() int { return counts.Get().sessions })
		})
	case "board":
		attention := func(n navCounts) int { return n.attention }
		ui.Show(func() bool { return counts.Get().attention > 0 }, func() {
			ui.ButtonBase().Label(tip("Needs your attention · {0}", attention)).
				Children(func() { Badge(func() int { return counts.Get().attention }, 18) }).OnClick(a.OpenNeedsYou)
		})
	case "devices":
		ui.DynamicOn(func() int { return counts.Get().badge("devices") }, func(n int) {
			switch {
			case n == navAlert:
				Dot(k.Red, 8).Style(style.Margin(0, 5)).Label(T("Hub offline")).Tooltip(T("Hub offline"))
			case n == navWarn:
				Dot(ToneDot(ToneWarn), 8).Style(style.Margin(0, 5)).Label(T("Hub online, pool not answering")).Tooltip(T("Hub online, pool not answering"))
			case n > 0:
				Badge(n, 18).Tooltip(T("{0} machines offline or failing", n))
			}
		})
	}
}

// railBadge is an entry's mark over its icon's corner on the rail: a
// count, a red dot (navAlert), an orange one (navWarn). The rail's item is
// 52 wide, its 16-wide icon centered.
func (a *App) railBadge(id string, counts *ui.Memo[navCounts]) {
	k := Tok()
	corner := style.Of(style.Position(style.Absolute), style.Top(1), style.Right(2))
	dot := func(c style.Color, label string) {
		Dot(c, 8).Style(style.Position(style.Absolute), style.Top(6), style.Left(30), style.BorderWidth(1.5), style.BorderColor(k.SheetBG)).PassThrough(true).Label(label)
	}
	ui.DynamicOn(func() int { return counts.Get().badge(id) }, func(n int) {
		switch {
		case n == navAlert:
			dot(k.Red, T("Hub offline"))
		case n == navWarn:
			dot(ToneDot(ToneWarn), T("Hub online, pool not answering"))
		case n > 0 && id == "board":
			ui.ButtonBase().Style(corner).Label(T("Needs your attention · {0}", n)).Children(func() { Badge(n, 15) }).OnClick(a.OpenNeedsYou)
		case n > 0:
			Badge(n, 15).Style(corner)
		}
	})
}

// navMenu is the right-click menu of an entry (id) or of a group's label
// (id ""): hide the entry, bring hidden ones back, restore the default.
func (a *App) navMenu(m *Menu, id string) {
	set := a.navSide()
	put := func(next NavSet) func() { return func() { a.saveNavSide(&next) } }
	if id != "" {
		m.Item(T("Hide from sidebar")).OnClick(put(set.Hide(id)))
	}
	if hidden := set.HiddenShown(); len(hidden) > 0 {
		m.Submenu(T("Show hidden ({0})", len(hidden)), func(m *Menu) {
			for _, h := range hidden {
				m.Item(NavPageOf(h).Title(false)).OnClick(put(set.Unhide(h)))
			}
			if len(hidden) > 1 {
				m.Separator()
				m.Item(T("Show all")).OnClick(put(set.Unhide("")))
			}
		})
	}
	m.Item(T("Restore default")).OnClick(func() { a.saveNavSide(nil) })
}
