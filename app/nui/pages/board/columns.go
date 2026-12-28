package board

import (
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/board/graph"
)

// ── Columns ────────────────────────────────────────────────
//
// One card per task (its team), in three columns by what it needs
// (0.0.23: no acceptance): Needs you (what exactly), In progress (the
// current step, how long, how many work), Finished (done, its turn over,
// asleep, stopped: folded to one line; a done one with its report). Built
// on client.BoardSummary.

// boardTasks are the tasks of the agents in view (the filters' choice),
// summarized, in the board's order.
func boardTasks(w *client.Workspace, inView []client.Agent, now time.Time) []client.TaskSummary {
	has := map[string]bool{}
	for _, a := range inView {
		has[a.TaskID] = true
	}
	var out []client.TaskSummary
	for _, t := range nui.SortTasks(w) {
		if has[t.ID] {
			out = append(out, client.BoardSummary(w, t, now))
		}
	}
	return out
}

// columns are the three columns. On a phone they do not fit across its
// width: each keeps its own, the row scrolling sideways.
func columns(p *nui.Page, inView func() []client.Agent) {
	sums := ui.NewMemoFunc(func() []client.TaskSummary {
		if w := p.Workspace(); w != nil {
			agents := inView()
			tasks := boardTasks(w, agents, time.Now())
			if curSort(p.App) == graph.SortManual { // the person's own order, as inView has it
				at := func(t client.TaskSummary) int {
					return slices.IndexFunc(agents, func(a client.Agent) bool { return a.TaskID == t.Task.ID })
				}
				slices.SortStableFunc(tasks, func(a, b client.TaskSummary) int { return at(a) - at(b) })
			}
			return tasks
		}
		return nil
	}, nil)
	row, col := ui.Row(), style.Of(style.Grow(1), style.Basis(0))
	if p.Phone {
		row, col = nui.ScrollX(nil).Style(style.Padding(0, 0, nui.ScrollGutter, 0)), style.Of(style.Width(260), style.NoShrink(true))
	}
	row.Style(style.Gap(12), style.Align(style.Start), style.Margin(8, 0, 0, 0)).Children(func() {
		for _, c := range []struct {
			phase, label, empty string
			st                  client.Status
		}{
			{client.PhaseNeeds, "Needs you", "Nothing waits for you", client.StatusWaiting},
			{client.PhaseWorking, "In progress", "No team at work", client.StatusRunning},
			{client.PhaseFinished, "Finished", "", client.StatusStopped},
		} {
			list := ui.NewMemoFunc(func() []client.TaskSummary {
				return slices.DeleteFunc(slices.Clone(sums.Get()), func(s client.TaskSummary) bool { return s.Phase != c.phase })
			}, nil)
			n := func() int { return len(list.Get()) }
			kit.Card().Style(col, style.Padding(8), style.Gap(0), style.MinHeight(120)).Children(func() {
				ui.Column().Style(style.Padding(4, 6, 8, 6), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						nui.Status(c.st, nui.T(c.label))
						ui.Text(func() string { return fmt.Sprint(n()) }).Style(style.FontSize(nui.FSSm), style.TextColor(nui.Tok().Text3))
					})
					if c.phase == client.PhaseFinished {
						// The header counts them all; today's beneath.
						nui.Faint(func() string { return nui.T("Today {0}", finishedToday(list.Get(), time.Now())) }).Style(style.SingleLine(true))
					}
				})
				ui.Column().Style(style.Gap(8)).Children(func() {
					if c.phase == client.PhaseFinished {
						finishedColumn(p, list)
						return
					}
					ui.Show(func() bool { return n() == 0 }, func() {
						ui.Text(nui.T(c.empty)).Style(style.FontSize(nui.FSXs), style.TextColor(nui.Tok().Text3), style.Padding(4, 6))
					})
					taskCards(p, list)
				})
			})
		}
	})
}

// finishedToday counts the finished tasks that ended today.
func finishedToday(list []client.TaskSummary, now time.Time) int {
	y, mo, d := now.Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	n := 0
	for _, s := range list {
		if !s.Ended.Before(midnight) {
			n++
		}
	}
	return n
}

