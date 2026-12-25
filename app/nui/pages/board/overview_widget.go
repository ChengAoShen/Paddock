package board

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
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
		Icon: "notifications_active", Color: style.Hex("#e8870b"), Page: "/reports", Phone: "/board?view=needs",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 3}, {4, 2}, {4, 4}},
		Count: client.NeedsYouOf,
		Extra: note("Riskiest first"),
		Draw:  needsWidget,
	})
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "running", Name: func() string { return nui.T("Running") },
		Icon: "play_circle", Color: style.Hex("#28a745"), Page: "/board",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 3}, {4, 3}},
		Count: func(w *client.Workspace) int { return len(runningTasks(w, time.Now())) },
		Extra: note("Stuck ones first"),
		Draw:  runningWidget,
	})
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "timeline", Name: func() string { return nui.T("Timeline") },
		Icon: "view_timeline", Color: style.Hex("#af52de"), Page: "/board?view=timeline",
		Sizes: [][2]int{{1, 1}, {2, 2}, {4, 2}, {4, 4}},
		Extra: note("Today"),
		Draw:  timelineWidget,
	})
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "boardcols", Name: func() string { return nui.T("Board columns") },
		Icon: "view_kanban", Color: style.Hex("#007aff"), Page: "/board?view=columns",
		Sizes: [][2]int{{1, 1}, {2, 1}, {4, 1}},
		Draw:  boardColsWidget,
	})
}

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

// quickAllow: the item is a plain request "Allow all" may answer, so
// its row's Allow answers it at once.
func quickAllow(w *client.Workspace, it client.AttentionItem) bool {
	ap, ok := needApproval(w, it)
	return ok && ap.Batchable() && !it.HighRisk
}

// note is a widget head's short note.
func note(text string) func(*nui.Page, *client.Workspace, int, int) {
	return func(*nui.Page, *client.Workspace, int, int) { kit.Faint(nui.T(text)) }
}

// needVM is an item that needs the person, as the widget shows it.
type needVM struct {
	id, who, action, text, route, approval string
	title                                  string // what it is about, in words (a phone's)
	risky, mono                            bool
	question                               bool
	quick                                  bool // its button answers it at once
	low                                    bool // "Allow all" may answer it
}

func needOf(w *client.Workspace, it client.AttentionItem) needVM {
	v := needVM{id: it.ID, who: cmp.Or(it.Agent, it.ProjectName, nui.T("Agent")), action: needAction(it), text: cmp.Or(it.Detail, it.Title), route: needRoute(it), title: approvals.NeedText(it),
		risky: it.HighRisk, question: it.SubKind == "question", mono: it.Kind == client.AttentionApproval && it.SubKind != "question"}
	if ap, ok := needApproval(w, it); ok {
		v.approval = ap.ID
		// "Allow all" answers plain, low-risk permission requests only: never
		// a mode request, a question or a workflow limit (Approval.Batchable).
		v.low = quickAllow(w, it)
		v.quick = v.low && nui.Can(w, "approve")
	}
	return v
}

// needsWidget lists what needs the person, by agent; an approval's row
// opens its card in a panel beside it (one at a time).
func needsWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	k := nui.Tok()
	items := nui.PickList(p, func(w *client.Workspace) []needVM {
		var out []needVM
		for _, it := range approvals.SortedNeeds(w) {
			out = append(out, needOf(w, it))
		}
		return out
	})
	first := func() needVM {
		if l := items.Get(); len(l) > 0 {
			return l[0]
		}
		return needVM{}
	}
	one := ww == 1 && hh == 1
	if p.Phone && !one {
		phoneNeedsWidget(p, hh)
		return
	}
	ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
		if one {
			kit.Stat("0", style.Color{}, func() string { return nui.T("All clear") })
		} else {
			kit.WidgetEmpty(p.Phone, nui.T("All clear"))
		}
	}, func() {
		switch {
		case one && p.Phone:
			kit.PhoneStat(func() string { return fmt.Sprint(len(items.Get())) }, k.OrangeFG, func() string { return first().who }, func() string { return first().title })
		case one:
			kit.Stat(func() string { return fmt.Sprint(len(items.Get())) }, k.Orange, func() string { return first().who }, func() string { return first().text })
		case hh == 1:
			ui.DynamicOn(first, func(v needVM) {
				row := kit.Row()
				row.Children(func() {
					ui.Text(v.who).Style(nameLook, style.NoShrink(true), style.MaxWidth(110))
					kit.Muted(v.text).Style(style.Grow(1))
					needButton(p, v, needCard(p, row, v))
				})
			})
		default:
			needsList(p, items, hh)
		}
	})
}

