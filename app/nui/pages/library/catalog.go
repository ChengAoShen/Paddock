package library

// The Skills and MCP tabs: the catalog by category, one sideways row of
// cards each (Popular and Recently updated first), a category opened
// whole as a grid, and the search over the whole catalog.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// rowLen is how many cards a row shows before "See all".
const rowLen = 10

func loadCatalog(p *nui.Page) nui.Data[*client.Catalog] {
	return nui.Load(p.App, "catalog", func(ctx context.Context, s client.Source) (*client.Catalog, error) {
		cs, ok := s.(client.LibraryAPI)
		if !ok {
			return nil, nil
		}
		return cs.Catalog(ctx)
	})
}

func catalogView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	d := loadCatalog(p)
	if !d.Ready {
		// Two rows of empty cards in the place of the first two.
		ui.Row(c).Gap(8).Margin(0, 2, 12, 2).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(12, 12)
			ui.Text(c, nui.T("Reading the catalog…")).FontSize(nui.FSSm).TextColor(k.Text3)
		})
		for r := range 2 {
			ui.Column(c.Key(r)).Margin(0, 0, 18, 0).Children(func() {
				ui.Box(c).Size(96, 14).Radius(4).Background(k.Well).Margin(0, 2, 12, 2)
				ui.Row(c).Gap(12).ClipX().Children(func() {
					for i := range 5 {
						kit.Card(c.Key(i)).Width(tileW).Height(tileH).Shrink(0).Padding(12).Gap(8).Children(func() {
							ui.Row(c).Gap(12).Children(func() {
								ui.Box(c).Size(40, 40).Radius(11).Background(k.Well)
								ui.Column(c).Gap(6).Grow(1).Children(func() {
									ui.Box(c).Size(120, 12).Radius(4).Background(k.Well)
									ui.Box(c).Height(10).Radius(4).Background(k.Well)
								})
							})
						})
					}
				})
			})
		}
		return
	}
	cat := d.Value
	if errors.Is(d.Err, client.ErrHubTooOld) {
		nui.Empty(c, nui.T("This Hub needs updating to show the catalog"), func() {
			ui.Text(c, nui.T("Update Paddock on the Hub to browse and install skills and MCP servers here. What is installed shows under Installed.")).TextAlign(ui.Center)
		})
		return
	}
	if cat == nil {
		nui.Empty(c, nui.T("The catalog cannot be reached"), func() {
			ui.Text(c, nui.T("No copy is kept on this Hub yet. What is installed shows under Installed.")).TextAlign(ui.Center)
			if nui.Btn(c, nui.T("Try again"), "loop", nui.BtnDefault, nui.BtnSm).Clicked() {
				p.App.Reload("catalog")
				p.App.Refresh()
			}
		})
		return
	}
	if cat.Offline {
		nui.Notice(c, nui.T("Offline: showing the catalog kept on {0}.", nui.FullTime(cat.Fetched))).Margin(0, 0, 14, 0)
	}
	if st.q != "" {
		searchView(c, p, st, w, cat)
	} else if st.cat != "" {
		categoryView(c, p, st, w, cat)
	} else {
		rowsView(c, p, st, w, cat)
	}
}

