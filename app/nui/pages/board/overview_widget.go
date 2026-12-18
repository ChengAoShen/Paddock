package board

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// The board's widgets on the Overview (SPEC §2.1): what needs you, what
// runs, the timeline and the columns' counts; the organization is in
// overview_org.go. The Overview only places them.
//
// Counts come from one source: a task's column is client.BoardSummary
// (the snapshot's task State through agents.PhaseOf, as on the board);
// agents' numbers are Workspace.Counts (agents.Count), as in the tray and
// the sidebar. "Needs you" lists the items of w.Attention that need the
// person (client.NeedsYouItems: approvals, questions, blocked, deadline
// risk), the one number the sidebar, the top bar and the tray show too
// (client.NeedsYouOf). An approval's row opens the same card that
// answers it on the board and in the conversation (approvals.Item).

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "needs", Name: func() string { return nui.T("Needs you") },
		Icon: "notifications_active", Color: ui.Hex("#e8870b"), Page: "/reports",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 3}, {4, 2}, {4, 4}},
		Count: client.NeedsYouOf,
		Extra: func(c *ui.Context, _ *nui.Page, _ *client.Workspace, _, _ int) { kit.Faint(c, nui.T("Riskiest first")) },
		Draw:  needsWidget,
	})
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "running", Name: func() string { return nui.T("Running") },
		Icon: "play_circle", Color: ui.Hex("#28a745"), Page: "/board",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 3}, {4, 3}},
		Count: func(w *client.Workspace) int { return len(runningTasks(w, time.Now())) },
		Extra: runningExtra,
		Draw:  runningWidget,
	})
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "timeline", Name: func() string { return nui.T("Timeline") },
		Icon: "view_timeline", Color: ui.Hex("#af52de"), Page: "/board?view=timeline",
		Sizes: [][2]int{{1, 1}, {2, 2}, {4, 2}, {4, 4}},
		Extra: func(c *ui.Context, _ *nui.Page, _ *client.Workspace, _, _ int) { kit.Faint(c, nui.T("Today")) },
		Draw:  timelineWidget,
	})
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "boardcols", Name: func() string { return nui.T("Board columns") },
		Icon: "view_kanban", Color: ui.Hex("#007aff"), Page: "/board?view=columns",
		Sizes: [][2]int{{1, 1}, {2, 1}, {4, 1}},
		Draw:  boardColsWidget,
	})
}

// cells is how tall w×h cells are, less the card's head and padding.
func bodyH(h int) float32 { return float32(h)*86 + float32(h-1)*14 - 54 }

// ── Needs you ──────────────────────────────────────────────

// needAction is what the person does with an item, in a word.
func needAction(it client.AttentionItem) string {
	switch it.Kind {
	case client.AttentionApproval:
		if it.SubKind == "question" {
			return nui.T("Asks")
		}
		return nui.T("Wants to")
	case client.AttentionMessage:
		return nui.T("New message")
	case client.AttentionDeadlineRisk:
		return nui.T("Deadline")
	}
	return nui.T("Blocked")
}

// needRoute is where an item's own button goes when it is not answered
// here.
func needRoute(it client.AttentionItem) string {
	if it.SessionID != "" {
		return "/session/" + url.PathEscape(it.SessionID)
	}
	return "/reports" // its 需要你 section
}

// sortedNeeds are the items, the risky ones first, then the oldest.
func sortedNeeds(w *client.Workspace) []client.AttentionItem {
	out := client.NeedsYouItems(w.Attention)
	slices.SortStableFunc(out, func(a, b client.AttentionItem) int {
		if a.HighRisk != b.HighRisk {
			if a.HighRisk {
				return -1
			}
			return 1
		}
		return a.Created.Compare(b.Created)
	})
	return out
}

// needApproval is the waiting approval an item stands for, when it is
// one the person can answer here.
func needApproval(w *client.Workspace, it client.AttentionItem) (client.Approval, bool) {
	if it.Kind != client.AttentionApproval || it.ApprovalID == "" {
		return client.Approval{}, false
	}
	for _, ap := range w.Approvals {
		if ap.ID == it.ApprovalID {
			return ap, true
		}
	}
	return client.Approval{}, false
}

// needPop is the approval card open over the widget's row (one at a time).
type needPop struct {
	id   string
	open bool
}

