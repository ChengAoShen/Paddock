// Package board is the native Team board (frontend/src/pages/board.tsx):
// every project's agents in one glass section, as a graph, a timeline or
// columns, under the board's own toolbar (the view switch, the filters,
// the sort); the subscriptions' quotas on a glass strip under it
// (quotastrip.go); approvals and team messages in the glass panel on the
// right (aside.go), a drawer when the window is narrow. On a phone:
// phone.go.
//
// The graph view is package board/graph's; the toolbar's sort and layout
// menu change its Prefs, which the timeline and columns follow too.
package board

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/board/graph"
)

func init() {
	nui.Register(nui.PageDef{Head: "board", Title: "Team board", OwnStage: true, View: view})
}

const contentMin = 480

const (
	barTop = 12 // the toolbar's distance from the section's top
	barH   = 48 // and its height: one row at every width (it folds, never wraps)
	// barSpace is the room the toolbar takes at the top of the section: the
	// columns and the timeline start under it. The graph alone runs beneath
	// the bar, its canvas keeping cards out of it (graph/camera.go).
	barSpace = barTop + barH
)

// boardView is a board shown: what its parts read, made with the page.
type boardView struct {
	p  *nui.Page
	st *state
	w  func() *client.Workspace
	// filters are the route's; view is "graph", "timeline" or "columns".
	filters *ui.Memo[nui.BoardFilters]
	view    *ui.Memo[string]
	// kept are the agents the filters keep; agents are those without
	// hand-off history (no agent of its own), in the board's sort: the
	// columns' and the timeline's.
	kept, agents *ui.Memo[[]client.Agent]
}

func newBoardView(p *nui.Page) *boardView {
	b := &boardView{p: p, st: stateOf(p.App), w: p.Workspace}
	b.filters = ui.NewMemoFunc(func() nui.BoardFilters { return nui.BoardFiltersOf(p) }, func(x, y nui.BoardFilters) bool { return reflect.DeepEqual(x, y) })
	b.view = ui.NewMemo(func() string {
		if v := p.Query("view"); v == "columns" || v == "timeline" {
			return v
		}
		return "graph"
	})
	b.kept = ui.NewMemoFunc(func() []client.Agent {
		w := p.Workspace()
		if w == nil {
			return nil
		}
		keep := b.filters.Get().Keep(w)
		if keep == nil {
			return w.Agents
		}
		return slices.DeleteFunc(slices.Clone(w.Agents), func(a client.Agent) bool { return !keep(a) })
	}, nil)
	b.agents = ui.NewMemoFunc(func() []client.Agent {
		current, _ := graph.Folded(b.kept.Get())
		return graph.SortBoard(p.App, p.Workspace(), current)
	}, nil)
	return b
}

// go to the board with some of its query changed.
func (b *boardView) query(patch map[string]string) { b.p.Go(nui.BoardQuery(b.p, patch)) }

func (b *boardView) full() bool { return nui.Can(b.w(), "full") }

// noFilters is the query that clears them.
var noFilters = map[string]string{"project": "", "status": "", "agent": "", "device": ""}

func view(p *nui.Page) {
	b := newBoardView(p)
	// A "needs you" badge (nui.NeedsYouPath, or the old ?attention=1):
	// the approvals panel, open; on a phone the board's first view, which
	// begins with them.
	ui.Watch(func() bool { return p.Query("panel") == "approvals" || p.Query("attention") == "1" }, func(asked, _ bool) {
		if asked {
			b.st.tab.Set("approvals")
			b.st.fold(p.App, false)
			b.st.drawer.Set(!p.Phone) // where it docks it closes itself
			q := map[string]string{"panel": "", "attention": ""}
			if p.Phone {
				q["view"] = "" // Teams, which begins with what needs the person
			}
			p.Replace(nui.BoardQuery(p, q))
		}
	})
	if p.Phone {
		b.phone()
		return
	}
	ui.Show(func() bool { return b.w() == nil }, func() {
		nui.Panel().Style(style.Grow(1)).Children(func() { nui.Loading().Style(style.Padding(140, 0, 0, 0)) })
	}, b.desktop)
}

func (b *boardView) desktop() {
	st := b.st
	win := ui.Current().Size()
	bp := func() nui.BP { return nui.BPOf(win.Get().Width) }
	var root ui.Element
	width := func() float32 {
		if bp() != nui.BPW {
			return min(st.asideW.Get(), 300)
		}
		return st.asideW.Get()
	}
	docked := ui.NewMemo(func() bool {
		space := root.Size().Get().Width
		if space <= 0 {
			space = win.Get().Width - nui.NavW - 3*nui.InsetPx
		}
		return bp() >= nui.BPS && space-width()-nui.InsetPx >= contentMin
	})
	ui.Row().Ref(&root).Style(style.Grow(1), style.Gap(nui.InsetPx), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(nui.Gap)).Children(func() {
			nui.Glass(ui.Column().Style(style.Radius(nui.RSection), style.Overflow(style.Clip), style.MinHeight(0), style.MinWidth(0), style.Grow(1))).Label(nui.T("Agent graph")).Children(func() {
				b.section(func() bool { return !docked.Get() })
			})
			b.quotaStrip()
		})
		ui.Show(docked, func() {
			ui.Show(st.folded, b.foldedAside, func() { b.aside(width, func() bool { return bp() == nui.BPW }) })
		})
	})
	ui.Watch(func() bool { return docked.Get() && st.drawer.Get() }, func(both, _ bool) {
		if both {
			st.drawer.Set(false)
		}
	})
	b.drawer()
}