// phoneNeedsWidget is a phone's list of them, each opening on the sheet.
func phoneNeedsWidget(p *nui.Page, hh int) {
	sheet, n := approvals.NewNeeds(p, nil), kit.PhoneRows(hh, 60)
	ui.Show(func() bool { return len(sheet.List()) == 0 }, func() { kit.WidgetEmpty(true, nui.T("All clear")) }, func() {
		phoneLines(func() {
			ui.For(func() []client.AttentionItem { l := sheet.List(); return l[:min(len(l), n)] }, needKey, func(it client.AttentionItem) { approvals.NeedRow(p, it, sheet.Open) })
		})
	})
}

// phoneLines are a widget's rows on a phone, across its card.
func phoneLines(rows func()) {
	ui.Column().Style(style.Margin(0, -14), style.MinWidth(0), style.Grow(1)).Dividers(style.Rule{Width: 1, Color: nui.Tok().Hairline}).Children(rows)
}

var nameLook = style.Of(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(nui.Tok().Text), style.SingleLine(true))

// needCard is the approval's card in a panel beside row; it returns what
// opens it (the item's page, where it has no card).
func needCard(p *nui.Page, row ui.Element, v needVM) (open func()) {
	if v.approval == "" {
		return func() { p.Go(v.route) }
	}
	shown := ui.NewSignal(false)
	kit.Popover(row, shown, kit.PopoverOpts{Width: 400}, func(func()) {
		card := nui.PickList(p, func(w *client.Workspace) []client.Approval {
			return slices.DeleteFunc(slices.Clone(w.Approvals), func(ap client.Approval) bool { return ap.ID != v.approval })
		})
		ui.For(card, func(ap client.Approval) string { return ap.ID }, func(ap client.Approval) { approvals.Item(p, ap) })
	})
	return func() { shown.Set(true) }
}

// needButton is an item's own button: Allow answers a plain request here
// (what "Allow all" may answer, Approval.Batchable); a dangerous one, a
// mode request, a confirm item or a workflow limit opens its card, to be
// answered there; the others go to it.
func needButton(p *nui.Page, v needVM, open func()) {
	switch {
	case v.quick:
		nui.Btn(nui.T("Allow"), "", nui.BtnPrimary, nui.BtnXs).OnClick(func() {
			approvals.AnswerWith(p, client.AnswerInput{ID: v.approval, Decision: "allow_once"})
		})
	case v.question:
		nui.Btn(nui.T("Answer"), "", nui.BtnDefault, nui.BtnXs).OnClick(open)
	default:
		nui.Btn(nui.T("Open"), "", nui.BtnDefault, nui.BtnXs).OnClick(open)
	}
}

// needLine is a line of the list: an agent's head (n of its items), or an
// item.
type needLine struct {
	needVM
	n int
}

// needLines groups the items by agent, a line each: as many as room lines
// hold, and how many items those are.
func needLines(items []needVM, room int) (lines []needLine, shown int) {
	var who []string
	of := map[string][]needVM{}
	for _, v := range items {
		if len(of[v.who]) == 0 {
			who = append(who, v.who)
		}
		of[v.who] = append(of[v.who], v)
	}
	for _, name := range who {
		if room <= 1 {
			break
		}
		room--
		lines = append(lines, needLine{needVM{id: "g:" + name, who: name}, len(of[name])})
		for _, v := range of[name][:min(room, len(of[name]))] {
			lines = append(lines, needLine{needVM: v})
			room--
			shown++
		}
	}
	return lines, shown
}

