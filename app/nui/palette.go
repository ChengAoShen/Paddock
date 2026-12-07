package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// The command palette (⌘K, pages/palette.tsx): a first version that finds
// pages and agents by name and goes to them. The palette page's agent
// grows it (commands, messages, MyGo's ui/command with its virtualized
// results).

type paletteState struct {
	open  bool
	query string
}

// OpenPalette opens the palette (⌘K, the menu bar's Command Palette).
func (a *App) OpenPalette() { a.palette = paletteState{open: true} }

type paletteItem struct {
	icon, logo, name, label, sub, to string
}

func (a *App) paletteItems() []paletteItem {
	var items []paletteItem
	for _, p := range []struct{ head, icon string }{
		{"board", "board"}, {"sessions", "bubble"}, {"quotas", "chart"}, {"routing", "routes"},
		{"deliverables", "photo.on.rectangle"}, {"agents", "cpu"}, {"library", "books.vertical"},
		{"devices", "device"}, {"settings", "gearshape"}, {"new", "plus"},
	} {
		items = append(items, paletteItem{icon: p.icon, label: TitleOf(p.head), to: "/" + p.head})
	}
	if w := a.Workspace(); w != nil {
		for _, ag := range w.Agents {
			sub := ag.ProgramName
			for _, t := range w.Tasks {
				if t.ID == ag.TaskID {
					sub = t.Title + " · " + ag.ProgramName
				}
			}
			items = append(items, paletteItem{logo: ag.Icon, name: ag.ProgramName, label: RoleName(ag), sub: sub, to: "/session/" + ag.ID})
		}
	}
	q := strings.ToLower(strings.TrimSpace(a.palette.query))
	if q == "" {
		return items
	}
	var out []paletteItem
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.label+" "+it.sub), q) {
			out = append(out, it)
		}
	}
	return out
}

func (a *App) paletteView(c *ui.Context) {
	if !a.palette.open {
		return
	}
	k := Tok(c)
	ui.DialogBase(c, &a.palette.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .12)).AlignItems(ui.Start).Justify(ui.Start).PaddingTop(80)
		bg := k.SheetBG.Alpha(.97)
		panel.Width(600).MaxHeight(480).Padding(8).Gap(6).Radius(16).Background(bg).Border(1, k.Hairline).
			Shadow(0, 20, 60, 0, ui.RGBA(0, 0, 0, .2)).Margin(0, ui.Auto)
		items := a.paletteItems()
		ui.Row(c).Height(40).Padding(0, 10).Gap(8).Radius(RTile).Background(k.Well).Children(func() {
			Icon(c, "magnifyingglass", 15).TextColor(k.Text3)
			in := ui.TextInput(c, &a.palette.query).Placeholder(T("Search agents, sessions, messages…")).AutoFocus().Grow(1).
				Background(ui.Transparent).Border(0, ui.Transparent)
			if in.Submitted() && len(items) > 0 {
				a.palette.open = false
				a.Go(items[0].to)
			}
		})
		ui.Scroll(c).Shrink(1).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				if len(items) == 0 {
					ui.Text(c, T("No matches")).FontSize(FSSm).TextColor(k.Text3).Padding(10)
				}
				for i, it := range items {
					if i >= 50 {
						break
					}
					row := ui.ButtonBase(c.Key(it.to)).MinHeight(34).Padding(0, 10).Gap(10).Radius(RBtn).Justify(ui.Start)
					if row.Hovered() || (i == 0 && a.palette.query != "") {
						row.Background(k.Hover)
					}
					row.Children(func() {
						if it.logo != "" {
							Mark(c, it.logo, it.name, 18)
						} else {
							Icon(c, it.icon, 15).TextColor(k.Text2)
						}
						ui.Text(c, it.label).TextColor(k.Text).SingleLine()
						if it.sub != "" {
							Faint(c, it.sub).SingleLine().Shrink(1)
						}
					})
					if row.Clicked() {
						to := it.to
						a.palette.open = false
						a.Go(to)
					}
				}
			})
		})
	})
	if !a.palette.open {
		a.palette.query = ""
	}
}
