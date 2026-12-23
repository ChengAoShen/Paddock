package nui

import (
	"slices"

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
	{ID: "reports", Path: "/reports", Icon: "task_alt", Label: "Reports"},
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

// PhoneTabs are the phone's four tabs, in order. Conversations are the
// Board's first view (Teams), not a tab of their own.
var PhoneTabs = []string{"home", "board", "schedule", "me"}

// PhoneMeRows are the Me tab's rows: the sidebar's entries the tabs do not
// show, in the sidebar's default order, in two groups (the rest of Work,
// then Resources), then Devices and Settings.
func PhoneMeRows() (work, res, end []string) {
	d := DefaultNav()
	for _, id := range d.Work {
		if !slices.Contains(PhoneTabs, id) && id != "sessions" { // sessions: the Board's Teams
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

func (a *App) navCountsOf(w *client.Workspace) navCounts {
	var n navCounts
	n.inbox = a.InboxCount()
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
func (a *App) navPlaces(c *ui.Context, k *Tokens, rail bool, head string, w *client.Workspace) {
	set := a.navSide()
	n := a.navCountsOf(w)
	// An entry dragged in the last frame or this one: the drop zones at
	// the groups' ends show for the whole drag.
	dragging := a.nav.pageDrag
	a.nav.pageDrag = false
	move := func(from string, res bool, before string) {
		if next, ok := set.MoveNav(from, res, before); ok {
			a.saveNavSide(&next)
		}
	}
	entry := func(id string, res bool) {
		pg := NavPageOf(id)
		var row ui.Element
		prep := func(b ui.Element) {
			row = b
			b.PopoverMenu(func(m *ui.Menu) { a.navMenu(m, set, id) }, ContextLook(c))
			if !rail {
				b.Drag(navDrag(id))
			}
		}
		a.navItem(c.Key("nav:"+id), k, rail, head, pg.Path, pg.Icon, pg.Title(false), a.navTrail(c, k, id, n), n.badge(id), prep)
		if rail {
			return
		}
		if row.Dragging() {
			a.nav.pageDrag, dragging = true, true
			row.Opacity(.5)
		}
		// Only an entry of the same group shows where it would land.
		if from, over := ui.DragOver[navDrag](row); over && set.InRes(string(from)) == res {
			row.Shadow(0, -2, 0, 0, k.Accent)
		}
		if from, ok := ui.Drop[navDrag](row); ok && string(from) != id {
			move(string(from), res, id)
		}
	}
	group := func(res bool, label string, ids []string) {
		key := "work"
		if res {
			key = "res"
		}
		if rail {
			if res {
				ui.Box(c).Height(1).Shrink(0).Background(k.Hairline).Margin(6, 8)
			}
		} else {
			// .sgrp: small faint text; the second one 10 below the first's
			// last entry. Its right-click menu reaches the hidden entries
			// even when a whole group is hidden.
			l := ui.Row(c.Key("nav:grp-"+key)).Height(22).Padding(0, 10).AlignItems(ui.Center).Shrink(0).Label(label) // a whole height: the rows under it stay on whole pixels
			if res {
				l.MarginTop(10)
			}
			l.PopoverMenu(func(m *ui.Menu) { a.navMenu(m, set, "") }, ContextLook(c))
			l.Children(func() { ui.Text(c, label).FontSize(FSXs).TextColor(k.Text3) })
		}
		for _, id := range ids {
			entry(id, res)
		}
		if !rail && dragging {
			// After the group's last entry. It takes no room (its height and
			// the column's gap of 2 are given back above it, over the last
			// row's foot): showing it mid-drag must not push the rows below
			// down, or the row under the pointer changes.
			z := ui.Box(c.Key("nav:end-" + key)).Height(8).MarginTop(-10).Radius(2)
			if from, over := ui.DragOver[navDrag](z); over && set.InRes(string(from)) == res {
				z.Background(k.Accent)
			}
			if from, ok := ui.Drop[navDrag](z); ok {
				move(string(from), res, "")
			}
		}
	}
	group(false, T("Work"), set.Visible(set.Work))
	group(true, T("Resources"), set.Visible(set.Res))
}

// navTrail is what follows an entry's label: the counts, and on Devices
// the Hub's red dot while it is offline, an orange one while it answers
// but its pool does not (nothing while both answer).
func (a *App) navTrail(c *ui.Context, k *Tokens, id string, n navCounts) func() {
	switch id {
	case "sessions":
		return func() {
			if n.inbox > 0 {
				Badge(c, n.inbox, 18).Tooltip(T("Needs your attention · {0}", n.inbox))
				return
			}
			Count(c, n.sessions)
		}
	case "board":
		return func() {
			if n.attention > 0 {
				badge := ui.ButtonBase(c.Key("board-attention")).Label(T("Needs your attention · {0}", n.attention))
				badge.Children(func() { Badge(c, n.attention, 18) })
				if badge.Clicked() {
					a.OpenNeedsYou()
				}
			}
		}
	case "devices":
		return func() {
			switch {
			case n.hubOff:
				Dot(c, k.Red, 8).Margin(0, 5).Label(T("Hub offline")).Tooltip(T("Hub offline"))
			case n.poolOff:
				Dot(c, ToneDot(c, ToneWarn), 8).Margin(0, 5).Label(T("Hub online, pool not answering")).Tooltip(T("Hub online, pool not answering"))
			case n.machines > 0:
				Badge(c, n.machines, 18).Tooltip(T("{0} machines offline or failing", n.machines))
			}
		}
	}
	return nil
}

// navMenu is the right-click menu of an entry (id) or of a group's label
// (id ""): hide the entry, bring hidden ones back, restore the default.
func (a *App) navMenu(m *ui.Menu, set NavSet, id string) {
	if id != "" {
		if m.Item(T("Hide from sidebar")).Chosen() {
			next := set.Hide(id)
			a.saveNavSide(&next)
		}
	}
	if hidden := set.HiddenShown(); len(hidden) > 0 {
		m.Submenu(T("Show hidden ({0})", len(hidden)), func(m *ui.Menu) {
			for _, h := range hidden {
				if m.Item(NavPageOf(h).Title(false)).Chosen() {
					next := set.Unhide(h)
					a.saveNavSide(&next)
				}
			}
			if len(hidden) > 1 {
				m.Separator()
				if m.Item(T("Show all")).Chosen() {
					next := set.Unhide("")
					a.saveNavSide(&next)
				}
			}
		})
	}
	if m.Item(T("Restore default")).Chosen() {
		a.saveNavSide(nil)
	}
}

// PhoneConversations draws the phone's conversations (the Secretary Bot,
// the Inbox, search and the tree of projects, teams and members) without
// a title of their own: the Board's Teams view. Set by the conversations
// page.
var PhoneConversations func(c *ui.Context, p *Page)