func needsList(p *nui.Page, items *ui.Memo[[]needVM], hh int) {
	k := nui.Tok()
	room := max(1, int((kit.BodyH(hh)-30)/31)) // a line kept for the foot
	ui.Column().Style(style.Gap(1), style.MinWidth(0)).Children(func() {
		ui.For(func() []needLine { lines, _ := needLines(items.Get(), room); return lines }, func(l needLine) string { return l.id }, func(l needLine) {
			if l.n > 0 {
				kit.Row().Style(style.Margin(4, 0, 0, 0)).Children(func() {
					ui.Text(l.who).Style(nameLook)
					kit.Faint(fmt.Sprint(l.n))
				})
				return
			}
			v := l.needVM
			row := kit.ListRow().Style(style.Padding(0, 0, 0, 18)).Label(v.text)
			open := needCard(p, row, v)
			row.OnClick(open).Children(func() {
				kit.Muted(v.action).Style(style.NoShrink(true))
				t := ui.Text(v.text).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				if v.mono {
					t.Style(style.Font(nui.Mono))
				}
				if v.risky {
					t.Style(style.TextColor(k.RedFG))
				}
				needButton(p, v, open)
			})
		})
	})
	ui.Spacer()
	rest := func() int { _, shown := needLines(items.Get(), room); return len(items.Get()) - shown }
	low := func() []string {
		var ids []string
		for _, v := range items.Get() {
			if v.low {
				ids = append(ids, v.approval)
			}
		}
		return ids
	}
	all := func() bool { return len(low()) > 1 && nui.Can(p.Workspace(), "approve") }
	ui.Show(func() bool { return rest() > 0 || len(low()) > 1 }, func() {
		kit.Row().Style(style.NoShrink(true)).Children(func() {
			ui.Show(func() bool { return rest() > 0 }, func() { kit.Faint(func() string { return nui.T("{0} more", rest()) }) })
			ui.Spacer()
			ui.Show(all, func() {
				nui.Btn(nui.T("Allow all (low risk)"), "", nui.BtnDefault, nui.BtnXs).OnClick(func() { approvals.AnswerBatch(p, low(), "allow_once") })
			})
		})
	})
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

// agentByID is agent id, and whether there is one.
func agentByID(w *client.Workspace, id string) (client.Agent, bool) {
	if w != nil {
		if i := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == id }); i >= 0 {
			return w.Agents[i], true
		}
	}
	return client.Agent{}, false
}

// runVM is a task at work, as the widget shows it.
type runVM struct {
	id, title, lead, worked          string
	icon, name, step, needs, project string
	waits                            int
	team                             []runMember
}

type runMember struct {
	id, icon, name string
	mark           nui.StateKind
}

func runOf(p *nui.Page, w *client.Workspace, t client.TaskSummary) runVM {
	v := runVM{id: t.Task.ID, title: t.Task.Title, lead: t.Lead, waits: len(t.Needs), project: projectName(w, t.Task.ProjectID)}
	if !t.Since.IsZero() {
		v.worked = nui.T("worked {0}", nui.DurationText(time.Since(t.Since).Seconds()))
	}
	if lead, ok := agentByID(w, t.Lead); ok {
		v.icon, v.name, v.step = lead.Icon, cmp.Or(lead.Name, nui.T("Lead")), cmp.Or(client.StepOf(lead), lead.Activity, t.Step)
	}
	if len(t.Needs) > 0 {
		v.needs = t.Needs[0].Agent + " " + t.Needs[0].Text
		if len(t.Needs) > 1 {
			v.needs += " · " + nui.T("{0} more waiting for you", len(t.Needs)-1)
		}
	}
	for _, a := range client.TeamOf(w, t.Task.ID) {
		v.team = append(v.team, runMember{a.ID, a.Icon, a.Name, p.App.MarkOf(a)})
	}
	return v
}

func runningWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	k := nui.Tok()
	tasks := nui.PickList(p, func(w *client.Workspace) []runVM {
		var out []runVM
		for _, t := range runningTasks(w, time.Now()) {
			out = append(out, runOf(p, w, t))
		}
		return out
	})
	id := func(v runVM) string { return v.id }
	one := ww == 1 && hh == 1
	if p.Phone && hh > 1 {
		phoneRunning(p, hh)
		return
	}
	ui.Show(func() bool { return len(tasks.Get()) == 0 }, func() {
		if one {
			kit.Stat("0", style.Color{}, func() string { return nui.T("No agents running") })
		} else {
			kit.WidgetEmpty(p.Phone, nui.T("No agents running"))
		}
	}, func() {
		switch {
		case one:
			kit.Stat(func() string { return fmt.Sprint(len(tasks.Get())) }, k.Green, func() string { return nui.T("tasks") }, func() string {
				if l := tasks.Get(); len(l) > 0 {
					return nui.T("{0} waiting for you", l[0].waits)
				}
				return ""
			})
		case hh == 1:
			kit.Row().Children(func() {
				ui.For(tasks, id, func(v runVM) {
					tone := nui.ToneOK
					if v.waits > 0 {
						tone = nui.ToneWarn
					}
					nui.Dot(nui.ToneDot(tone), 7)
					ui.Text(v.title).Style(nameLook, style.Shrink(1), style.MinWidth(0))
				})
			})
		default:
			ui.For(func() []runVM { return fitting(tasks.Get(), kit.BodyH(hh)) }, id, func(v runVM) { runBlock(p, v, ww) })
		}
	})
}

// phoneRunning is a phone's: a task in two lines, its name and members, and
// how it stands, as on the board's Teams.
func phoneRunning(p *nui.Page, hh int) {
	type row struct {
		teamRow
		team []runMember
	}
	n := kit.PhoneRows(hh, 58)
	rows := nui.PickList(p, func(w *client.Workspace) []row {
		needs, of := approvals.SortedNeeds(w), map[string]nui.TeamTree{}
		for _, pr := range nui.ProjectTrees(w) {
			for _, t := range pr.Teams {
				of[t.Task.ID] = t
			}
		}
		var out []row
		for _, x := range runningTasks(w, time.Now()) {
			t, ok := of[x.Task.ID]
			if !ok || len(out) == n {
				continue
			}
			line, waits := teamLine(t, needs)
			r := row{teamRow: teamRow{id: t.Task.ID, lead: t.Lead.ID, title: cmp.Or(t.Task.Title, nui.RoleName(t.Lead)), line: line, waits: waits}}
			for _, a := range append([]client.Agent{t.Lead}, t.Members...) {
				if len(r.team) < 5 {
					r.team = append(r.team, runMember{id: a.ID, icon: a.Icon, name: a.ProgramName})
				}
			}
			out = append(out, r)
		}
		return out
	})
	k := nui.Tok()
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { kit.WidgetEmpty(true, nui.T("No agents running")) }, func() {
		phoneLines(func() {
			ui.For(rows, func(r row) string { return r.id }, func(r row) {
				col := k.Text2
				if r.waits {
					col = k.OrangeFG
				}
				kit.PhoneRow(r.title).Style(style.MinHeight(58), style.Grow(1), style.MaxHeight(66)).OnClick(func() { p.Go("/session/" + r.lead) }).Children(func() {
					kit.PhoneTwo(func() {
						ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							kit.PhoneHead(r.title).Style(style.Grow(1), style.Basis(0))
							ui.Row().Style(style.Gap(3), style.NoShrink(true)).Children(func() {
								for _, a := range r.team {
									nui.Mark(a.icon, a.name, 18)
								}
							})
						})
						kit.PhoneText(r.line, kit.PhoneSub, col)
					})
				})
			})
		})
	})
}

// fitting are the tasks whose blocks fit in h: a block as drawn is about 70
// (92 with a needs line), with a little room to spare.
func fitting(tasks []runVM, h float32) []runVM {
	for i, v := range tasks {
		cost := float32(84)
		if v.waits > 0 {
			cost = 104
		}
		if h < cost && i > 0 {
			return tasks[:i]
		}
		h -= cost + 8
	}
	return tasks
}