func needPopOf(a *nui.App) *needPop {
	return nui.StateOf(a, "board.needpop", func() *needPop { return &needPop{} })
}

// needButton is an item's own button: Allow answers a plain request here
// (what "Allow all" may answer, Approval.Batchable); a dangerous one, a
// mode request, a confirm item or a workflow limit opens its card, to be
// answered there; the others go to it.
func needButton(c *ui.Context, p *nui.Page, w *client.Workspace, it client.AttentionItem) {
	_, card := needApproval(w, it)
	if quickAllow(w, it) && nui.Can(w, "approve") {
		if nui.Btn(c, nui.T("Allow"), "", nui.BtnPrimary, nui.BtnXs).Clicked() {
			approvals.AnswerWith(p, client.AnswerInput{ID: it.ApprovalID, Decision: "allow_once"})
		}
		return
	}
	label := nui.T("Open")
	if it.SubKind == "question" {
		label = nui.T("Answer")
	}
	if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnXs).Clicked() {
		if card {
			pop := needPopOf(p.App)
			pop.id, pop.open = it.ID, true
			return
		}
		p.Go(needRoute(it))
	}
}

// quickAllow: the item is a plain request "Allow all" may answer, so
// its row's Allow answers it at once.
func quickAllow(w *client.Workspace, it client.AttentionItem) bool {
	ap, ok := needApproval(w, it)
	return ok && ap.Batchable() && !it.HighRisk
}

func needsWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	items := sortedNeeds(w)
	k := nui.Tok(c)
	if len(items) == 0 {
		if ww == 1 && hh == 1 {
			kit.Stat(c, "0", ui.Color{}, nui.T("All clear"))
			return
		}
		kit.WidgetEmpty(c, p.Phone, nui.T("All clear"))
		return
	}
	if ww == 1 && hh == 1 {
		kit.Stat(c, fmt.Sprint(len(items)), k.Orange, cmp.Or(items[0].Agent, items[0].Title), cmp.Or(items[0].Detail, items[0].Title))
		return
	}
	if hh == 1 {
		it := items[0]
		kit.Row(c).Children(func() {
			ui.Text(c, cmp.Or(it.Agent, it.ProjectName)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0).MaxWidth(110)
			kit.Muted(c, cmp.Or(it.Detail, it.Title)).Grow(1)
			needButton(c.Key(it.ID), p, w, it)
		})
		return
	}
	// Grouped by agent, a line each; as many as fit, a line kept for the foot.
	capacity := max(1, int((bodyH(hh)-30)/31))
	type group struct {
		agent string
		items []client.AttentionItem
	}
	var groups []group
	for _, it := range items {
		name := cmp.Or(it.Agent, it.ProjectName, nui.T("Agent"))
		if i := slices.IndexFunc(groups, func(g group) bool { return g.agent == name }); i >= 0 {
			groups[i].items = append(groups[i].items, it)
		} else {
			groups = append(groups, group{name, []client.AttentionItem{it}})
		}
	}
	shown := 0
	ui.Column(c).Gap(1).MinWidth(0).Children(func() {
		for _, g := range groups {
			if capacity <= 1 {
				break
			}
			capacity--
			kit.Row(c.Key("g:" + g.agent)).MarginTop(4).Children(func() {
				ui.Text(c, g.agent).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine()
				kit.Faint(c, fmt.Sprint(len(g.items)))
			})
			for _, it := range g.items {
				if capacity <= 0 {
					break
				}
				capacity--
				shown++
				row := kit.ListRow(c.Key(it.ID)).PaddingLeft(18).Label(cmp.Or(it.Detail, it.Title))
				ap, card := needApproval(w, it)
				pop := needPopOf(p.App)
				if row.Clicked() {
					if card {
						pop.id, pop.open = it.ID, true
					} else {
						p.Go(needRoute(it))
					}
				}
				if card && pop.id == it.ID {
					kit.Popover(c.Key("pop:"+it.ID), row, &pop.open, kit.PopoverOpts{Width: 400}, func() {
						approvals.Item(c, p, w, ap)
					})
				}
				row.Children(func() {
					kit.Muted(c, needAction(it)).Shrink(0)
					t := ui.Text(c, cmp.Or(it.Detail, it.Title)).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if it.Kind == client.AttentionApproval && it.SubKind != "question" {
						t.Font(nui.Mono)
					}
					if it.HighRisk {
						t.TextColor(k.RedFG)
					}
					needButton(c, p, w, it)
				})
			}
		}
	})
	ui.Spacer(c)
	// "Allow all" answers plain, low-risk permission requests only: never
	// a mode request, a question or a workflow limit (Approval.Batchable).
	batchable := map[string]bool{}
	for _, ap := range w.Approvals {
		batchable[ap.ID] = ap.Batchable()
	}
	var low []string
	for _, it := range items {
		if it.Kind == client.AttentionApproval && !it.HighRisk && batchable[it.ApprovalID] {
			low = append(low, it.ApprovalID)
		}
	}
	if rest := len(items) - shown; rest > 0 || len(low) > 1 {
		kit.Row(c).Shrink(0).Children(func() {
			if rest > 0 {
				kit.Faint(c, nui.T("{0} more", rest))
			}
			ui.Spacer(c)
			if len(low) > 1 && nui.Can(w, "approve") && nui.Btn(c, nui.T("Allow all (low risk)"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
				approvals.AnswerBatch(p, low, "allow_once")
			}
		})
	}
}

