package board

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/board/graph"
)

// phone is the phone's board (SPEC §9): its views, and over them, pages of
// their own with the way back to it, all of what needs the person
// (/board?view=needs) and the graph (/board?view=graph, of one project with
// &project=), which has the screen, without the bar of tabs.
func (b *boardView) phone() {
	over := func() string {
		if v := b.p.Query("view"); v == "graph" || v == "needs" {
			return v
		}
		return ""
	}
	ui.DynamicOn(over, func(v string) {
		switch v {
		case "graph":
			b.phoneGraph()
		case "needs":
			b.phoneNeeds()
		default:
			b.phonePage()
		}
	})
}

func (b *boardView) phoneGraph() {
	p := b.p
	p.SetTitle(func() string { return nui.T("Graph") })
	p.Route.HideTabs(true)
	size := ui.Current().Size()
	set := ui.NewMemoFunc(func() graphSet { return graphSetOf(b.w(), b.kept.Get(), graph.CurrentPrefs(p.App).ShowAsleep) }, nil)
	// The bar's back button closes it; without that bar, a button does.
	var onClose func()
	if !p.SystemBar {
		onClose = func() {
			if p.Router.CanGoBack() {
				p.Back()
			} else {
				p.Replace("/board")
			}
		}
	}
	ui.Column().Style(style.Height(func() float32 { return size.Get().Height - 32 })).Children(func() { b.graph(set, onClose) })
}

// phonePage is the board as a tab like the others: its title and two
// buttons, the search of every conversation (on Teams) or the filter, and
// New; the views across the width; the view.
func (b *boardView) phonePage() {
	p, st := b.p, b.st
	view := ui.NewMemo(func() string {
		if v := p.Query("view"); v == "timeline" || v == "columns" {
			return v
		}
		return "teams"
	})
	type buttons struct{ teams, add bool }
	ui.DynamicOn(func() buttons { return buttons{view.Get() == "teams", b.w() != nil && b.full()} }, func(x buttons) {
		var l []nui.BarAction
		if x.teams {
			l = append(l, nui.BarAction{Title: nui.T("All conversations"), Symbol: "magnifyingglass", Click: func() { p.Go("/sessions") }})
		} else {
			l = append(l, nui.BarAction{Title: nui.T("Filters"), Symbol: "line.3.horizontal.decrease", Click: func() { st.filters.Set(true) }})
		}
		if x.add {
			// The shared "＋ New" menu (newmenu), a sheet on a phone.
			l = append(l, nui.BarAction{Title: nui.T("New"), Symbol: "plus", Click: func() { p.App.OpenNew(nui.NewAt{}) }})
		}
		nui.PhoneHead(p, nui.T("Board"), l...)
	})
	b.filterSheet()
	ui.Show(func() bool { return b.w() == nil }, func() { nui.Loading() }, func() {
		ui.Column().Style(style.Gap(12)).Children(func() {
			nui.SegFull(view, []nui.Option{{Value: "teams", Label: nui.T("Teams")}, {Value: "timeline", Label: nui.T("Timeline")},
				{Value: "graph", Label: nui.T("Graph")}, {Value: "columns", Label: nui.T("Columns")}}, func(v string) {
				switch v {
				case "graph":
					b.query(map[string]string{"view": "graph"}) // it has the screen (a page of its own, above)
				case "teams":
					p.Replace(nui.BoardQuery(p, map[string]string{"view": ""}))
				default:
					p.Replace(nui.BoardQuery(p, map[string]string{"view": v}))
				}
			})
			ui.Show(func() bool { return nui.Unpaired(p) }, func() { nui.PairCard(p) }) // no Hub yet (or the sample): how to pair, first
			notices := nui.PickList(p, func(w *client.Workspace) []string { return w.Notices })
			// Not while the Hub is away: the line over the page says that.
			ui.Show(func() bool { return len(notices.Get()) > 0 && !p.App.HubUnreachable() }, func() { noticesView(notices) })
			ui.Show(func() bool { return b.filters.Get().Any() }, b.onlyRow)
			ui.DynamicOn(view.Get, func(view string) {
				if view == "teams" {
					b.needsCard()
					b.teams()
					return
				}
				ui.Show(func() bool { return len(b.agents.Get()) == 0 }, func() { nui.Empty(nui.T("No agents match the filters."), nil) }, func() {
					if view == "columns" {
						columns(p, b.agents.Get)
						return
					}
					b.phoneTimeline()
				})
			})
		})
	})
}