func runBlock(p *nui.Page, v runVM, ww int) {
	k := nui.Tok()
	avatars := 7
	if ww >= 3 {
		avatars = 10
	}
	kit.ListRow().Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Gap(6), style.Padding(8, 10)).Label(v.title).OnClick(func() {
		if v.lead != "" {
			nui.OpenAgentID(p.App, v.lead, false)
		} else {
			p.Go("/board")
		}
	}).Children(func() {
		kit.Row().Children(func() {
			ui.Text(v.title).Style(nameLook, style.FontWeight(650), style.Grow(1), style.Shrink(1), style.MinWidth(0))
			if v.worked != "" {
				kit.Faint(v.worked).Style(style.NoShrink(true))
			}
		})
		if v.name != "" {
			kit.Row().Children(func() {
				kit.Avatar(v.icon, v.name, 18)
				ui.Text(v.name).Style(nameLook, style.NoShrink(true))
				kit.Muted(v.step).Style(style.Grow(1))
			})
		}
		if v.needs != "" {
			kit.Row().Children(func() {
				nui.Icon("pause_circle", 14).Style(style.TextColor(k.OrangeFG))
				ui.Text(v.needs).Style(style.FontSize(nui.FSSm), style.TextColor(k.OrangeFG), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			})
		}
		kit.Row().Style(style.Gap(6)).Children(func() {
			for _, a := range v.team[:min(avatars, len(v.team))] {
				ui.Box().Style(style.Width(20), style.Height(20), style.NoShrink(true)).Tooltip(a.name).Children(func() {
					kit.Avatar(a.icon, a.name, 20)
					ui.Box().Style(style.Position(style.Absolute), style.Right(-2), style.Bottom(-2)).Children(func() { nui.StateMark(a.mark, 7) })
				})
			}
			ui.Spacer()
			if v.project != "" {
				kit.Chip(v.project)
			}
		})
	})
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

func timelineWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	n := nui.Pick(p, func(w *client.Workspace) int { return workedToday(w, time.Now()) })
	switch {
	case ww == 1 && hh == 1:
		kit.Stat(func() string { return fmt.Sprint(n.Get()) }, style.Color{}, func() string { return nui.T("agents") }, func() string { return nui.T("worked today") })
	case ww == 1 || hh == 1:
		kit.Muted(func() string { return nui.T("{0} agents worked today", n.Get()) })
	default:
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() { CompactTimeline(p, 9) })
	}
}

// ── Board columns ──────────────────────────────────────────

func boardColsWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	k := nui.Tok()
	count := func(phase string) *ui.Memo[int] {
		return nui.Pick(p, func(w *client.Workspace) int {
			now, n := time.Now(), 0
			for _, t := range w.Tasks {
				if client.BoardSummary(w, t, now).Phase == phase { // the board's own columns
					n++
				}
			}
			return n
		})
	}
	cols := []struct {
		label, phase string
		col          style.Color
	}{{"Needs you", client.PhaseNeeds, k.Orange}, {"In progress", client.PhaseWorking, k.Green}, {"Finished", client.PhaseFinished, k.Text3}}
	if ww == 1 {
		cols = cols[:2]
	}
	// One row high (kit.StatH) and wider than a cell each number has its
	// label beside it, as a 1×1 stat does; taller, or in one cell (a
	// phone's half width cut both labels to "…"), the label goes under it.
	beside := hh == 1 && ww > 1
	fs, lh := float32(24), float32(1.1)
	switch {
	case beside:
		fs = 18
	case hh == 1: // the label under it, in one row's height
		fs, lh = 16, 1
	}
	ui.Row().Style(style.Gap(8), style.MinWidth(0)).Children(func() {
		for _, c := range cols {
			cell := ui.Column()
			if beside {
				cell = ui.Row().Style(style.Gap(5), style.Align(style.Center))
			}
			n := count(c.phase)
			cell.Style(style.Grow(1), style.Width(0), style.MinWidth(0)).Children(func() {
				ui.Text(func() string { return fmt.Sprint(n.Get()) }).Style(style.FontSize(fs), style.LineHeight(lh), style.FontWeight(700), style.TextColor(c.col), style.SingleLine(true), style.NoShrink(true))
				kit.Faint(nui.T(c.label)).Style(style.Shrink(1))
			})
		}
	})
}
