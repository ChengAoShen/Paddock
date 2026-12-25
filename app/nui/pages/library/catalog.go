package library

import (
	"errors"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The Skills and MCP tabs: the catalog by category, a few rows of cards
// each (Popular and New this week first), a category opened whole, and the
// search over the whole catalog.

// sectionLen is how many cards a section shows before "See all": whole
// rows of cols cards, at least six; on a phone three.
func sectionLen(cols int, phone bool) int {
	switch {
	case phone:
		return 3
	case cols >= 3:
		return 2 * cols
	case cols == 2:
		return 6
	}
	return 4
}

// gridCols is how many cards fit side by side in room (CardGrid's count).
func gridCols(room float32) int { return max(1, int((room+12)/(tileW+12))) }

// catalog is the tab's kind of the catalog, or why there is none.
func (p *page) catalog(kind string) {
	cat := func() *client.Catalog { return p.d.Value() }
	ui.Show(p.d.Ready, func() {
		ui.Show(func() bool { return errors.Is(p.d.Get().Err, client.ErrOldHub) }, func() {
			nui.Empty(nui.T("This Hub needs updating to show the catalog"), func() {
				centered(nui.T("Update Paddock on the Hub to browse and install skills and MCP servers here. What is installed shows under Installed."))
			})
		}, func() {
			ui.Show(func() bool { return cat() == nil }, func() {
				nui.Empty(nui.T("The catalog cannot be reached"), func() {
					centered(nui.T("No copy is kept on this Hub yet. What is installed shows under Installed."))
					nui.Btn(nui.T("Try again"), "loop", nui.BtnDefault, nui.BtnSm).OnClick(func() {
						p.App.Reload("catalog")
						p.App.Refresh()
					})
				})
			}, func() {
				ui.Show(func() bool { return cat() != nil && cat().Offline }, func() {
					nui.Notice(func() string {
						if cat() == nil {
							return ""
						}
						return nui.T("Offline: showing the catalog kept on {0}.", nui.FullTime(cat().Fetched))
					}).Style(s.Margin(0, 0, 14, 0))
				})
				ui.Show(func() bool { return strings.TrimSpace(p.q.Get()) != "" }, p.found, func() {
					ui.DynamicOn(p.cat.Get, func(id string) {
						if id != "" {
							p.category(kind, id)
						} else {
							p.rows(kind)
						}
					})
				})
			})
		})
	}, empties)
}

// empties are two rows of empty cards in the place of the first two, while
// the catalog is read.
func empties() {
	ui.Row().Style(s.Gap(8), s.Margin(0, 2, 12, 2), s.Align(s.Center)).Children(func() {
		ui.Spinner().Style(s.Width(12), s.Height(12))
		ui.Text(nui.T("Reading the catalog…")).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text3))
	})
	well := func(w, h, r float32) ui.Element {
		return kit.Well(ui.Box(), r).Style(s.Height(h), s.MaxWidth(w), s.Grow(1))
	}
	for range 2 {
		ui.Column().Style(s.Margin(0, 0, 18, 0)).Children(func() {
			well(96, 14, 4).Style(s.Margin(0, 2, 12, 2))
			nui.CardGrid(tileW, 0, 12).Children(func() {
				for range 4 {
					kit.Card().Style(s.Height(tileH), s.Padding(12, 14)).Children(func() {
						ui.Row().Style(s.Gap(10)).Children(func() {
							well(36, 36, 11).Style(s.Width(36), s.NoShrink(true), s.Grow(0))
							ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
								well(120, 12, 4)
								well(1000, 10, 4)
							})
						})
					})
				}
			})
		})
	}
}

// ofKind are the catalog's items of a kind.
func ofKind(cat *client.Catalog, kind string) []client.CatalogItem {
	var out []client.CatalogItem
	for _, it := range cat.Items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out
}

// popular are items by stars, most first.
func popular(items []client.CatalogItem) []client.CatalogItem {
	// An archived repository stays installable in its category and in a
	// search, not among the popular (the weekly refresh flags it).
	return byStars(slices.DeleteFunc(slices.Clone(items), func(it client.CatalogItem) bool { return slices.Contains(it.Flags, "archived") }))
}