// finishedColumn: folded to one line that unfolds the cards.
func finishedColumn(p *nui.Page, list *ui.Memo[[]client.TaskSummary]) {
	k, open := nui.Tok(), stateOf(p.App).finOpen
	line := func() string {
		if open.Get() {
			return nui.T("Fold the finished")
		}
		return nui.T("Show {0} finished", len(list.Get()))
	}
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		ui.ButtonBase().Style(style.Gap(6), style.Padding(6), style.Radius(nui.RTile), style.Justify(style.Start), style.Hover(style.Background(k.Hover))).Label(line).Children(func() {
			nui.Icon(func() string {
				if open.Get() {
					return "chevron.down"
				}
				return "chevron.right"
			}, 11).Style(style.TextColor(k.Text3))
			ui.Text(line).Style(style.FontSize(nui.FSXs), style.TextColor(k.Text2), style.SingleLine(true))
		}).OnClick(func() { open.Set(!open.Peek()) })
		ui.Show(open, func() { taskCards(p, list) })
	})
}

func taskCards(p *nui.Page, list *ui.Memo[[]client.TaskSummary]) {
	ui.For(func() []string {
		var ids []string
		for _, s := range list.Get() {
			ids = append(ids, s.Task.ID)
		}
		return ids
	}, func(id string) string { return id }, func(id string) {
		var last cardVM
		taskCard(p, id, ui.NewMemoFunc(func() cardVM {
			w := p.Workspace()
			if i := slices.IndexFunc(list.Get(), func(s client.TaskSummary) bool { return s.Task.ID == id }); i >= 0 && w != nil {
				last = cardOf(p, w, list.Get()[i])
			}
			return last
		}, func(a, b cardVM) bool { return reflect.DeepEqual(a, b) }))
	})
}

// memberVM is a member's small mark on a card.
type memberVM struct {
	id, icon, program, name, tip string
	faint                        bool
	mark                         nui.StateKind
}

// cardVM is what a task's card says.
type cardVM struct {
	s                    client.TaskSummary
	name                 string // its team's (nui.TeamName)
	project, time, task  string
	step, facts          string
	word                 string // how it ended
	handedTo, handedText string
	needs                []client.AttentionItem
	members              []memberVM
	more                 int
}

const shownMembers = 8

func cardOf(p *nui.Page, w *client.Workspace, s client.TaskSummary) cardVM {
	now := time.Now()
	v := cardVM{s: s, name: nui.TeamName(w, s.Task.ID), project: projectName(w, s.Task.ProjectID), time: cardTime(s, now), task: TaskText(w, s)}
	if v.task == "" {
		v.task = "—"
	}
	team := client.TeamOf(w, s.Task.ID)
	switch s.Phase {
	case client.PhaseNeeds:
		v.needs = client.AttentionForTask(w, s.Task.ID)
	case client.PhaseWorking:
		v.step, v.facts = nui.ShortPaths(s.Step), workingFacts(s)
	default:
		v.word = finishedWord(w, s)
		for _, a := range team {
			// a stopped lead handed off links to the one that took over; one
			// stopped otherwise has no Resume: a message brings it back
			if a.ID == s.Lead && a.Status == client.StatusStopped && !a.Asleep && a.HandedTo != "" && nui.Can(w, "full") {
				v.handedTo, v.handedText = a.HandedTo, nui.HandedOffText(a.HandedToName)
			}
		}
	}
	for _, a := range team {
		if a.NotInTeamStatus() {
			continue // a subagent or the advisor: not one of "n of m"
		}
		if len(v.members) == shownMembers {
			v.more++
			continue
		}
		name := nui.RoleName(a)
		m := memberVM{id: a.ID, icon: a.Icon, program: a.ProgramName, name: name, tip: name + " · " + nui.StatusText(a.Shown()), // asleep: Idle or Done, as on the card
			faint: a.Asleep || a.Status == client.StatusStopped, mark: p.App.MarkOf(a)}
		if st := client.StepOf(a); st != "" && a.Status == client.StatusRunning {
			m.tip += " · " + st
		}
		if len(client.AttentionForSession(w, a.ID)) > 0 {
			m.mark = nui.MarkWaiting
		}
		v.members = append(v.members, m)
	}
	return v
}

