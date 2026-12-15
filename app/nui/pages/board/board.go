// Package board is the native Team board (frontend/src/pages/board.tsx):
// every project's agents in one glass section, as a graph, a timeline or
// columns, under the board's own toolbar (the view switch, the filters,
// the sort, New team); the subscriptions' quotas on a glass strip under
// it; approvals and team messages in the glass panel on the right (a
// drawer when the window is narrow). On a phone: the approvals that swipe,
// and the tasks by project, the graph one tap away.
//
// The graph view is package board/graph's; the toolbar's sort and layout
// menu change its Prefs, which the timeline and columns follow too.
package board

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
	"paddock/app/nui/pages/board/graph"
)

func init() {
	nui.Register(nui.PageDef{Head: "board", Title: "Team board", OwnStage: true, PhoneLeadRow: true, View: view})
}

// graphView draws the graph view in the board's section, filling it
// below the toolbar (package board/graph); on a phone, full screen, with
// a button to close it.
// asleepHidden says, at the graph's bottom left, how many agents asleep
// it leaves out, with Show beside it: hidden only in the Layout menu, a
// project whose agents were all asleep was simply missing.
func asleepHidden(c *ui.Context, p *nui.Page, n int) {
	if n <= 0 {
		return
	}
	k := nui.Tok(c)
	h := float32(32)
	if p.Phone {
		h = 44
	}
	nui.Glass(c, ui.Row(c.Key("asleep-hidden")).Absolute().Left(16).Bottom(16).Height(h).Padding(0, 4, 0, 12).Gap(6).
		Radius(nui.RBtn).AlignItems(ui.Center)).Background(over(k.GlassBG, k.WindowTint)).ZIndex(11).Children(func() {
		nui.Icon(c, "moon", 13).TextColor(k.Text3)
		ui.Text(c, nui.T("{0} asleep hidden", n)).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
		if nui.Btn(c, nui.T("Show"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			graph.SetPrefs(p.App, func(pr *graph.Prefs) { pr.ShowAsleep = true })
		}
	})
}

func graphView(c *ui.Context, p *nui.Page, agents []client.Agent, onClose func()) {
	k := nui.Tok(c)
	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		graph.View(c, p, agents)
		if onClose != nil {
			b := nui.Glass(c, ui.ButtonBase(c).Absolute().Top(12).Right(12).Size(44, 44).Radius(22).Center()).
				Background(over(k.GlassBG, k.WindowTint)).TextColor(k.Text).Label(nui.T("Close")).ZIndex(20)
			b.Children(func() { nui.Icon(c, "xmark", 16) })
			if b.Clicked() {
				onClose()
			}
		}
	})
}

// state is the board's own, kept while the app runs.
type state struct {
	asideW float32         // the right panel's width at W, dragged 300…380
	folded bool            // the right panel folded to its edge (the person's choice, kept)
	tab    string          // "" (approvals when any wait) | "approvals" | "messages"
	drawer bool            // the right panel shown as a drawer
	msg    string          // the composer's text
	msgAts nui.Attachments // and what it attaches
	more   bool            // the toolbar's ⋯ menu
	open   map[string]bool
	tl     timelineState
	cols   columnsState
}

const contentMin = 480

// barSpace is the room the toolbar takes at the top of the section (its
// 12 of margin and 48 of height): the columns and the timeline start
// under it. The graph alone runs beneath the bar, its canvas keeping
// cards out of it (graph/camera.go).
const barSpace = barTop + barH

const (
	barTop = 12 // the toolbar's distance from the section's top
	barH   = 48 // and its height: one row at every width (it folds, never wraps)
)

