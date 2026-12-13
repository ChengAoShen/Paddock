package board

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Columns ────────────────────────────────────────────────
//
// One card per task (its team), in four columns by what it needs:
// Needs you (what exactly, with Approve and Reject for approvals), In
// progress (the current step, how long, how many work), To accept (done
// and not yet accepted: the report, deliverables, merges, Accept and Send
// back), Finished (accepted, asleep, stopped: folded to one line). Built
// on client.Summarize.

// columnsState is the columns' own, kept while the app runs.
type columnsState struct {
	finOpen  bool   // the Finished column unfolded
	backFor  string // the task whose "Send back" line is open
	backText string // and its text
}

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

// colsOpts shape the columns: the board's page, or the overview's
// compact widget (counts and the top few cards, no actions).
type colsOpts struct {
	compact bool
	top     int // cards per column when compact
	// colW, when set, is each column's width, the row scrolling sideways
	// (a phone: four columns do not fit across its width).
	colW float32
}

func columns(c *ui.Context, p *nui.Page, w *client.Workspace, inView []client.Agent) {
	o := colsOpts{}
	if p.Phone {
		o.colW = 260
	}
	columnsView(c, p, w, inView, o)
}

// colDef is one of the four columns.
type colDef struct {
	phase, label string
	st           client.Status
}

// colDefs are the four columns, in order (a func: the pages hold few
// package-level vars, TestPagesPackageVarCap).
func colDefs() []colDef {
	return []colDef{
		{client.PhaseNeeds, "Needs you", client.StatusWaiting},
		{client.PhaseWorking, "In progress", client.StatusRunning},
		{client.PhaseAccept, "To accept", client.StatusDone},
		{client.PhaseFinished, "Finished", client.StatusStopped},
	}
}

func columnsView(c *ui.Context, p *nui.Page, w *client.Workspace, inView []client.Agent, o colsOpts) {
	k := nui.Tok(c)
	now := time.Now()
	sums := boardTasks(w, inView, now)
	gap, pad := float32(12), float32(8)
	if o.compact {
		gap, pad = 8, 6
	}
	var row ui.Element
	if o.colW > 0 {
		row = nui.ScrollX(c, nil).Gap(gap).AlignItems(ui.Start).PaddingBottom(nui.ScrollGutter)
	} else {
		row = ui.Row(c).Gap(gap).AlignItems(ui.Start)
	}
	if !o.compact {
		row.MarginTop(8)
	}
	row.Children(func() {
		for _, cl := range colDefs() {
			var list []client.TaskSummary
			for _, s := range sums {
				if s.Phase == cl.phase {
					list = append(list, s)
				}
			}
			box := nui.Frost(c, ui.Column(c.Key(cl.phase)).Grow(1).Basis(0).MinWidth(0).Radius(nui.RStrip).Padding(pad))
			if o.colW > 0 {
				box.Grow(0).Basis(o.colW).Width(o.colW).Shrink(0)
			}
			if !o.compact {
				box.MinHeight(120)
			}
			box.Children(func() {
				ui.Column(c).Padding(4, 6, 8, 6).Gap(2).Children(func() {
					ui.Row(c).Gap(6).Children(func() {
						nui.Status(c, cl.st, nui.T(cl.label))
						ui.Text(c, fmt.Sprint(len(list))).FontSize(nui.FSSm).TextColor(k.Text3)
					})
					if cl.phase == client.PhaseFinished {
						// The header counts them all; today's beneath.
						nui.Faint(c, nui.T("Today {0}", finishedToday(list, now))).SingleLine()
					}
				})
				ui.Column(c).Gap(8).Children(func() {
					if o.compact {
						compactCards(c, p, w, list, now, o.top, cl.phase)
						return
					}
					if cl.phase == client.PhaseFinished {
						finishedColumn(c, p, w, list, now)
						return
					}
					if len(list) == 0 {
						ui.Text(c, nui.T(emptyWords[cl.phase])).FontSize(nui.FSXs).TextColor(k.Text3).Padding(4, 6)
					}
					for _, s := range list {
						taskCard(c.Key(s.Task.ID), p, w, s, now, false)
					}
				})
			})
		}
	})
}

// compactCards are a compact column's top cards and how many more.
func compactCards(c *ui.Context, p *nui.Page, w *client.Workspace, list []client.TaskSummary, now time.Time, top int, phase string) {
	k := nui.Tok(c)
	if top <= 0 {
		top = 3
	}
	if len(list) == 0 && emptyWords[phase] != "" {
		ui.Text(c, nui.T(emptyWords[phase])).FontSize(nui.FSXs).TextColor(k.Text3).Padding(2, 6)
	}
	for i, s := range list {
		if i == top {
			nui.Faint(c, nui.T("{0} more tasks", len(list)-top)).Padding(0, 6)
			break
		}
		taskCard(c.Key(s.Task.ID), p, w, s, now, true)
	}
}