// byStars is items, most starred first.
func byStars(items []client.CatalogItem) []client.CatalogItem {
	out := slices.Clone(items)
	slices.SortStableFunc(out, func(a, b client.CatalogItem) int { return b.Stars - a.Stars })
	return out
}

// added are the items new since the refresh before this catalog's, most
// starred first.
func added(cat *client.Catalog, items []client.CatalogItem) []client.CatalogItem {
	var out []client.CatalogItem
	for _, it := range byStars(items) {
		if it.New(cat) {
			out = append(out, it)
		}
	}
	return out
}

// section is a row of the page: its id, title and items.
type section struct {
	id, title string
	items     []client.CatalogItem
}

func sections(cat *client.Catalog, kind string) []section {
	items := ofKind(cat, kind)
	out := []section{{"top", nui.T("Popular"), popular(items)}}
	if n := added(cat, items); len(n) > 0 {
		out = append(out, section{"new", nui.T("New this week"), n})
	}
	for _, cg := range cat.Categories {
		if cg.Kind != kind {
			continue
		}
		var in []client.CatalogItem
		for _, it := range items {
			if it.Category == cg.ID {
				in = append(in, it)
			}
		}
		if len(in) > 0 {
			out = append(out, section{cg.ID, cg.Title.In(nui.Lang()), byStars(in)})
		}
	}
	return out
}

// shelf is a section as the rows show it.
type shelf struct {
	id, title string
	n         int  // all it has
	more      bool // it has more than it shows
	ids       []string
}

// shelves are the rows, n cards each at most. What leads a section goes to
// the end of the sections after it, so that they do not all start with the
// same few.
func shelves(cat *client.Catalog, kind string, n int) []shelf {
	led := map[string]bool{}
	var out []shelf
	for _, x := range sections(cat, kind) {
		items := freshFirst(x.items, led)
		if x.id == "top" {
			items = oneEach(items)
		}
		items = items[:min(n, len(items))]
		for _, it := range items[:min(3, len(items))] {
			led[it.ID] = true
		}
		out = append(out, shelf{x.id, x.title, len(x.items), len(x.items) > n, ids(items)})
	}
	return out
}

func ids(items []client.CatalogItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func (p *page) rows(kind string) {
	n := func() int { return sectionLen(gridCols(p.Width()), p.Phone) }
	list := nui.PickList(p.Page, func(*client.Workspace) []shelf {
		if cat := p.d.Value(); cat != nil {
			return shelves(cat, kind, n())
		}
		return nil
	})
	names := func() []string {
		var out []string
		for _, x := range list.Get() {
			out = append(out, x.id)
		}
		return out
	}
	ui.For(names, func(id string) string { return id }, func(id string) {
		at := func() shelf {
			for _, x := range list.Get() {
				if x.id == id {
					return x
				}
			}
			return shelf{}
		}
		ui.Column().Style(s.Margin(0, 0, 22, 0)).Children(func() {
			rowHead(func() string { return at().title }, func() int { return at().n }, func() bool { return at().more }, func() { p.cat.Set(id) })
			p.cardGrid(func() []string { return at().ids }, false)
		})
	})
	ui.Text(func() string {
		if cat := p.d.Value(); cat != nil {
			return nui.T("Chosen by GitHub stars and read by a person. Catalog of {0}.", dayText(cat.Generated.UTC()))
		}
		return ""
	}).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.Margin(4, 2, 8, 2))
}

// oneEach are items with the second and later ones of a repository moved
// to the end, in their order: a repository's servers share its stars, and
// seven of one filled Popular.
func oneEach(items []client.CatalogItem) []client.CatalogItem {
	seen := map[string]bool{}
	var a, b []client.CatalogItem
	for _, it := range items {
		if it.Repo != "" && seen[it.Repo] {
			b = append(b, it)
		} else {
			a = append(a, it)
		}
		seen[it.Repo] = true
	}
	return append(a, b...)
}

// freshFirst are items with those that led an earlier row moved to the
// end, in their order.
func freshFirst(items []client.CatalogItem, led map[string]bool) []client.CatalogItem {
	var a, b []client.CatalogItem
	for _, it := range items {
		if led[it.ID] {
			b = append(b, it)
		} else {
			a = append(a, it)
		}
	}
	return append(a, b...)
}