func view(c *ui.Context, p *nui.Page) {
	persist(p.App)
	w := p.Workspace()
	// A "needs you" badge (nui.NeedsYouPath, or the old ?attention=1):
	// the approvals panel, open; on a phone the 需要你 segment, the
	// board's first.
	if p.Query("panel") == "approvals" || p.Query("attention") == "1" {
		openApprovals(p)
		p.Replace(nui.BoardQuery(p, map[string]string{"panel": "", "attention": ""}))
	}
	if p.Phone {
		phoneBoard(c, p, w)
		return
	}
	if w == nil {
		nui.Panel(c).Grow(1).Children(func() { nui.Loading(c).PaddingTop(140) })
		return
	}
	winW, _ := c.Size()
	bp := nui.BPOf(winW)
	root := ui.Row(c).Grow(1).Gap(nui.InsetPx).MinHeight(0).AlignItems(ui.Stretch)
	space := root.Bounds().W
	if space <= 0 {
		space = winW - nui.NavW - 3*nui.InsetPx
	}
	aw := pageStateOf(p.App).st.asideW
	if bp != nui.BPW {
		aw = min(aw, 300)
	}
	docked := bp >= nui.BPS && space-aw-nui.InsetPx >= contentMin
	if docked {
		pageStateOf(p.App).st.drawer = false
	}
	f := nui.BoardFiltersOf(p)
	viewName := p.Query("view")
	if viewName != "columns" && viewName != "timeline" {
		viewName = "graph"
	}
	keep := f.Keep(w)
	all := w.Agents
	if keep != nil {
		all = nil
		for _, a := range w.Agents {
			if keep(a) {
				all = append(all, a)
			}
		}
	}
	// Hand-off history is no agent of its own: the columns and the
	// timeline leave it out (the graph folds it into its successor).
	current, _ := graph.Folded(all)
	agents := graph.SortAgents(current, graph.CurrentPrefs(p.App).Sort, nui.ApprovalsOf(w))
	tasks := nui.SortTasks(w)
	if len(f.Project) > 0 {
		tasks = tasksIn(w, tasks, f.Project)
	}
	// The composer talks to the busiest team in view.
	var cur *client.Task
	for i := range tasks {
		for _, a := range agents {
			if a.TaskID == tasks[i].ID && cur == nil {
				cur = &tasks[i]
			}
		}
	}
	if cur == nil && len(tasks) > 0 {
		cur = &tasks[0]
	}
	root.Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(nui.Gap).Children(func() {
			sec := nui.Glass(c, ui.Column(c).Radius(nui.RSection).Clip().MinHeight(0).MinWidth(0).Grow(1)).Label(nui.T("Agent graph"))
			sec.Children(func() {
				if len(w.Notices) > 0 {
					ui.Box(c).Padding(barSpace+12, 14, 0, 14).Children(func() { Notices(c, w.Notices) })
				}
				switch {
				case len(w.Tasks) == 0 && len(w.Drafts) == 0:
					ui.Column(c).Grow(1).PaddingTop(64).Children(func() {
						nui.Empty(c, nui.T("No tasks yet"), func() {
							graph.NewTaskButton(c, p)
							// A fresh install: the phone, to approve from anywhere.
							if ok, _ := p.App.CanPairPhone(); ok && nui.PairedPhones(w) == 0 {
								ui.Text(c, nui.T("Pair your phone to approve from anywhere")).TextAlign(ui.Center).FontSize(nui.FSSm).Margin(10, 0, 0, 0)
								if nui.Btn(c, nui.T("Pair your phone"), "qrcode", nui.BtnDefault, nui.BtnSm).Margin(6, 0, 0, 0).Clicked() {
									p.App.OpenPairPhone()
								}
							}
						})
					})
				case viewName == "columns":
					// The scroll starts under the bar (barSpace), so a card
					// scrolled up goes out of sight there instead of under it.
					ui.Column(c).Grow(1).MinHeight(0).PaddingTop(barSpace).Children(func() {
						nui.Scroll(c).Grow(1).MinHeight(0).Padding(4, 16, 16, 16).Children(func() {
							if len(agents) == 0 {
								nui.Empty(c, nui.T("No agents match the filters."), nil)
								return
							}
							columns(c, p, w, agents)
						})
					})
				case viewName == "timeline":
					ui.Column(c).Grow(1).MinHeight(0).PaddingTop(barSpace + 12).Children(func() {
						if len(agents) == 0 {
							nui.Empty(c, nui.T("No agents match the filters."), nil)
							return
						}
						timeline(c, p, w, agents)
					})
				default:
					showAsleep := graph.CurrentPrefs(p.App).ShowAsleep ||
						containsStr(f.Status, "stopped") ||
						graph.SearchQuery(p.App) != ""
					graphAgents, hiddenAsleep := graph.FilterAsleep(all, w.Attention, showAsleep)
					// drafts are the Graph's alone (graph/prefs.go): with any, it
					// draws, so one the "＋ New" menu made here shows
					if len(graphAgents) == 0 && hiddenAsleep > 0 && len(w.Drafts) == 0 {
						ui.Column(c).Grow(1).PaddingTop(64).Children(func() {
							nui.Empty(c, nui.T("All agents are asleep"), func() {
								if nui.Btn(c, nui.T("Show {0} asleep", hiddenAsleep), "moon", nui.BtnDefault, nui.BtnSm).Clicked() {
									graph.SetPrefs(p.App, func(pr *graph.Prefs) { pr.ShowAsleep = true })
								}
							})
						})
						graph.NewMenuHost(c, p)
					} else {
						graphView(c, p, graphAgents, nil)
						asleepHidden(c, p, hiddenAsleep)
					}
					toolbar(c, p, w, f, viewName, !docked, hiddenAsleep)
					return
				}
				// no Graph drawn: the toolbar's "＋ New" opens its menu here
				graph.NewMenuHost(c, p)
				toolbar(c, p, w, f, viewName, !docked, 0)
			})
			quotaStrip(c, p, w)
		})
		if docked && pageStateOf(p.App).st.folded {
			foldedAside(p.App, c, w)
		} else if docked {
			aside(c, p, w, cur, aw, bp == nui.BPW)
		}
	})
	if !docked && pageStateOf(p.App).st.drawer {
		drawer(c, p, w, cur)
	}
}

