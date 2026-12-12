package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The sidebar's page entries (navlayout.go keeps their arrangement): the
// pinned group, then "⋯ More", which opens in place (on the rail, a
// menu). Every entry drags: within the pinned group to reorder, onto
// More or its rows to tuck it away, out of More to pin it. The right-click
// menu does the same for those who do not drag.

// navPage is a sidebar entry: its route, icon and label.
type navPage struct {
	path, icon string
	label      func() string
}

func navPageOf(id string) navPage {
	switch id {
	case "home":
		return navPage{"/home", "grid_view", func() string { return T("Overview") }}
	case "board":
		return navPage{"/board", "board", func() string { return T("Team board") }}
	case "sessions":
		return navPage{"/sessions", "bubble", func() string { return T("Conversations") }}
	case "schedule":
		return navPage{"/schedule", "schedule", func() string { return T("Schedule") }}
	case "deliverables":
		return navPage{"/deliverables", "photo.on.rectangle", func() string { return T("Deliverables") }}
	case "routing":
		return navPage{"/routing", "routes", func() string { return T("Quotas & Routing") }}
	case "library":
		return navPage{"/library", "books.vertical", func() string { return T("Extensions") }}
	case "rules":
		return navPage{"/rules", "bolt", func() string { return T("Rules") }}
	case "devices":
		return navPage{"/devices", "device", func() string { return T("Devices") }}
	case "agents":
		return navPage{"/agents", "cpu", func() string { return T("Agent programs") }}
	case "browser":
		return navPage{"/browser", "globe", func() string { return T("Browser") }}
	}
	return navPage{}
}

// navDrag is the value a sidebar entry drags (its id): typed apart from
// the project tree's rows, so neither drops into the other.
type navDrag string

// navCounts are the numbers the entries carry.
type navCounts struct{ attention, inbox, sessions, machines int }

func (a *App) navCountsOf(w *client.Workspace) navCounts {
	var n navCounts
	n.inbox = a.InboxCount()
	if w == nil {
		return n
	}
	n.attention, _, _, _, _ = client.AttentionCounts(w.Attention)
	for _, ag := range w.Agents {
		if ag.Role != client.RoleSubagent && !IsHistory(ag) {
			n.sessions++
		}
	}
	n.machines = machineWarnings(w)
	return n
}

// badge is what an entry shows on the rail, and what folds into the
// More row while it is closed.
func (n navCounts) badge(id string) int {
	switch id {
	case "board":
		return n.attention
	case "sessions":
		return n.inbox
	case "devices":
		return n.machines
	}
	return 0
}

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