// taskCard is one task's card: its project, name, what it needs or
// does, and its members.
func taskCard(p *nui.Page, id string, v *ui.Memo[cardVM]) {
	k := nui.Tok()
	small := style.Of(style.FontSize(nui.FSXs), style.TextColor(k.Text2))
	title := func() string { return v.Get().name }
	card := kit.Card().Style(style.Padding(10, 12), style.Gap(6), style.Cursor(style.CursorPointer), style.Hover(style.Shadow(style.BoxShadow{Spread: 3, Color: k.AccentGlow}))).Label(title)
	nui.ContextMenu(card, func(m *nui.Menu) { // right-click: the sidebar's menu
		w := p.Workspace()
		if a, ok := agentByID(w, v.Peek().s.Lead); ok {
			p.App.NodeMenu(nui.NodeOfAgent(w, a))(m)
		}
	})
	card.OnClick(func() {
		if lead := v.Peek().s.Lead; lead != "" {
			nui.OpenAgentID(p.App, lead, nui.CmdClick())
		}
	}).Children(func() {
		ui.Row().Style(style.Gap(6)).Children(func() {
			tiny := style.Of(style.FontSize(nui.FS2xs), style.TextColor(k.Text3), style.SingleLine(true))
			ui.Text(func() string { return v.Get().project }).Style(tiny, style.FontWeight(600), style.LetterSpacing(.3), style.Grow(1), style.MinWidth(0))
			nui.ShownLine(func() string { return v.Get().time }, nil, tiny, style.NoShrink(true))
		})
		ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(700), style.LineHeight(1.3), style.TextColor(k.Text), style.MaxLines(2)).Tooltip(title)
		// "Its task" and what the task asks, in one line (the whole in its
		// tooltip).
		ui.RichText(func() {
			ui.Text(nui.T("Its task")+"  ").Style(style.FontWeight(600), style.TextColor(k.Text3), style.FontSize(nui.FS2xs))
			ui.Text(func() string { return nui.ShortPaths(v.Get().task) }).Style(small)
		}).Style(style.SingleLine(true), style.MinWidth(0)).Tooltip(func() string { return v.Get().task })
		ui.For(func() []client.AttentionItem { return v.Get().needs }, func(it client.AttentionItem) string { return it.ID }, func(it client.AttentionItem) { nui.AttentionRow(p, it) })
		ui.Show(func() bool { return v.Get().step != "" }, func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
				ui.Box().Style(style.Margin(4, 0, 0, 0)).Children(func() { nui.Dot(k.Green, 6) })
				ui.RichText(func() {
					ui.Text(func() string { return v.Get().s.StepAgent + "  " }).Style(small, style.FontWeight(600))
					ui.Text(func() string { return v.Get().step }).Style(small, style.TextColor(k.Text))
				}).Style(style.MaxLines(2), style.Grow(1), style.MinWidth(0)).Tooltip(func() string { return v.Get().s.Step })
			})
		})
		nui.ShownLine(func() string { return v.Get().facts }, nil, style.FontSize(nui.FSXs), style.TextColor(k.Text3), style.SingleLine(true))
		nui.ShownLine(func() string { return v.Get().word }, nil, small)
		report := func() string {
			if x := v.Get(); x.word != "" {
				return x.s.Report
			}
			return ""
		}
		nui.ShownLine(report, report, small, style.LineHeight(1.4), style.MaxLines(3))
		ui.DynamicOn(func() string { return v.Get().handedText }, func(text string) {
			if text != "" {
				ui.Row().Children(func() {
					nui.Btn(text, "", nui.BtnGhost, nui.BtnXs).Style(style.Padding(0, 4)).OnClick(func() { p.Go("/session/" + v.Peek().handedTo) })
				})
			}
		})
		memberRow(p, id, v)
	})
}

func projectName(w *client.Workspace, id string) string {
	for _, pr := range w.Projects {
		if pr.ID == id {
			return pr.Name
		}
	}
	return ""
}

// cardTime: how long it has worked, or since when it is over.
func cardTime(s client.TaskSummary, now time.Time) string {
	switch {
	case s.Phase == client.PhaseWorking && !s.Since.IsZero():
		return elapsed(now.Sub(s.Since))
	case s.Phase == client.PhaseFinished:
		return nui.Ago(s.Ended)
	}
	return ""
}