// tasksIn are the tasks of the projects chosen: a task's project is found
// as the filters find an agent's (nui.BoardProjects), so a team whose
// project is not listed stays under Unsorted rather than drop off.
func tasksIn(w *client.Workspace, tasks []client.Task, projects []string) []client.Task {
	po := nui.NewBoardProjects(w)
	var in []client.Task
	for _, t := range tasks {
		if containsStr(projects, po.Task(t)) {
			in = append(in, t)
		}
	}
	return in
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Notices say what the source cannot show (ui.tsx Notices).
func Notices(c *ui.Context, list []string) {
	k := nui.Tok(c)
	ui.Column(c).Gap(4).Children(func() {
		for _, n := range list {
			kit.Card(c.Key(n)).Row().Gap(8).Padding(10, 12).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "bolt", 13).TextColor(k.Text2)
				ui.Text(c, n).FontSize(nui.FSXs).LineHeight(1.5).TextColor(k.Text2).Grow(1).MinWidth(0)
			})
		}
	})
}

// ── Quota strip ────────────────────────────────────────────

func quotaStrip(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	var accts []client.Account
	for _, a := range w.Accounts {
		if len(a.Windows) > 0 {
			accts = append(accts, a)
		}
	}
	if len(accts) == 0 {
		return
	}
	strip := nui.Glass(c, ui.ButtonBase(c.Key("quota-strip")).Radius(nui.RStrip).Padding(10, 14).Gap(10).Shrink(0).Justify(ui.Start)).
		Label(nui.T("Subscription quotas")).Cursor(ui.CursorDefault)
	// As many accounts as keep their names whole (about 170 each, last
	// frame's width): a narrow window shows fewer, not six cut to "Clau…".
	// The ones left out are counted at the end ("+2"): the strip opens
	// Quotas, where they all are.
	most := 6
	if bw := strip.Bounds().W; bw > 0 {
		most = max(2, min(6, int((bw-100)/170)))
	}
	hidden := max(0, len(accts)-most)
	accts = accts[:min(len(accts), most)]
	strip.Children(func() {
		ui.Text(c, nui.T("Quota")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
		for _, a := range accts {
			q, _ := nui.Tightest(a.Windows)
			pct := 0.0
			right := ""
			if q.Kind == "balance" {
				cur := "$"
				if q.Currency == "CNY" {
					cur = "¥"
				}
				right = fmt.Sprintf("%s%.0f", cur, q.Balance)
			} else {
				pct = q.UsedPercent
				right = nui.T("{0}% left", int(math.Max(0, math.Round(100-pct)))) // as Routing and Subscriptions say it
			}
			col := nui.VendorColor(a.Icon, k.Accent)
			switch {
			case pct >= 95:
				col = k.Red
			case pct >= 80:
				col = k.Orange
			}
			ui.Column(c.Key(a.ID)).Grow(1).Basis(0).MinWidth(0).Gap(4).Tooltip(a.Label).Children(func() {
				ui.Row(c).Gap(4).Children(func() {
					nui.Logo(c, a.Icon, a.Provider, 11)
					ui.Text(c, a.Label).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
					ui.Spacer(c)
					ui.Text(c, right).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
				})
				kit.Fill(ui.Box(c).Height(5), k.Track, 3).Clip().Children(func() {
					kit.Fill(ui.Box(c).HeightPercent(100).WidthPercent(float32(max(0, 100-pct))), col, 3)
				})
				foot := nui.T(windowName(q.Kind))
				if r := nui.ResetText(q.ResetAt); r != "" {
					foot += " · " + r
				}
				ft := ui.Text(c, foot).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
				if tip := nui.ResetTip(q.ResetAt); tip != "" {
					ft.Tooltip(a.Label + " · " + tip)
				}
			})
		}
		if hidden > 0 {
			ui.Text(c, "+"+strconv.Itoa(hidden)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0).
				Tooltip(nui.T("{0} more accounts", hidden))
		}
	})
	if strip.Clicked() {
		p.Go("/quotas")
	}
}

func windowName(kind string) string {
	if n, ok := nui.WindowNames[kind]; ok {
		return n
	}
	return kind
}

// ── The aside: approvals and team messages ──────────────────

func aside(c *ui.Context, p *nui.Page, w *client.Workspace, task *client.Task, width float32, grip bool) {
	k := nui.Tok(c)
	panel := nui.Panel(c).Width(width).Shrink(0).Padding(16).Gap(12).Label(nui.T("Approvals and team messages"))
	panel.Children(func() {
		asideBody(c, p, w, task, panel, true)
		if grip {
			g := ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(6).Cursor(ui.CursorResizeEW).Label(nui.T("Resize"))
			if dx, _, held := g.Dragged(); held {
				pageStateOf(p.App).st.asideW = max(300, min(380, pageStateOf(p.App).st.asideW-dx))
			}
			if g.Hovered() {
				g.Background(k.AccentLine)
			}
		}
	})
}

// foldedW is the right panel folded to its edge.
const foldedW = 48

// foldedAside is the right panel folded (the person's choice, kept; it
// never folds by itself): a narrow edge with the count of approvals
// waiting, which opens it on a click.
func foldedAside(a *nui.App, c *ui.Context, w *client.Workspace) {
	k := nui.Tok(c)
	n := len(approvals.Waiting(a, w, nil))
	label := nui.T("Show approvals and team messages")
	b := nui.Glass(c, ui.ButtonBase(c).Width(foldedW).Shrink(0).Radius(nui.RPanel).Padding(16, 0).Gap(12).
		Column().AlignItems(ui.Center).Justify(ui.Start)).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	b.Children(func() {
		nui.Icon(c, "sidebar.right", 16).TextColor(k.Text2)
		if n > 0 {
			nui.Badge(c, n, 20).Tooltip(nui.T("Awaiting approval · {0}", n))
		}
	})
	if b.Clicked() {
		pageStateOf(a).st.folded = false
	}
}

// openApprovals shows the approvals panel on its approvals tab: unfolded
// where it docks, as the drawer where it does not (the board's next
// frame decides which; the drawer closes itself where it docks).
func openApprovals(p *nui.Page) {
	st := pageStateOf(p.App).st
	st.tab, st.folded = "approvals", false
	if !p.Phone {
		st.drawer = true
	}
}

func drawer(c *ui.Context, p *nui.Page, w *client.Workspace, task *client.Task) {
	k := nui.Tok(c)
	ui.Overlay(c, func() {
		winW, _ := c.Size()
		scrim := ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(k.ScrimSoft)
		if scrim.Clicked() {
			pageStateOf(p.App).st.drawer = false
		}
		d := nui.Glass(c, ui.Column(c).Absolute().Top(nui.InsetPx).Right(nui.InsetPx).Bottom(nui.InsetPx).
			Width(min(360, winW-48)).Radius(nui.RPanel).Padding(16).Gap(12).Clip()).Background(k.SheetBG).
			Label(nui.T("Approvals and team messages"))
		d.Children(func() {
			ui.Row(c).Justify(ui.End).Shrink(0).Children(func() {
				if nui.IconBtn(c, "xmark", nui.T("Close"), 14).Clicked() {
					pageStateOf(p.App).st.drawer = false
				}
			})
			asideBody(c, p, w, task, d, false)
		})
		if c.Shortcut(0, ui.KeyEscape) {
			pageStateOf(p.App).st.drawer = false
		}
	})
}

func asideBody(c *ui.Context, p *nui.Page, w *client.Workspace, task *client.Task, panel ui.Element, foldable bool) {
	n := len(approvals.Waiting(p.App, w, nil))
	cur := pageStateOf(p.App).st.tab
	if cur != "approvals" && cur != "messages" {
		cur = "messages"
		if n > 0 {
			cur = "approvals"
		}
	}
	// Two tabs: the approval queue (all projects; questions too) and the
	// team's messages (.seg.asidetabs); docked, the fold at the end of
	// their row (foldedAside).
	ui.Row(c).Gap(6).Margin(0, -6).Shrink(0).Children(func() {
		tabsRow(c, p, cur, n)
		if foldable {
			label := nui.T("Fold approvals and team messages")
			if nui.IconBtn(c, "sidebar.right", label, 16).Shrink(0).Clicked() {
				pageStateOf(p.App).st.folded = true
			}
		}
	})
	if task != nil && task.Lead != "" && nui.Can(w, "full") && p.App.CanReclaimMembers() {
		if nui.Btn(c, nui.T("Close all idle"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			p.App.ReclaimMembers(task.ID, "")
		}
	}
	asideTab(c, p, w, task, panel, cur)
}

// tabPad is the least room beside a tab's word (a tab grows into more).
const tabPad = 2

func tabsRow(c *ui.Context, p *nui.Page, cur string, n int) {
	k := nui.Tok(c)
	nui.Frost(c, ui.Row(c).Padding(3).Gap(2).Radius(10).Grow(1).MinWidth(0)).Children(func() {
		tab := func(id, label string, badge int, tip string) {
			// as wide as its word at least: a tab cut to "Team" (团队) names
			// nothing
			b := ui.ButtonBase(c.Key(id)).Grow(1).Shrink(0).Height(26).Padding(0, tabPad).Gap(4).Radius(nui.RTab).Label(label)
			if tip != "" {
				b.Tooltip(tip)
			}
			on := cur == id
			if on {
				b.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow)
			} else if b.Hovered() {
				b.Background(k.Hover)
			}
			b.Children(func() {
				t := ui.Text(c, label).FontSize(nui.FSSm).SingleLine()
				if on {
					t.FontWeight(600).TextColor(k.Text)
				} else {
					t.TextColor(k.Text2)
				}
				if badge > 0 {
					nui.Badge(c, badge, 17)
				}
			})
			if b.Clicked() {
				pageStateOf(p.App).st.tab = id
			}
		}
		tab("approvals", nui.T("Approvals"), n, nui.T("↑↓ select · ⏎ allow · ⌘⏎ always allow · ⌫ deny"))
		tab("messages", nui.T("Team messages"), 0, "")
	})
}

// asideTab is the approvals' or the team messages' tab.
func asideTab(c *ui.Context, p *nui.Page, w *client.Workspace, task *client.Task, panel ui.Element, cur string) {
	k := nui.Tok(c)
	if cur == "approvals" {
		nui.Scroll(c).Grow(1).MinHeight(0).Margin(0, -6).Padding(2, nui.Gutter(6), 6, 6).Children(func() {
			approvals.Queue(c, p, w, approvals.Opts{Keys: true})
		})
		l := ui.ButtonBase(c).Shrink(0).Justify(ui.Start).Label(nui.T("Remembered approvals"))
		l.Children(func() {
			t := ui.Text(c, nui.T("Remembered approvals")+" ›").FontSize(nui.FSXs).TextColor(k.AccentInk)
			if l.Hovered() {
				t.Underline()
			}
		})
		if l.Clicked() {
			pageStateOf(p.App).st.drawer = false
			p.Go("/settings?section=rules")
		}
		return
	}
	ui.Row(c).Children(func() {
		ui.Spacer(c)
		nui.Faint(c, nui.T("Live"))
	})
	feed(c, w)
	composer(c, p, w, task, panel)
}

func nameOf(w *client.Workspace, id string) string {
	switch id {
	case "you":
		return nui.T("You")
	case "*":
		return nui.T("Everyone")
	}
	if isSecretary(w, id) {
		return nui.T("Secretary Bot")
	}
	for _, a := range w.Agents {
		if a.ID == id {
			return nui.RoleName(a)
		}
	}
	return id
}

func feed(c *ui.Context, w *client.Workspace) {
	k := nui.Tok(c)
	list := w.Messages
	if len(list) > 12 {
		list = list[len(list)-12:]
	}
	if len(list) == 0 {
		ui.Text(c, nui.T("Messages between the team's agents show here")).FontSize(nui.FSSm).TextColor(k.Text3).Grow(1)
		return
	}
	icon := func(id string) (string, string) {
		for _, a := range w.Agents {
			if a.ID == id {
				return a.Icon, a.ProgramName
			}
		}
		return "", ""
	}
	sc := nui.Scroll(c).Grow(1).MinHeight(0).Gap(10)
	sc.Children(func() {
		for _, m := range list {
			m := m
			ui.Row(c.Key(m.ID)).Gap(10).AlignItems(ui.Start).Children(func() {
				if isSecretary(w, m.From) { // secretary.go: its mark is Paddock's
					nui.SecretaryAvatar(c, 24)
				} else {
					ic, _ := icon(m.From)
					nui.Mark(c, ic, nameOf(w, m.From), 24)
				}
				ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
					ui.RichText(c,
						ui.Span{Text: nameOf(w, m.From), Weight: 700, Color: k.Text, Size: nui.FSXs},
						ui.Span{Text: " → " + nameOf(w, m.To) + " · " + nui.Clock(m.Time), Color: k.Text3, Size: nui.FSXs})
					if m.Text != "" {
						nui.Frost(c, ui.Box(c).Padding(7, 10).Radius(4, 12, 12, 12).AlignSelf(ui.Start)).Children(func() {
							ui.Text(c, m.Text).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text)
						})
					}
					if len(m.Attachments) > 0 {
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for i, at := range m.Attachments {
								attachmentChip(c.Key(i), at)
							}
						})
					}
				})
			})
		}
	})
}