// rowHead is a row's title, its count, and, with more, "See all" at its end.
func rowHead(title func() string, n func() int, more func() bool, all func()) {
	k := nui.Tok()
	ui.Row().Style(s.Gap(8), s.Padding(0, 2), s.Margin(0, 0, 8, 0), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(nui.FSH2), s.FontWeight(650), s.TextColor(k.Text), s.SingleLine(true))
		nui.Count(n)
		ui.Spacer()
		ui.Show(more, func() {
			textLink(nui.T("See all"), false, all).Style(s.Height(24), s.Padding(0, 4, 0, 8)).Label(nui.T("See all"))
		})
	})
}

// textLink is a quiet way to another view: back, a chevron
// before the word, or on, one after it.
func textLink(word string, back bool, do func()) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(s.Gap(2), s.Radius(nui.RBtn), s.Align(s.Center), s.TextColor(k.AccentInk), s.Hover(s.Background(k.Hover))).OnClick(do).Children(func() {
		if back {
			nui.Icon("chevron.left", 13)
		}
		ui.Text(word).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.SingleLine(true))
		if !back {
			nui.Icon("chevron.right", 12)
		}
	})
}

// category is one category (or Popular, New this week) whole, as a grid,
// under a way back to the rows.
func (p *page) category(kind, id string) {
	k := nui.Tok()
	at := nui.PickList(p.Page, func(*client.Workspace) shelf {
		if cat := p.d.Value(); cat != nil {
			for _, x := range sections(cat, kind) {
				if x.id == id {
					return shelf{x.id, x.title, len(x.items), false, ids(x.items)}
				}
			}
		}
		return shelf{}
	})
	ui.Row().Style(s.Gap(6), s.Margin(0, 0, 12, 0), s.Align(s.Center)).Children(func() {
		back := nui.T("Skills")
		if kind == tabMCP {
			back = "MCP"
		}
		textLink(back, true, func() { p.cat.Set("") }).Style(s.Height(28), s.Padding(0, 10, 0, 6)).Label(nui.T("Back to {0}", back))
		ui.Text("/").Style(s.TextColor(k.Text3))
		ui.Text(func() string { return at.Get().title }).Style(s.FontSize(nui.FSH2), s.FontWeight(650), s.TextColor(k.Text), s.Padding(0, 4))
		nui.Count(func() int { return at.Get().n })
	})
	p.cardGrid(func() []string { return at.Get().ids }, false)
}

// cardGrid lays cards out in as many columns as fit.
func (p *page) cardGrid(ids func() []string, kind bool) {
	nui.CardGrid(tileW, 0, 12).Children(func() {
		ui.For(ids, func(id string) string { return id }, func(id string) { p.tileCard(id, kind) })
	})
}

// search is the catalog's items that match q, skills and MCP servers
// together, by stars.
func search(cat *client.Catalog, q string) []client.CatalogItem {
	q = strings.ToLower(strings.TrimSpace(q))
	titles := map[string]string{}
	for _, cg := range cat.Categories {
		titles[cg.ID] = cg.Title.En + " " + cg.Title.Zh
	}
	var found []client.CatalogItem
	for _, it := range cat.Items {
		hay := []string{it.Name, it.Repo, it.Vendor, it.Summary.En, it.Summary.Zh, titles[it.Category]}
		for _, x := range it.Skills {
			hay = append(hay, x.Name)
		}
		if strings.Contains(strings.ToLower(strings.Join(hay, " ")), q) {
			found = append(found, it)
		}
	}
	return byStars(found)
}

// found is what the search finds.
func (p *page) found() {
	hits := nui.PickList(p.Page, func(*client.Workspace) []string {
		if cat := p.d.Value(); cat != nil {
			return ids(search(cat, p.q.Get()))
		}
		return nil
	})
	ui.Show(func() bool { return len(hits.Get()) == 0 }, func() {
		nui.Empty(func() string { return nui.T("Nothing in the catalog matches “{0}”", strings.TrimSpace(p.q.Get())) }, func() {
			centered(nui.T("To add a skill or server from elsewhere, use Import above."))
		})
	}, func() {
		ui.Text(func() string { return nui.T("{0} found", len(hits.Get())) }).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text3), s.Margin(0, 2, 10, 2))
		p.cardGrid(hits.Get, true)
	})
}