// section is the view chosen under the toolbar; narrow: the right panel is
// a drawer, which the toolbar opens.
func (b *boardView) section(narrow func() bool) {
	p := b.p
	empty := func() bool { w := b.w(); return w == nil || len(w.Tasks) == 0 && len(w.Drafts) == 0 }
	// Idle members are left out; every team's lead stays in its project
	// (graph.FilterAsleep).
	graphed := ui.NewMemoFunc(func() graphSet {
		return graphSetOf(b.w(), b.kept.Get(), graph.CurrentPrefs(p.App).ShowAsleep || slices.Contains(b.filters.Get().Status, "stopped") || graph.SearchQuery(p.App) != "")
	}, nil)
	hidden := func() int { return graphed.Get().hidden }
	notices := nui.PickList(p, func(w *client.Workspace) []string { return w.Notices })
	ui.Show(func() bool { return len(notices.Get()) > 0 }, func() {
		ui.Box().Style(style.Padding(barSpace+12, 14, 0, 14)).Children(func() { noticesView(notices) })
	})
	none := func() { nui.Empty(nui.T("No agents match the filters."), nil) }
	ui.DynamicOn(func() string {
		if empty() {
			return "empty"
		}
		return b.view.Get()
	}, func(view string) {
		switch view {
		case "empty":
			b.noTasks()
		case "columns":
			// The scroll starts under the bar (barSpace), so a card
			// scrolled up goes out of sight there instead of under it.
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(barSpace, 0, 0, 0)).Children(func() {
				nui.Scroll().Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 16, 16, 16)).Children(func() {
					ui.Show(func() bool { return len(b.agents.Get()) == 0 }, none, func() { columns(p, b.agents.Get) })
				})
			})
		case "timeline":
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(barSpace+12, 0, 0, 0)).Children(func() {
				ui.Show(func() bool { return len(b.agents.Get()) == 0 }, none, func() { timeline(p, b.agents.Get) })
			})
		default:
			b.graph(graphed, nil)
		}
	})
	b.toolbar(narrow, hidden)
}

// graphSet are the agents the graph shows, and how many idle ones it leaves
// out.
type graphSet struct {
	agents []client.Agent
	hidden int
}

func graphSetOf(w *client.Workspace, agents []client.Agent, idle bool) graphSet {
	if w == nil {
		return graphSet{}
	}
	kept, hidden := graph.FilterAsleep(agents, w.Attention, idle)
	return graphSet{kept, hidden}
}

// noTasks is a board with nothing on it yet.
func (b *boardView) noTasks() {
	p := b.p
	ui.Column().Style(style.Grow(1), style.Padding(64, 0, 0, 0)).Children(func() {
		nui.Empty(nui.T("No tasks yet"), func() {
			ui.Show(b.full, func() { graph.NewTaskButton(p) })
			// A fresh install: the phone, to approve from anywhere.
			ui.Show(func() bool { ok, _ := p.App.CanPairPhone(); return ok && nui.PairedPhones(b.w()) == 0 }, func() {
				ui.Text(nui.T("Pair your phone to approve from anywhere")).Style(style.TextAlign(style.Center), style.FontSize(nui.FSSm), style.Margin(10, 0, 0, 0))
				nui.Btn(nui.T("Pair your phone"), "qrcode", nui.BtnDefault, nui.BtnSm).Style(style.Margin(6, 0, 0, 0)).OnClick(p.App.OpenPairPhone)
			})
		})
	})
}

// graph draws the graph view in the board's section, filling it below the
// toolbar (package board/graph); on a phone, full screen, with a button to
// close it (onClose).
func (b *boardView) graph(set *ui.Memo[graphSet], onClose func()) {
	k := nui.Tok()
	ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		graph.View(b.p, func() []client.Agent { return set.Get().agents }, func() int { return set.Get().hidden })
		if onClose != nil {
			nui.Glass(ui.ButtonBase().Style(style.Position(style.Absolute), style.Top(12), style.Right(12), style.Width(44), style.Height(44), style.Radius(22))).
				Style(style.Background(barBG()), style.TextColor(k.Text), style.ZIndex(20)).Label(nui.T("Close")).
				Children(func() { nui.Icon("xmark", 16) }).OnClick(onClose)
		}
	})
}

// barBG is the glass of what floats over the board: denser, over the
// window's tint.
func barBG() style.Color { k := nui.Tok(); return k.GlassBG.Over(k.WindowTint) }

// tasksIn are the tasks of the projects chosen: a task's project is found
// as the filters find an agent's (nui.BoardProjects), so a team whose
// project is not listed stays under Unsorted rather than drop off.
func tasksIn(w *client.Workspace, tasks []client.Task, projects []string) []client.Task {
	po := nui.NewBoardProjects(w)
	return slices.DeleteFunc(slices.Clone(tasks), func(t client.Task) bool { return !slices.Contains(projects, po.Task(t)) })
}

// noticesView say what the source cannot show (ui.tsx Notices).
func noticesView(list *ui.Memo[[]string]) {
	k := nui.Tok()
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.For(list, func(n string) string { return n }, func(n string) {
			kit.Card().Style(style.Direction(style.Horizontal), style.Gap(8), style.Padding(10, 12), style.Align(style.Start)).Children(func() {
				nui.Icon("bolt", 13).Style(style.TextColor(k.Text2))
				ui.Text(n).Style(style.FontSize(nui.FSXs), style.LineHeight(1.5), style.TextColor(k.Text2), style.Grow(1), style.MinWidth(0))
			})
		})
	})
}