// ── Running ────────────────────────────────────────────────

// runningTasks are the tasks at work or waiting for the person, those
// waiting first.
func runningTasks(w *client.Workspace, now time.Time) []client.TaskSummary {
	var out []client.TaskSummary
	for _, t := range nui.SortTasks(w) {
		s := client.BoardSummary(w, t, now)
		if s.Phase == client.PhaseWorking || s.Phase == client.PhaseNeeds {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b client.TaskSummary) int { return len(b.Needs) - len(a.Needs) })
	return out
}

func agentByID(w *client.Workspace, id string) (client.Agent, bool) {
	i := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == id })
	if i < 0 {
		return client.Agent{}, false
	}
	return w.Agents[i], true
}

// runningExtra is the Running head's right end: a button that puts the
// idle background members to sleep when there are any (the line under
// the old grid had it), else how the list is sorted.
func runningExtra(c *ui.Context, p *nui.Page, w *client.Workspace, _, _ int) {
	if n := nui.IdleSleepableCount(w); n > 0 && p.App.CanReclaimMembers() && nui.Can(w, "full") {
		if nui.Btn(c, nui.T("Sleep {0} idle", n), "moon", nui.BtnDefault, nui.BtnSm).Clicked() {
			p.App.SleepAllIdle()
		}
		return
	}
	kit.Faint(c, nui.T("Stuck ones first"))
}

func runningWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	now := time.Now()
	tasks := runningTasks(w, now)
	k := nui.Tok(c)
	if len(tasks) == 0 {
		if ww == 1 && hh == 1 {
			kit.Stat(c, "0", ui.Color{}, nui.T("No agents running"))
			return
		}
		kit.WidgetEmpty(c, p.Phone, nui.T("No agents running"))
		return
	}
	if ww == 1 && hh == 1 {
		kit.Stat(c, fmt.Sprint(len(tasks)), k.Green, nui.T("tasks"), nui.T("{0} waiting for you", len(tasks[0].Needs)))
		return
	}
	if hh == 1 {
		kit.Row(c).Children(func() {
			for _, t := range tasks {
				tone := nui.ToneOK
				if len(t.Needs) > 0 {
					tone = nui.ToneWarn
				}
				nui.Dot(c, nui.ToneDot(c, tone), 7)
				ui.Text(c, t.Task.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
			}
		})
		return
	}
	budget := bodyH(hh)
	avatars := 7
	if ww >= 3 {
		avatars = 10
	}
	for i, t := range tasks {
		// a task's block as drawn (about 70, and 92 with a needs line),
		// with a little room to spare: the phone's draft D shows two
		cost := float32(84)
		if len(t.Needs) > 0 {
			cost = 104
		}
		if budget < cost && i > 0 {
			break
		}
		budget -= cost + 8
		team := client.TeamOf(w, t.Task.ID)
		block := kit.ListRow(c.Key(t.Task.ID)).Column().AlignItems(ui.Stretch).Gap(6).Padding(8, 10).Label(t.Task.Title)
		if block.Clicked() {
			if t.Lead != "" {
				nui.OpenAgentID(p.App, t.Lead, false)
			} else {
				p.Go("/board")
			}
		}
		block.Children(func() {
			kit.Row(c).Children(func() {
				ui.Text(c, t.Task.Title).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if !t.Since.IsZero() {
					kit.Faint(c, nui.T("worked {0}", nui.DurationText(now.Sub(t.Since).Seconds()))).Shrink(0)
				}
			})
			if lead, ok := agentByID(w, t.Lead); ok {
				kit.Row(c).Children(func() {
					kit.Avatar(c, lead.Icon, lead.Name, 18)
					ui.Text(c, cmp.Or(lead.Name, nui.T("Lead"))).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
					kit.Muted(c, cmp.Or(client.StepOf(lead), lead.Activity, t.Step)).Grow(1)
				})
			}
			if len(t.Needs) > 0 {
				n := t.Needs[0]
				kit.Row(c).TextColor(k.OrangeFG).Children(func() {
					nui.Icon(c, "pause_circle", 14).TextColor(k.OrangeFG)
					s := n.Agent + " " + n.Text
					if len(t.Needs) > 1 {
						s += " · " + nui.T("{0} more waiting for you", len(t.Needs)-1)
					}
					ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.OrangeFG).SingleLine().Shrink(1).MinWidth(0)
				})
			}
			kit.Row(c).Gap(6).Children(func() {
				for _, a := range team[:min(avatars, len(team))] {
					ui.Box(c.Key(a.ID)).Size(20, 20).Shrink(0).Tooltip(a.Name).Children(func() {
						kit.Avatar(c, a.Icon, a.Name, 20)
						ui.Box(c).Absolute().Right(-2).Bottom(-2).Children(func() { nui.AgentDot(c, a, 7) })
					})
				}
				ui.Spacer(c)
				if name := projectName(w, t.Task.ProjectID); name != "" {
					kit.Chip(c, name)
				}
			})
		})
	}
}