var emptyWords = map[string]string{
	client.PhaseNeeds:   "Nothing waits for you",
	client.PhaseWorking: "No team at work",
	client.PhaseAccept:  "Nothing to accept",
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
func finishedColumn(c *ui.Context, p *nui.Page, w *client.Workspace, list []client.TaskSummary, now time.Time) {
	k := nui.Tok(c)
	if len(list) == 0 {
		return
	}
	open := pageStateOf(p.App).st.cols.finOpen
	line := nui.T("Show {0} finished", len(list))
	if open {
		line = nui.T("Fold the finished")
	}
	b := ui.ButtonBase(c).Gap(6).Padding(6).Radius(nui.RTile).Justify(ui.Start).Label(line)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		icon := "chevron.right"
		if open {
			icon = "chevron.down"
		}
		nui.Icon(c, icon, 11).TextColor(k.Text3)
		ui.Text(c, line).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
	})
	if b.Clicked() {
		pageStateOf(p.App).st.cols.finOpen = !open
	}
	if open {
		for _, s := range list {
			taskCard(c.Key(s.Task.ID), p, w, s, now, false)
		}
	}
}

// taskCard is one task's card: its project, title, what it needs or
// does, and its members.
func taskCard(c *ui.Context, p *nui.Page, w *client.Workspace, s client.TaskSummary, now time.Time, compact bool) {
	k := nui.Tok(c)
	card := nui.Card(c).Padding(10, 12).Gap(6).Cursor(ui.CursorPointer).Label(s.Task.Title)
	if card.Hovered() {
		card.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	if s.Lead != "" {
		for _, a := range w.Agents {
			if a.ID == s.Lead {
				card.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(w, a)), nui.ContextLook(c)) // right-click: the sidebar's menu
			}
		}
	}
	card.Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, projectName(w, s.Task.ProjectID)).FontSize(nui.FS2xs).FontWeight(600).LetterSpacing(.3).TextColor(k.Text3).SingleLine().Grow(1).MinWidth(0)
			if t := cardTime(s, now); t != "" {
				ui.Text(c, t).FontSize(nui.FS2xs).TextColor(k.Text3).Shrink(0)
			}
		})
		ui.Text(c, s.Task.Title).FontSize(12.5).FontWeight(700).LineHeight(1.3).TextColor(k.Text).MaxLines(2).Tooltip(s.Task.Title)
		itsTaskLine(c, w, s)
		if compact {
			memberRow(c, p, w, s)
			return
		}
		switch s.Phase {
		case client.PhaseNeeds:
			needsBody(c, p, w, s)
		case client.PhaseWorking:
			workingBody(c, s)
		case client.PhaseAccept:
			acceptBody(c, p, w, s)
		default:
			ui.Text(c, finishedWord(w, s)).FontSize(nui.FSXs).TextColor(k.Text2)
			resumeRow(c, p, w, s)
		}
		memberRow(c, p, w, s)
	})
	if card.Clicked() && s.Lead != "" {
		nui.OpenAgentID(p.App, s.Lead, nui.CmdClick(card))
	}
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
	case s.Phase == client.PhaseAccept || s.Phase == client.PhaseFinished:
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

// NeedText says what a need asks of the person, in a line.
func NeedText(n client.NeedItem) string {
	switch n.Kind {
	case client.NeedApproval:
		return nui.T("Approve {0}", "`"+n.Text+"`")
	case client.NeedQuestion:
		return nui.T("{0} asks: {1}", n.Agent, n.Text)
	case client.NeedBlocked:
		return nui.T("{0} is blocked: {1}", n.Agent, n.Text)
	case client.NeedFailed:
		return nui.T("{0} failed: {1}", n.Agent, n.Text)
	case client.NeedConflict:
		return nui.T("{0}'s branch has conflicts", n.Agent)
	case client.NeedMerge:
		return nui.T("{0}'s branch waits to be merged", n.Agent)
	case client.NeedSignIn:
		return nui.T("{0} needs a sign-in", n.Agent)
	case client.NeedQuota:
		return nui.T("{0} is out of quota", n.Agent)
	}
	return nui.T("{0} stopped with an error", n.Agent)
}