// navPlaces are the page entries: the pinned group and More.
func (a *App) navPlaces(c *ui.Context, k *Tokens, rail bool, head string, w *client.Workspace) {
	set := a.navSide()
	n := a.navCountsOf(w)
	// An entry dragged in the last frame or this one: the drop targets
	// that only show while dragging (an empty More, the end of the
	// pinned group) show for the whole drag.
	dragging := a.nav.pageDrag
	a.nav.pageDrag = false
	entry := func(id string, inMore bool) {
		pg := navPageOf(id)
		var row ui.Element
		prep := func(b ui.Element) {
			row = b
			b.PopoverMenu(func(m *ui.Menu) { a.navMenu(m, set, id, inMore) }, ContextLook(c))
			if !rail {
				b.Drag(navDrag(id))
			}
		}
		a.navItem(c.Key("nav:"+id), k, rail, head, pg.path, pg.icon, pg.label(), a.navTrail(c, id, n), n.badge(id), prep)
		if rail {
			return
		}
		if row.Dragging() {
			a.nav.pageDrag, dragging = true, true
			row.Opacity(.5)
		}
		if _, over := ui.DragOver[navDrag](row); over {
			row.Shadow(0, -2, 0, 0, k.Accent)
		}
		if from, ok := ui.Drop[navDrag](row); ok && string(from) != id {
			next := set.MoveNav(string(from), inMore, id)
			a.saveNavSide(&next)
		}
	}
	for _, id := range Shown(set.Pinned) {
		entry(id, false)
	}
	more := Shown(set.More)
	if !rail && dragging {
		// After the last pinned entry. It takes no room (its height and the
		// column's gap of 2 are given back above it, over the last pinned
		// row's foot): showing it mid-drag must not push More and its rows
		// down, or the row under the pointer changes and a drop meant for
		// More's first row lands on More itself (appended at the end).
		z := ui.Box(c.Key("nav:end")).Height(8).MarginTop(-10).Radius(2)
		if _, over := ui.DragOver[navDrag](z); over {
			z.Background(k.Accent)
		}
		if from, ok := ui.Drop[navDrag](z); ok {
			next := set.MoveNav(string(from), false, "")
			a.saveNavSide(&next)
		}
	}
	if len(more) == 0 && !dragging {
		return
	}
	folded, inside := 0, false
	for _, id := range more {
		folded += n.badge(id)
		inside = inside || head == navPageOf(id).path[1:] || head == "quotas" && id == "routing" || head == "browser" && id == "library"
	}
	if rail {
		a.navMoreRail(c, k, set, more, folded, inside)
		return
	}
	open := set.MoreOpen
	b := ui.ButtonBase(c.Key("nav:more")).Height(34).Padding(0, 10).Gap(10).Radius(RItem).Justify(ui.Start).
		Label(T("More")).TextColor(k.Text2)
	switch {
	case inside && !open:
		b.Background(k.AccentSoft).TextColor(k.AccentInk)
	case b.Hovered():
		b.Background(k.Hover)
	}
	if _, over := ui.DragOver[navDrag](b); over {
		b.Shadow(0, 0, 0, 2, k.Accent)
	}
	if from, ok := ui.Drop[navDrag](b); ok {
		next := set.MoveNav(string(from), true, "")
		a.saveNavSide(&next)
	}
	b.PopoverMenu(func(m *ui.Menu) {
		if m.Item(T("Restore default")).Chosen() {
			a.saveNavSide(nil)
		}
	}, ContextLook(c))
	b.Children(func() {
		Icon(c, "more", 16)
		ui.Text(c, T("More")).SingleLine().Grow(1)
		if !open && folded > 0 {
			Badge(c, folded, 18)
		}
		if open {
			Icon(c, "chevron.down", 10)
		} else {
			Icon(c, "chevron.right", 10)
		}
	})
	if b.Clicked() {
		set.MoreOpen = !open
		a.saveNavSide(&set)
	}
	if !open {
		return
	}
	ui.Column(c.Key("nav:more-list")).Gap(2).PaddingLeft(12).Children(func() {
		for _, id := range more {
			entry(id, true)
		}
	})
}

// navTrail is what follows an entry's label: the counts.
func (a *App) navTrail(c *ui.Context, id string, n navCounts) func() {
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
					a.Go("/board?attention=1")
				}
			}
		}
	case "devices":
		return func() {
			if n.machines > 0 {
				Badge(c, n.machines, 18).Tooltip(T("{0} machines offline or failing", n.machines))
			}
		}
	}
	return nil
}

// navMenu is an entry's right-click menu.
func (a *App) navMenu(m *ui.Menu, set NavSet, id string, inMore bool) {
	if inMore {
		if m.Item(T("Pin to sidebar")).Chosen() {
			next := set.MoveNav(id, false, "")
			a.saveNavSide(&next)
		}
	} else if m.Item(T("Tuck into More")).Chosen() {
		next := set.MoveNav(id, true, "")
		a.saveNavSide(&next)
	}
	if m.Item(T("Restore default")).Chosen() {
		a.saveNavSide(nil)
	}
}

// navMoreRail is More on the rail: an icon opening a menu of its pages.
func (a *App) navMoreRail(c *ui.Context, k *Tokens, set NavSet, more []string, folded int, inside bool) {
	b := ui.ButtonBase(c.Key("nav:more")).Height(34).Radius(RItem).Center().Label(T("More")).Tooltip(T("More"))
	if inside {
		b.Background(k.AccentSoft).TextColor(k.AccentInk)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		Icon(c, "more", 16)
		if folded > 0 {
			Badge(c, folded, 15).Absolute().Top(1).Right(2)
		}
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, id := range more {
			if m.Item(navPageOf(id).label()).Chosen() {
				a.Go(navPageOf(id).path)
			}
		}
		m.Separator()
		if m.Item(T("Restore default")).Chosen() {
			a.saveNavSide(nil)
		}
	}, MenuLook(c))
}