// attachmentChip is a file sent with a team message: its kind and type.
func attachmentChip(c *ui.Context, at client.Attachment) {
	k := nui.Tok(c)
	icon, kind := "doc", nui.T("File")
	if strings.HasPrefix(at.Mime, "image/") {
		icon, kind = "picture", nui.T("Image")
	}
	_, sub, _ := strings.Cut(at.Mime, "/")
	sub, _, _ = strings.Cut(sub, ";")
	if len(sub) > 0 && len(sub) <= 5 {
		kind += " · " + strings.ToUpper(sub)
	}
	kit.Well(c, ui.Row(c).Height(24).Padding(0, 8).Gap(5), nui.RTag).Shrink(0).Children(func() {
		nui.Icon(c, icon, 12).TextColor(k.Text2)
		ui.Text(c, kind).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
	})
}

// composer is the team messages' composer: "@name …" goes to that agent,
// anything else to the lead; the paperclip, a drop or a paste attaches
// images and files (32 MB each), which go with the message (agentd copies
// them into each recipient's directory).
func composer(c *ui.Context, p *nui.Page, w *client.Workspace, task *client.Task, panel ui.Element) {
	if !nui.Can(w, "full") || task == nil || task.Lead == "" {
		return
	}
	send := func() {
		text := strings.TrimSpace(pageStateOf(p.App).st.msg)
		to, body := "", text
		if strings.HasPrefix(text, "@") {
			name, rest, ok := strings.Cut(text[1:], " ")
			if ok {
				for _, a := range w.Agents {
					if a.TaskID == task.ID && !nui.IsHistory(a) && (strings.EqualFold(a.Name, name) || strings.EqualFold(nui.RoleName(a), name)) {
						to, body = a.ID, strings.TrimSpace(rest)
					}
				}
			}
		}
		files := pageStateOf(p.App).st.msgAts.Files()
		if body == "" && len(files) == 0 {
			return
		}
		id := task.ID
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.TeamAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return ops.SendTeam(ctx, id, to, body, files...)
		}, func() { pageStateOf(p.App).st.msg, pageStateOf(p.App).st.msgAts = "", nui.Attachments{} })
	}
	box := kit.Field(c, ui.Column(c).Padding(0, 6, 0, 12), nui.RTile).Shrink(0)
	pageStateOf(p.App).st.msgAts.Drop(c, p.App, panel)
	box.Children(func() {
		if len(pageStateOf(p.App).st.msgAts.List) > 0 {
			ui.Column(c).Gap(6).Padding(6, 0, 2, 0).Children(func() { nui.AttachmentsView(c, &pageStateOf(p.App).st.msgAts) })
		}
		ui.Row(c).Height(36).Gap(4).Children(func() {
			in := ui.TextInput(c, &pageStateOf(p.App).st.msg).Placeholder(nui.T("Message the team, @ to mention an agent")).Label(nui.T("Message the team")).
				FontSize(nui.FSSm).Grow(1).MinWidth(0).Background(ui.Transparent).Border(0, ui.Transparent)
			in.OnPaste(pageStateOf(p.App).st.msgAts.Paste(c, p.App))
			if in.Submitted() {
				send()
			}
			if nui.IconBtn(c, "paperclip", nui.T("Attach images or files"), 16).Clicked() {
				pageStateOf(p.App).st.msgAts.Pick(p.App, false)
			}
		})
	})
}