// openDetail shows the open item's detail, on every tab.
func openDetail(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	if st.open == "" {
		return
	}
	d := loadCatalog(p)
	if !d.Ready || d.Value == nil {
		return
	}
	cat := d.Value
	if i := slices.IndexFunc(cat.Items, func(it client.CatalogItem) bool { return it.ID == st.open }); i >= 0 {
		detail(c, p, st, w, cat.Items[i])
	} else {
		st.open = ""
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

func rowsView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, cat *client.Catalog) {
	// What leads a row goes to the end of the rows after it, so that the
	// rows do not all start with the same few.
	led := map[string]bool{}
	for _, s := range sections(cat, st.tab) {
		ui.Column(c.Key(s.id)).Margin(0, 0, 18, 0).Children(func() {
			more := len(s.items) > 3
			rowHead(c, s.title, len(s.items), more, func() { st.cat = s.id })
			items := freshFirst(s.items, led)
			for _, it := range items[:min(3, len(items))] {
				led[it.ID] = true
			}
			if len(items) > rowLen {
				items = items[:rowLen]
			}
			cardRow(c, p, st, w, items)
		})
	}
	ui.Text(c, nui.T("Chosen by GitHub stars and read by a person. Catalog of {0}.", dayText(cat.Generated.UTC()))).
		FontSize(nui.FSXs).TextColor(nui.Tok(c).Text3).Margin(4, 2, 8, 2)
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

// rowHead is a row's title, its count, and "See all" at its end.
func rowHead(c *ui.Context, title string, n int, more bool, all func()) {
	k := nui.Tok(c)
	ui.Row(c).Gap(8).Padding(0, 2).Margin(0, 0, 8, 0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(nui.FSH2).FontWeight(650).TextColor(k.Text).SingleLine()
		nui.Count(c, n)
		ui.Box(c).Grow(1)
		if more {
			b := ui.ButtonBase(c).Height(24).Padding(0, 4, 0, 8).Gap(2).Radius(nui.RBtn).TextColor(k.AccentInk).Label(nui.T("See all"))
			if b.Hovered() {
				b.Background(k.Hover)
			}
			b.Children(func() {
				ui.Text(c, nui.T("See all")).FontSize(nui.FSSm).FontWeight(550).SingleLine()
				nui.Icon(c, "chevron.right", 12)
			})
			if b.Clicked() {
				all()
			}
		}
	})
}

// cardRow is a sideways row of cards: a featured card, then the rest as
// compact cards two high.
func cardRow(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, items []client.CatalogItem) {
	if len(items) == 0 {
		return
	}
	// Where the featured card and one compact card do not fit side by side
	// (a narrow window with the sidebar open) the featured card has a row
	// to itself, as wide as the page: beside it the compact cards were cut
	// off with their Install buttons out of sight.
	wrap := ui.Column(c).Gap(12).MinWidth(0)
	room := nui.Room(wrap, "row", 0)
	narrow := room > 0 && room < heroRowMin
	sx := ui.Local(wrap, "library.row", func() ui.ScrollState { return ui.ScrollState{} })
	wrap.Children(func() { cardRowIn(c, p, st, w, items, narrow, room, sx) })
}

// The compact cards' least width in a row that scrolls sideways, and the
// part of the next column shown at the row's right edge.
const (
	tileMin  = 240
	tilePeek = .3
)

// heroRowMin is the least room for the featured card beside a column of
// compact cards and the part of the next one; under it the featured card
// has a row to itself.
const heroRowMin = heroW + 12 + 4 + 12 + tileMin*(1+tilePeek)

// rowTileW is the compact cards' width in a row room wide after a
// featured card (hero, 0 for none) with cols columns of them: whole
// columns, then a part of the next one (tilePeek of it) at the edge, so
// that the row reads as one that scrolls on, at any window's width (of the
// counts of whole columns, the one whose width is nearest tileW); tileW
// where they all fit.
func rowTileW(room, hero float32, cols int) float32 {
	if room <= 0 {
		return tileW
	}
	avail := room - 4 // the row's padding
	if hero > 0 {
		avail -= hero + 12
	}
	if float32(cols)*(tileW+12) <= avail {
		return tileW // no more than fit: none cut
	}
	best, off := float32(tileW), float32(-1)
	for n := 1; n < cols; n++ {
		tw := (avail - 12*float32(n)) / (float32(n) + tilePeek)
		if d := max(tw-tileW, tileW-tw); tw >= tileMin && (off < 0 || d < off) {
			best, off = tw, d
		}
	}
	return best
}

func cardRowIn(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, items []client.CatalogItem, narrow bool, room float32, sx *ui.ScrollState) {
	if narrow {
		heroCard(c.Key(items[0].ID), p, st, w, items[0]).Width(room-4).Margin(2, 2, 0, 2)
	}
	rest := items[1:]
	hero := float32(heroW)
	if narrow {
		hero = 0
	}
	tw := float32(tileW) // a phone's, as it was: one card and the next's edge
	if !p.Phone {
		tw = rowTileW(room, hero, (len(rest)+1)/2)
	}
	sc := nui.ScrollX(c, sx).Gap(12).Padding(2, 2, 10, 2).AlignItems(ui.Start)
	// The edge where more cards lie fades out: the cut card is the row
	// going on, not a card that does not fit.
	fadeL, fadeR := sx.X > 1, sx.X < sx.MaxX-1
	if sx.MaxX == 0 && room > 0 {
		// Not laid out yet: by the cards' own widths, so the fade is there
		// from the first frame and does not come in a moment later.
		all := float32((len(rest)+1)/2) * (tw + 12)
		if !narrow {
			all += hero + 12
		}
		fadeR = all > room
	}
	if (fadeL || fadeR) && room > 0 {
		f := min(.08, 48/room)
		on, off := ui.RGB(0, 0, 0), ui.RGBA(0, 0, 0, 0)
		stops := []ui.GradientStop{{Color: on, At: 0}}
		if fadeL {
			stops = []ui.GradientStop{{Color: off, At: 0}, {Color: on, At: f}}
		}
		if fadeR {
			stops = append(stops, ui.GradientStop{Color: on, At: 1 - f}, ui.GradientStop{Color: off, At: 1})
		} else {
			stops = append(stops, ui.GradientStop{Color: on, At: 1})
		}
		sc.MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: stops})
	}
	sc.Children(func() {
		if !narrow {
			heroCard(c.Key(items[0].ID), p, st, w, items[0])
		}
		for i := 0; i < len(rest); i += 2 {
			ui.Column(c.Key(rest[i].ID + "/pair")).Gap(12).Shrink(0).Children(func() {
				tileCard(c.Key(rest[i].ID), p, st, w, rest[i], false).Width(tw)
				if i+1 < len(rest) {
					tileCard(c.Key(rest[i+1].ID), p, st, w, rest[i+1], false).Width(tw)
				}
			})
		}
	})
}