// onlyRow says which projects show, and shows them all again.
func (b *boardView) onlyRow() {
	p, k := b.p, nui.Tok()
	names := nui.Pick(p, func(w *client.Workspace) string {
		var out []string
		for _, id := range b.filters.Get().Project {
			if id == nui.NoProject {
				out = append(out, nui.T("Unsorted"))
			} else {
				out = append(out, nui.ProjectName(w, id))
			}
		}
		if len(out) == 0 {
			return nui.T("Filters")
		}
		return strings.Join(out, nui.T(", "))
	})
	ui.Row().Style(style.Margin(-6, 0)).Children(func() {
		ui.ButtonBase().Style(style.Height(nui.PhoneTap), style.Padding(0, 14), style.Gap(6), style.MinWidth(0)).Label(nui.T("Show all projects")).Children(func() {
			kit.PhoneText(func() string { return nui.T("Only {0}", names.Get()) }, 14, k.AccentInk).Style(style.FontWeight(500))
			nui.Icon("xmark", 13).Style(style.TextColor(k.AccentInk), style.NoShrink(true))
		}).OnClick(func() {
			p.Replace(nui.BoardQuery(p, noFilters))
		})
	})
}

// filterSheet is the phone board's filters, a sheet from the bottom:
// which projects show, and the sample workspace (shown, and left, here).
func (b *boardView) filterSheet() {
	p, k := b.p, nui.Tok()
	chosen := func() []string { return b.filters.Get().Project }
	choose := func(ids []string) {
		p.Replace(nui.BoardQuery(p, map[string]string{"project": strings.Join(ids, ",")}))
	}
	kit.Sheet(b.st.filters, nui.T("Filters"), func(done func()) {
		projects := nui.PickList(p, func(w *client.Workspace) []nui.Option {
			out := []nui.Option{{Label: nui.T("All projects")}}
			for _, pr := range w.Projects {
				out = append(out, nui.Option{Value: pr.ID, Label: pr.Name})
			}
			if hasUnsorted(w) {
				out = append(out, nui.Option{Value: nui.NoProject, Label: nui.T("Unsorted")})
			}
			return out
		})
		nui.GroupHead(nui.T("Projects"))
		nui.CardList(func() {
			ui.For(projects, func(o nui.Option) string { return o.Value }, func(o nui.Option) {
				on := func() bool { return o.Value == "" && len(chosen()) == 0 || slices.Contains(chosen(), o.Value) }
				ui.ButtonBase().Style(style.MinHeight(44), style.Padding(0, 14), style.Gap(10), style.Justify(style.Start)).Label(o.Label).Children(func() {
					ui.Text(o.Label).Style(style.FontSize(15), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Show(on, func() { nui.Icon("checkmark", 15).Style(style.TextColor(k.AccentInk)) })
				}).OnClick(func() {
					switch {
					case o.Value == "":
						choose(nil)
					case on():
						choose(slices.DeleteFunc(slices.Clone(chosen()), func(id string) bool { return id == o.Value }))
					default:
						choose(append(slices.Clone(chosen()), o.Value))
					}
				})
			})
		})
		ui.Show(func() bool { w := b.w(); return w != nil && w.Source == "mock" }, func() {
			nui.GroupHead(nui.T("Sample workspace"))
			nui.CardList(func() {
				nui.SettingRow(nui.T("Sample workspace"), nui.T("A sample team at work. Nothing runs."), func() {
					nui.Btn(nui.T("Leave the sample"), "", nui.BtnDefault, nui.BtnSm).Style(style.Height(nui.PhoneTap)).OnClick(func() {
						done()
						p.App.SetSource("hub")
					})
				})
			})
		})
	}, nil)
}