// ── Phone: trees by project, folded, the graph one tap away ──

func phoneBoard(c *ui.Context, p *nui.Page, w *client.Workspace) {
	// The graph is a page of its own on a phone (/board?view=graph, of one
	// project with &project=): the system's back button leaves it, and it
	// has the screen, without the bar of tabs.
	if p.Query("view") == "graph" {
		p.SetTitle(nui.T("Graph"))
		p.Route.HideTabs()
		if w == nil {
			nui.Loading(c)
			return
		}
		var only []string
		if id := p.Query("project"); id != "" {
			only = []string{id}
		}
		ui.Column(c).Height(func() float32 { _, h := c.Size(); return h - 32 }()).Children(func() {
			var in []client.Agent
			keep := nui.BoardFilters{Project: only}.Keep(w)
			for _, a := range w.Agents {
				if keep == nil || keep(a) {
					in = append(in, a)
				}
			}
			in, hidden := graph.FilterAsleep(in, w.Attention, graph.CurrentPrefs(p.App).ShowAsleep)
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
			graphView(c, p, in, onClose)
			asleepHidden(c, p, hidden)
		})
		return
	}
	// The phone's board is a tab like the others (SPEC §3): the large
	// title "Board" with Filter and New beside it, the view switch across
	// the width under it. The sample workspace is in the filter sheet, not
	// beside the title; the Secretary Bot is on the Overview and pinned in
	// Conversations, not here.
	can := w != nil && nui.Can(w, "full")
	ps := phoneStateOf(p.App)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		nui.PhoneTitle(c, p, nui.T("Board"))
		ui.Spacer(c)
		f := nui.IconBtn(c, "filter", nui.T("Filters"), 18)
		if nui.BoardFiltersOf(p).Any() {
			f.TextColor(nui.Tok(c).AccentInk)
		}
		if f.Clicked() {
			ps.filters = true
		}
		// The shared "＋ New" menu (newmenu), a sheet on a phone.
		if can && nui.Btn(c, nui.T("New"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
			p.App.OpenNew(nui.NewAt{})
		}
	})
	if w == nil {
		nui.Loading(c)
		return
	}
	phoneFilterSheet(c, p, w, ps)
	waiting := client.NeedsYouOf(w) // the one number (the tab's badge too)
	needs := nui.T("Needs you")
	if waiting > 0 {
		needs += " " + fmt.Sprint(waiting)
	}
	view := p.Query("view")
	if view != "timeline" && view != "columns" {
		view = "needs"
	}
	chosen := view
	if nui.SegFull(c.Key("phone-views"), &chosen, []nui.Option{{Value: "needs", Label: needs}, {Value: "graph", Label: nui.T("Graph")},
		{Value: "timeline", Label: nui.T("Timeline")}, {Value: "columns", Label: nui.T("Columns")}}).Changed() {
		switch chosen {
		case "graph":
			// The graph has the screen (a page of its own, above).
			p.Go(nui.BoardQuery(p, map[string]string{"view": "graph"}))
		case "needs":
			p.Replace(nui.BoardQuery(p, map[string]string{"view": ""}))
		default:
			p.Replace(nui.BoardQuery(p, map[string]string{"view": chosen}))
		}
	}
	tasks := nui.SortTasks(w)
	f := nui.BoardFiltersOf(p)
	if len(f.Project) > 0 {
		tasks = tasksIn(w, tasks, f.Project)
	}
	ui.Column(c).Gap(12).Children(func() {
		if nui.Unpaired(p) {
			nui.PairCard(c, p) // no Hub yet (or the sample): how to pair, first
		}
		if view == "timeline" || view == "columns" {
			agents := phoneAgents(p, w)
			if len(agents) == 0 {
				nui.Empty(c, nui.T("No agents match the filters."), nil)
				return
			}
			if view == "columns" {
				columns(c, p, w, agents)
				return
			}
			ui.Column(c).Height(560).Children(func() { timeline(c, p, w, agents) })
			return
		}
		approvals.Phone(c, p, w)
		if len(w.Notices) > 0 {
			Notices(c, w.Notices)
		}
		if len(tasks) == 0 {
			if w.Hub.Online || w.Source == "mock" { // an unreachable Hub's tasks are unknown, not none
				nui.Empty(c, nui.T("No tasks yet"), func() {
					ui.Text(c, nui.T("Start a team here, or open a conversation on your Hub.")).
						FontSize(nui.FSSm).TextColor(nui.Tok(c).Text2).TextAlign(ui.Center).Wrap().MaxWidth(320)
					ui.Row(c).Gap(8).MarginTop(6).Children(func() {
						if can && nui.Btn(c, nui.T("New"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
							p.App.OpenNew(nui.NewAt{})
						}
						if nui.Btn(c, nui.T("Conversations"), "bubble", nui.BtnDefault, nui.BtnSm).Clicked() {
							p.Go("/sessions")
						}
					})
				})
			}
			return
		}
		phoneTasks(c, p, w, tasks)
	})
}