func needsBody(c *ui.Context, p *nui.Page, w *client.Workspace, s client.TaskSummary) {
	items := client.AttentionForTask(w, s.Task.ID)
	_, _, _, _, reviews := client.AttentionCounts(items)
	for _, item := range items {
		nui.AttentionRow(c, p, item)
	}
	if reviews > 0 && s.ReportStatus == "done" {
		acceptBody(c, p, w, s)
	}
}

func workingBody(c *ui.Context, s client.TaskSummary) {
	k := nui.Tok(c)
	if s.Step != "" {
		ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
			ui.Box(c).MarginTop(4).Children(func() { nui.Dot(c, k.Green, 6) })
			ui.RichText(c,
				ui.Span{Text: s.StepAgent + "  ", Weight: 600, Color: k.Text2, Size: nui.FSXs},
				ui.Span{Text: nui.ShortPaths(s.Step), Color: k.Text, Size: nui.FSXs}).MaxLines(2).Grow(1).MinWidth(0).Tooltip(s.Step)
		})
	}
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
	if len(parts) > 0 {
		nui.Faint(c, strings.Join(parts, " · ")).SingleLine()
	}
}

func acceptBody(c *ui.Context, p *nui.Page, w *client.Workspace, s client.TaskSummary) {
	k := nui.Tok(c)
	if s.Report != "" {
		ui.Text(c, s.Report).FontSize(nui.FSXs).LineHeight(1.4).TextColor(k.Text2).MaxLines(3).Tooltip(s.Report)
	} else {
		nui.Faint(c, nui.T("Its turn is over; no report"))
	}
	ui.Row(c).Gap(6).Wrap().Children(func() {
		if s.ReportStatus == "done" {
			nui.Pill(c, nui.T("Reported done"), nui.ToneOK)
		}
		if s.Merged > 0 {
			nui.Pill(c, nui.T("{0} merged", s.Merged), nui.ToneAccent)
		}
	})
	if !nui.Can(w, "approve") {
		return
	}
	id := s.Task.ID
	ui.Row(c).Gap(6).Children(func() {
		if nui.Btn(c.Key("acc"+id), nui.T("Accept"), "checkmark", nui.BtnPrimary, nui.BtnXs).Clicked() {
			acceptTask(p, id, true)
		}
		if nui.Can(w, "full") && nui.Btn(c.Key("back"+id), nui.T("Send back to its lead"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
			if pageStateOf(p.App).st.cols.backFor == id {
				pageStateOf(p.App).st.cols.backFor = ""
			} else {
				pageStateOf(p.App).st.cols.backFor, pageStateOf(p.App).st.cols.backText = id, ""
			}
		}
	})
	if pageStateOf(p.App).st.cols.backFor != id {
		return
	}
	// Send back: one line to the lead, which takes the task up again.
	ui.Row(c).Height(30).Gap(4).Padding(0, 4, 0, 10).Radius(nui.RTile).Background(k.FieldBG).Border(1, k.FieldBorder).Children(func() {
		in := ui.TextInput(c, &pageStateOf(p.App).st.cols.backText).Placeholder(nui.T("What should the lead change?")).Label(nui.T("Send back to the lead")).
			FontSize(nui.FSXs).Grow(1).MinWidth(0).Background(ui.Transparent).Border(0, ui.Transparent)
		send := in.Submitted()
		if nui.IconBtn(c, "arrow.up", nui.T("Send back to the lead"), 12).Clicked() {
			send = true
		}
		if text := strings.TrimSpace(pageStateOf(p.App).st.cols.backText); send && text != "" {
			p.App.Do(func(ctx context.Context, src client.Source) error {
				ops, ok := src.(client.TeamAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return ops.SendTeam(ctx, id, "", text)
			}, func() { pageStateOf(p.App).st.cols.backFor, pageStateOf(p.App).st.cols.backText = "", "" })
		}
	})
}

// acceptTask marks a task accepted (验收) on the Hub, or takes it back.
func acceptTask(p *nui.Page, id string, on bool) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		a, ok := s.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return a.AcceptTask(ctx, id, on)
	}, nil)
}