// categoryView is one category (or Popular, New this week) whole, as
// a grid, under a way back to the rows.
func categoryView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, cat *client.Catalog) {
	k := nui.Tok(c)
	var s section
	for _, x := range sections(cat, st.tab) {
		if x.id == st.cat {
			s = x
		}
	}
	ui.Row(c).Gap(6).Margin(0, 0, 12, 0).AlignItems(ui.Center).Children(func() {
		back := nui.T("Skills")
		if st.tab == tabMCP {
			back = "MCP"
		}
		b := ui.ButtonBase(c).Height(28).Padding(0, 10, 0, 6).Gap(2).Radius(nui.RBtn).TextColor(k.AccentInk).Label(nui.T("Back to {0}", back))
		if b.Hovered() {
			b.Background(k.Hover)
		}
		b.Children(func() {
			nui.Icon(c, "chevron.left", 13)
			ui.Text(c, back).FontSize(nui.FSSm).FontWeight(550)
		})
		if b.Clicked() {
			st.cat = ""
		}
		ui.Text(c, "/").TextColor(k.Text3)
		ui.Text(c, s.title).FontSize(nui.FSH2).FontWeight(650).TextColor(k.Text).Padding(0, 4)
		nui.Count(c, len(s.items))
	})
	cardGrid(c, p, st, w, s.items, false)
}

// cardGrid lays compact cards out in as many columns as fit.
func cardGrid(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, items []client.CatalogItem, kind bool) {
	nui.CardGrid(c, tileW, 0, 12).Children(func() {
		for _, it := range items {
			tileCard(c.Key(it.ID), p, st, w, it, kind).WidthPercent(100)
		}
	})
}

// searchView is the catalog's items that match the search, skills and
// MCP servers together, by stars.
func searchView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, cat *client.Catalog) {
	k := nui.Tok(c)
	q := strings.ToLower(strings.TrimSpace(st.q))
	titles := map[string]string{}
	for _, cg := range cat.Categories {
		titles[cg.ID] = strings.ToLower(cg.Title.En + " " + cg.Title.Zh)
	}
	var found []client.CatalogItem
	for _, it := range cat.Items {
		hay := strings.ToLower(strings.Join([]string{it.Name, it.Repo, it.Vendor, it.Summary.En, it.Summary.Zh, titles[it.Category]}, " "))
		for _, s := range it.Skills {
			hay += " " + strings.ToLower(s.Name)
		}
		if strings.Contains(hay, q) {
			found = append(found, it)
		}
	}
	if len(found) == 0 {
		nui.Empty(c, nui.T("Nothing in the catalog matches “{0}”", strings.TrimSpace(st.q)), func() {
			ui.Text(c, nui.T("To add a skill or server from elsewhere, use Import under Installed.")).TextAlign(ui.Center)
		})
		return
	}
	ui.Text(c, nui.T("{0} found", len(found))).FontSize(nui.FSSm).TextColor(k.Text3).Margin(0, 2, 10, 2)
	cardGrid(c, p, st, w, byStars(found), true)
}