// phoneState is the phone board's own: whether its filter sheet is up.
type phoneState struct{ filters bool }

func phoneStateOf(a *nui.App) *phoneState {
	return nui.StateOf(a, "board.phone", func() *phoneState { return &phoneState{} })
}

// phoneAgents are the agents the phone's timeline and columns show: the
// filters', with hand-off history folded away (as the computer's views).
func phoneAgents(p *nui.Page, w *client.Workspace) []client.Agent {
	all := w.Agents
	if keep := nui.BoardFiltersOf(p).Keep(w); keep != nil {
		all = nil
		for _, a := range w.Agents {
			if keep(a) {
				all = append(all, a)
			}
		}
	}
	current, _ := graph.Folded(all)
	return graph.SortAgents(current, graph.CurrentPrefs(p.App).Sort, nui.ApprovalsOf(w))
}

// phoneFilterSheet is the phone board's filters, a sheet from the bottom:
// which projects show, and the sample workspace (shown, and left, here).
func phoneFilterSheet(c *ui.Context, p *nui.Page, w *client.Workspace, ps *phoneState) {
	kit.Sheet(c.Key("board-filters"), &ps.filters, nui.T("Filters"), func() {
		k := nui.Tok(c)
		f := nui.BoardFiltersOf(p)
		nui.GroupHead(c, nui.T("Projects"))
		nui.CardList(c, func() {
			row := func(label string, on bool, click func()) {
				b := ui.ButtonBase(c.Key("f-"+label)).MinHeight(44).Padding(0, 14).Gap(10).Justify(ui.Start).Label(label)
				b.Children(func() {
					ui.Text(c, label).FontSize(15).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
					if on {
						nui.Icon(c, "checkmark", 15).TextColor(k.AccentInk)
					}
				})
				if b.Clicked() {
					click()
				}
			}
			row(nui.T("All projects"), len(f.Project) == 0, func() { p.Replace(nui.BoardQuery(p, map[string]string{"project": ""})) })
			list := w.Projects
			if hasUnsorted(w) {
				list = append(slices.Clone(list), client.Project{ID: nui.NoProject, Name: nui.T("Unsorted")})
			}
			for _, pr := range list {
				pr := pr
				on := containsStr(f.Project, pr.ID)
				row(pr.Name, on, func() {
					var next []string
					for _, id := range f.Project {
						if id != pr.ID {
							next = append(next, id)
						}
					}
					if !on {
						next = append(next, pr.ID)
					}
					p.Replace(nui.BoardQuery(p, map[string]string{"project": strings.Join(next, ",")}))
				})
			}
		})
		if w.Source == "mock" {
			nui.GroupHead(c, nui.T("Sample workspace"))
			nui.CardList(c, func() {
				nui.SettingRow(c, nui.T("Sample workspace"), nui.T("A sample team at work. Nothing runs."), func() {
					if nui.Btn(c, nui.T("Leave the sample"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						ps.filters = false
						p.App.SetSource("hub")
					}
				})
			})
		}
	}, nil)
}

func phoneTasks(c *ui.Context, p *nui.Page, w *client.Workspace, tasks []client.Task) {
	k := nui.Tok(c)
	if nui.Btn(c, nui.T("Show the graph"), "board", nui.BtnDefault, nui.BtnMd).Height(44).Clicked() {
		p.Go("/board?view=graph")
	}
	// each task under its project as the filters find it (tasksIn): one
	// whose project is not listed goes under Unsorted, not under its id
	po := nui.NewBoardProjects(w)
	var projects []string
	projOf := map[string]string{}
	for _, t := range tasks {
		pid := po.Task(t)
		projOf[t.ID] = pid
		if !containsStr(projects, pid) {
			projects = append(projects, pid)
		}
	}
	pname := func(id string) string { return nui.ProjectName(w, id) }
	for _, pid := range projects {
		pid := pid
		ui.Column(c.Key(pid)).Gap(8).Children(func() {
			ui.Row(c).PaddingTop(4).Children(func() {
				ui.Text(c, pname(pid)).FontSize(15).FontWeight(600).LetterSpacing(.3).TextColor(k.Text3).Grow(1).SingleLine()
				if nui.Btn(c, nui.T("Graph"), "board", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.Go("/board?view=graph&project=" + pid)
				}
			})
			for _, pr := range w.Projects {
				if mark := nui.ProjectMark(pr); pr.ID == pid && mark != "" {
					ui.Text(c, mark).FontSize(13).TextColor(k.Orange).SingleLine().MarginTop(-6)
				}
			}
			for _, t := range tasks {
				if projOf[t.ID] != pid {
					continue
				}
				t := t
				var team []client.Agent
				items := client.AttentionForTask(w, t.ID)
				cost, workers := 0.0, 0
				for _, a := range w.Agents {
					if a.TaskID == t.ID && !nui.IsHistory(a) {
						team = append(team, a)
						if a.Role != client.RoleAdvisor {
							workers++
						}
						cost += a.CostUSD
					}
				}
				open := pageStateOf(p.App).st.open[t.ID]
				nui.Glass(c, ui.Column(c.Key(t.ID)).Radius(nui.RStrip).Padding(12).Gap(6)).Children(func() {
					head := ui.ButtonBase(c).Gap(8).MinHeight(44).Justify(ui.Start).Label(t.Title)
					head.Children(func() {
						nui.StatusDot(c, t.Status, 8)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, t.Title).FontSize(16).FontWeight(600).TextColor(k.Text).SingleLine()
							ui.Text(c, agentsText(workers)+" · "+nui.Money(cost)+" · "+nui.Ago(t.Updated)).FontSize(13).TextColor(k.Text3).SingleLine()
						})
						if n := len(client.ActionableAttention(items)); n > 0 {
							nui.Badge(c, n, 20).Tooltip(nui.T("Needs your attention · {0}", n))
						}
						icon := "chevron.right"
						if open {
							icon = "chevron.down"
						}
						nui.Icon(c, icon, 12).TextColor(k.Text2)
					})
					if head.Clicked() {
						pageStateOf(p.App).st.open[t.ID] = !open
					}
					if !open {
						return
					}
					// A row of its own, a finger high: as a small button under
					// the head it was easy to miss, and its tap opened or
					// closed the card.
					if t.Lead != "" && nui.Can(w, "full") && p.App.CanReclaimMembers() &&
						nui.Btn(c.Key("close-idle"), nui.T("Close all idle"), "", nui.BtnDefault, nui.BtnMd).
							Height(44).FillWidth().Clicked() {
						p.App.ReclaimMembers(t.ID, "")
					}
					for _, item := range items {
						nui.AttentionRow(c, p, item)
					}
					for _, a := range team {
						if a.Role == client.RoleSubagent {
							continue
						}
						a := a
						row := nui.Frost(c, ui.ButtonBase(c.Key(a.ID)).Radius(nui.RTile).Padding(8, 10).Gap(8).Justify(ui.Start).MinHeight(44)).Label(graph.CardName(a))
						row.Children(func() {
							nui.Mark(c, a.Icon, a.ProgramName, 24)
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, graph.CardName(a)+" · "+a.ProgramName).FontWeight(600).TextColor(k.Text).SingleLine()
								nui.Faint(c, nui.ShortPaths(a.Activity)).SingleLine()
							})
							if n := len(client.AttentionForSession(w, a.ID)); n > 0 {
								nui.Badge(c, n, 20).Tooltip(nui.T("Needs your attention · {0}", n))
							} else {
								nui.StatePill(c, a, w)
							}
							if a.Mode == "bypass" {
								nui.Pill(c, nui.Bypass(), nui.ToneGold)
							}
						})
						if row.Clicked() {
							nui.OpenAgent(p.App, a, nui.CmdClick(row))
						}
					}
				})
			}
		})
	}
}

// agentsText counts agents: "1 agent", "3 agents".
func agentsText(n int) string { return nui.AgentsText(n) }