// elapsed is a working time, short: "8m", "1h 12m".
func elapsed(d time.Duration) string {
	if d < time.Minute {
		return nui.T("<1m")
	}
	m := int(d.Minutes())
	if m < 60 {
		return nui.T("{0}m", m)
	}
	return nui.T("{0}h {1}m", m/60, m%60)
}

// workingFacts are how many work, in the background, and the cost.
func workingFacts(s client.TaskSummary) string {
	var parts []string
	if s.Members > 1 {
		parts = append(parts, nui.T("{0} of {1} working", s.Working, s.Members))
	} else if s.Working == 0 {
		parts = append(parts, nui.T("Queued"))
	}
	if s.Background > 0 {
		parts = append(parts, nui.T("{0} in the background", s.Background))
	}
	if s.CostUSD > 0 {
		parts = append(parts, nui.Money(s.CostUSD))
	}
	return strings.Join(parts, " · ")
}

// finishedWord says how a finished task ended: done (its lead reported
// so), asleep, stopped, or its turn over with no report.
func finishedWord(w *client.Workspace, s client.TaskSummary) string {
	if s.ReportStatus == "done" {
		return nui.T("Done")
	}
	asleep := false
	for _, a := range client.TeamOf(w, s.Task.ID) {
		asleep = asleep || a.Asleep
	}
	switch {
	case asleep:
		return nui.T("Idle")
	case s.Task.State == client.StStopped:
		return nui.T("Stopped")
	}
	return nui.T("Its turn is over; no report")
}

// memberRow: the team's members as small marks with their status dots;
// a click opens that member's conversation. At its end the count of the
// task's deliverables, which opens them.
func memberRow(p *nui.Page, id string, v *ui.Memo[cardVM]) {
	k := nui.Tok()
	ui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center), style.Margin(2, 0, 0, 0)).Children(func() {
		ui.For(func() []memberVM { return v.Get().members }, func(m memberVM) string { return m.id }, func(m memberVM) {
			ui.ButtonBase().Style(style.Width(22), style.Height(22)).Label(m.name).Tooltip(m.tip).Children(func() {
				e := nui.Mark(m.icon, m.program, 20)
				if m.faint {
					e.Style(style.Opacity(.55))
				}
				if m.mark == nui.MarkNone {
					return
				}
				kit.Fill(ui.Box().Style(style.Position(style.Absolute), style.Right(-2), style.Bottom(-2), style.Width(9), style.Height(9)), k.FrostBG.Over(k.SheetBG), 4.5).Style(style.Align(style.Center), style.Justify(style.Center)).
					Children(func() { nui.StateMark(m.mark, 6) })
			}).OnClick(func() {
				if a, ok := agentByID(p.Workspace(), m.id); ok {
					nui.OpenAgent(p.App, a, nui.CmdClick())
				}
			})
		})
		nui.ShownLine(func() string {
			if n := v.Get().more; n > 0 {
				return fmt.Sprintf("+%d", n)
			}
			return ""
		}, nil, style.FontSize(nui.FSXs), style.TextColor(k.Text3))
		ui.Spacer()
		// as many as the deliverables page shows of that task
		ui.Show(func() bool { return v.Get().s.Deliverables > 0 }, func() {
			label := func() string { return nui.T("{0} deliverables", v.Get().s.Deliverables) }
			kit.Fill(ui.ButtonBase().Style(style.Height(20), style.Padding(0, 8), style.Gap(4)), k.GrayBG, 999).Style(style.NoShrink(true), style.Hover(style.Background(k.Track))).
				Label(label).Tooltip(nui.T("Open its deliverables")).Children(func() {
				nui.Icon("doc", 11).Style(style.TextColor(k.GrayFG))
				ui.Text(label).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.GrayFG), style.SingleLine(true))
			}).OnClick(func() { p.Go("/deliverables?task=" + url.QueryEscape(id)) })
		})
	})
}

// TaskText is what the task asks: its lead's task as it was given ("" when
// unknown).
func TaskText(w *client.Workspace, s client.TaskSummary) string {
	for _, a := range client.TeamOf(w, s.Task.ID) {
		if a.ID == s.Lead {
			return strings.Join(strings.Fields(a.TaskDesc), " ")
		}
	}
	return ""
}