// install installs (or updates) an item in the background, of a
// collection the skills picked in its detail; the card and the detail
// show it busy meanwhile. undo offers, once it is in, a toast to take it
// out again (the one-click install from a card).
func install(p *nui.Page, st *state, it client.CatalogItem, undo bool) {
	ci, ok := p.App.Backend().Source().(client.LibraryAPI)
	if !ok || st.busy[it.ID] {
		return
	}
	st.busy[it.ID] = true
	delete(st.errs, it.ID)
	o := client.CatalogInstallOptions{Secrets: st.secrets[it.ID], Params: st.params[it.ID], Skills: pickedSkills(st, it)}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := ci.InstallCatalog(ctx, it.ID, o)
		cancel()
		p.App.Update(func() {
			delete(st.busy, it.ID)
			if err != nil {
				st.errs[it.ID] = errWords(err, it)
				if undo {
					st.open = it.ID // the card has no room: the detail says why
				}
			} else if undo {
				p.App.ToastAction(nui.T("Installed {0}", it.Name), nui.T("Undo"), func() { remove(p, st, it) })
			}
			p.App.Reload("catalog")
			p.App.Reload(planKey(st, it))
			p.App.Refresh()
		})
	}()
}

// pickedSkills are the skills of a collection picked in its detail, nil
// for all (or a single skill).
func pickedSkills(st *state, it client.CatalogItem) []string {
	off := st.unpicked[it.ID]
	if len(it.Skills) == 0 || len(off) == 0 {
		return nil
	}
	var out []string
	for _, s := range it.Skills {
		if !off[s.Name] {
			out = append(out, s.Name)
		}
	}
	return out
}

// oneClick says a card's pill installs at once: a skill with no risk
// note, of a collection only one of up to five skills. Others (every MCP
// server: it runs a program and may need keys) open the detail first.
func oneClick(it client.CatalogItem) bool {
	return it.Kind == "skill" && it.Risk.En == "" && len(it.Skills) <= 5 && !it.Update()
}

// remove takes an installed item out of the library and the programs.
func remove(p *nui.Page, st *state, it client.CatalogItem) {
	ci, ok := p.App.Backend().Source().(client.LibraryAPI)
	if !ok || st.busy[it.ID] {
		return
	}
	st.busy[it.ID] = true
	if st.removing == nil {
		st.removing = map[string]bool{}
	}
	st.removing[it.ID] = true
	go func() {
		err := ci.RemoveCatalog(context.Background(), it.ID)
		p.App.Update(func() {
			delete(st.busy, it.ID)
			delete(st.removing, it.ID)
			if err != nil {
				st.errs[it.ID] = errWords(err, it)
			}
			p.App.Reload("catalog")
			p.App.Reload(planKey(st, it))
			p.App.Refresh()
		})
	}()
}

// errWords says why an install or removal failed, in plain words.
func errWords(err error, it client.CatalogItem) string {
	var ce *client.CatalogError
	if !errors.As(err, &ce) {
		if errors.Is(err, client.ErrHubTooOld) {
			return nui.T("This Hub needs updating to install from the catalog.")
		}
		return nui.ErrText(err)
	}
	switch ce.Code {
	case "offline":
		return nui.T("Could not reach GitHub to download it. Check the network (or the proxy in Settings) and try again.")
	case "repo-gone":
		return nui.T("Its repository is gone or private now.")
	case "commit-gone":
		return nui.T("Its repository no longer has the version the catalog pins.")
	case "too-large":
		return nui.T("It is too large to install (over the size or file limit).")
	case "unsafe":
		return nui.T("Its files hold a link or a path outside its folder: refused.")
	case "name-mismatch":
		return nui.T("Its SKILL.md names another skill than the catalog does: not installed.")
	case "no-program":
		if it.Kind == "mcp" {
			return nui.T("No agent program on the Hub takes MCP servers.")
		}
		return nui.T("No agent program on the Hub takes skills.")
	case "conflict":
		return nui.T("The library already has one by this name from elsewhere. Remove it first.")
	case "edited":
		return nui.T("It was changed in the library since it was installed. Remove it and install it again.")
	case "missing":
		return nui.T("Fill in the values it needs first.")
	case "manual":
		return nui.T("It is set up by hand from its repository.")
	case "no-catalog":
		return nui.T("The catalog cannot be reached")
	case "hub":
		return nui.T("The Hub does not answer.")
	}
	return ce.Msg
}