// resumeRow: a stopped lead (not asleep) waits to be resumed: Resume, or
// for a conversation handed off, the one that took over.
func resumeRow(c *ui.Context, p *nui.Page, w *client.Workspace, s client.TaskSummary) {
	if s.Accepted || !nui.Can(w, "full") {
		return
	}
	for _, a := range client.TeamOf(w, s.Task.ID) {
		if a.ID != s.Lead || a.Status != client.StatusStopped || a.Asleep {
			continue
		}
		a := a
		ui.Row(c).Children(func() {
			if a.HandedTo != "" {
				if nui.Btn(c.Key("handed:"+a.ID), nui.HandedOffText(a.HandedToName), "", nui.BtnGhost, nui.BtnXs).Padding(0, 4).Clicked() {
					p.Go("/session/" + a.HandedTo)
				}
			} else if nui.Btn(c.Key("resume:"+a.ID), nui.T("Resume"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
				p.App.ResumeNode(a.ID)
			}
		})
	}
}

func finishedWord(w *client.Workspace, s client.TaskSummary) string {
	if s.Accepted {
		return nui.T("Accepted")
	}
	asleep := false
	for _, a := range client.TeamOf(w, s.Task.ID) {
		asleep = asleep || a.Asleep
	}
	if asleep {
		return nui.T("Asleep")
	}
	return nui.T("Stopped")
}

// memberRow: the team's members as small marks with their status dots;
// a click opens that member's conversation. Accepted tasks get an Undo.
func memberRow(c *ui.Context, p *nui.Page, w *client.Workspace, s client.TaskSummary) {
	k := nui.Tok(c)
	ui.Row(c).Gap(4).Wrap().MarginTop(2).Children(func() {
		n := 0
		for _, a := range client.TeamOf(w, s.Task.ID) {
			if a.Role == client.RoleSubagent {
				continue
			}
			if n++; n > 8 {
				continue
			}
			a := a
			name := nui.RoleName(a)
			tip := name + " · " + nui.StatusText(a.Status)
			if st := client.StepOf(a); st != "" && a.Status == client.StatusRunning {
				tip += " · " + st
			}
			b := ui.ButtonBase(c.Key(a.ID)).Size(22, 22).Label(name).Tooltip(tip)
			b.Children(func() {
				m := nui.Mark(c, a.Icon, a.ProgramName, 20)
				if a.Asleep || a.Status == client.StatusStopped {
					m.Opacity(.55)
				}
				col := nui.StatusColor(c, a.Status)
				if len(client.AttentionForSession(w, a.ID)) > 0 {
					col = k.Orange
				}
				ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(9, 9).Radius(4.5).Background(over(k.FrostBG, k.WindowTint.Alpha(1))).Center().
					Children(func() { nui.Dot(c, col, 6) })
			})
			if b.Clicked() {
				nui.OpenAgent(p.App, a, nui.CmdClick(b))
			}
		}
		if n > 8 {
			nui.Faint(c, fmt.Sprintf("+%d", n-8))
		}
		ui.Spacer(c)
		deliverablesPill(c, p, s)
		if s.Accepted && nui.Can(w, "approve") {
			if nui.Btn(c.Key("undo"+s.Task.ID), nui.T("Undo accept"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				acceptTask(p, s.Task.ID, false)
			}
		}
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

// itsTaskLine is the card's fixed line under its title: "Its task" and
// what the task asks, in one line (the whole in its tooltip).
func itsTaskLine(c *ui.Context, w *client.Workspace, s client.TaskSummary) {
	k := nui.Tok(c)
	text := TaskText(w, s)
	if text == "" {
		text = "—"
	}
	ui.RichText(c,
		ui.Span{Text: nui.T("Its task") + "  ", Weight: 600, Color: k.Text3, Size: nui.FS2xs},
		ui.Span{Text: nui.ShortPaths(text), Color: k.Text2, Size: nui.FSXs}).SingleLine().MinWidth(0).Tooltip(text)
}

// deliverablesPill is a card's count of deliverables, in every column; a
// click opens the deliverables page at that task's, as many as it counts.
func deliverablesPill(c *ui.Context, p *nui.Page, s client.TaskSummary) {
	if s.Deliverables <= 0 {
		return
	}
	k := nui.Tok(c)
	label := nui.T("{0} deliverables", s.Deliverables)
	b := ui.ButtonBase(c.Key("dl"+s.Task.ID)).Height(20).Padding(0, 8).Gap(4).Radius(999).Background(k.GrayBG).Shrink(0).
		Label(label).Tooltip(nui.T("Open its deliverables"))
	if b.Hovered() {
		b.Background(over(k.Hover, k.GrayBG))
	}
	b.Children(func() {
		nui.Icon(c, "doc", 11).TextColor(k.GrayFG)
		ui.Text(c, label).FontSize(nui.FSXs).FontWeight(600).TextColor(k.GrayFG).SingleLine()
	})
	if b.Clicked() {
		p.Go("/deliverables?task=" + url.QueryEscape(s.Task.ID))
	}
}