// ── Timeline ───────────────────────────────────────────────

// workedToday is how many agents worked today.
func workedToday(w *client.Workspace, now time.Time) int {
	y, m, d := now.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	n := 0
	for _, a := range w.Agents {
		if a.Role != client.RoleHistory && a.Updated.After(day) {
			n++
		}
	}
	return n
}

func timelineWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	if ww == 1 || hh == 1 {
		if ww == 1 && hh == 1 {
			kit.Stat(c, fmt.Sprint(workedToday(w, time.Now())), ui.Color{}, nui.T("agents"), nui.T("worked today"))
			return
		}
		kit.Muted(c, nui.T("{0} agents worked today", workedToday(w, time.Now())))
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Clip().Children(func() {
		CompactTimeline(c, p, w, "", 9)
	})
}

// ── Board columns ──────────────────────────────────────────

func boardColsWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	k := nui.Tok(c)
	now := time.Now()
	counts := map[string]int{}
	for _, t := range w.Tasks {
		counts[client.BoardSummary(w, t, now).Phase]++ // the board's own columns
	}
	cols := []struct {
		label string
		n     int
		col   ui.Color
	}{
		{nui.T("Needs you"), counts[client.PhaseNeeds], k.Orange},
		{nui.T("In progress"), counts[client.PhaseWorking], k.Green},
		{nui.T("Finished"), counts[client.PhaseFinished], k.Text3},
	}
	if ww == 1 {
		cols = cols[:2]
	}
	// One row high (kit.StatH) and wider than a cell each number has its
	// label beside it, as a 1×1 stat does; taller, or in one cell (a
	// phone's half width cut both labels to "…"), the label goes under it.
	beside := hh == 1 && ww > 1
	ui.Row(c).Gap(8).MinWidth(0).Children(func() {
		for _, col := range cols {
			cell := ui.Column(c).Grow(1).Width(0).MinWidth(0)
			if beside {
				cell = ui.Row(c).Grow(1).Width(0).MinWidth(0).Gap(5).AlignItems(ui.Center)
			}
			cell.Children(func() {
				fs, lh := float32(24), float32(1.1)
				switch {
				case beside:
					fs = 18
				case hh == 1: // the label under it, in one row's height
					fs, lh = 16, 1
				}
				ui.Text(c, fmt.Sprint(col.n)).FontSize(fs).LineHeight(lh).FontWeight(700).TextColor(col.col).SingleLine().Shrink(0)
				kit.Faint(c, col.label).Shrink(1).SingleLine().MinWidth(0)
			})
		}
	})
}
