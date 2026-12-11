package board

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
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
	finOpen  bool              // the Finished column unfolded
	backFor  string            // the task whose "Send back" line is open
	backText string            // and its text
	accepted map[string]string // task → its title, accepted from here (for Undo)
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
			out = append(out, client.Summarize(w, t, now))
		}
	}
	return out
}

func columns(c *ui.Context, p *nui.Page, w *client.Workspace, inView []client.Agent) {
	k := nui.Tok(c)
	now := time.Now()
	sums := boardTasks(w, inView, now)
	type col struct {
		phase, label string
		st           client.Status
	}
	cols := []col{
		{client.PhaseNeeds, "Needs you", client.StatusWaiting},
		{client.PhaseWorking, "In progress", client.StatusRunning},
		{client.PhaseAccept, "To accept", client.StatusDone},
		{client.PhaseFinished, "Finished", client.StatusStopped},
	}
	ui.Row(c).Gap(12).AlignItems(ui.Start).MarginTop(8).Children(func() {
		for _, cl := range cols {
			var list []client.TaskSummary
			for _, s := range sums {
				if s.Phase == cl.phase {
					list = append(list, s)
				}
			}
			nui.Frost(c, ui.Column(c.Key(cl.phase)).Grow(1).Basis(0).MinWidth(0).Radius(nui.RStrip).Padding(8).MinHeight(120)).Children(func() {
				ui.Row(c).Gap(6).Padding(4, 6, 8, 6).Children(func() {
					nui.Status(c, cl.st, nui.T(cl.label))
					ui.Text(c, fmt.Sprint(len(list))).FontSize(nui.FSSm).TextColor(k.Text3)
				})
				ui.Column(c).Gap(8).Children(func() {
					if cl.phase == client.PhaseFinished {
						finishedColumn(c, p, w, list, now)
						return
					}
					if len(list) == 0 {
						ui.Text(c, nui.T(emptyWords[cl.phase])).FontSize(nui.FSXs).TextColor(k.Text3).Padding(4, 6)
					}
					for _, s := range list {
						taskCard(c.Key(s.Task.ID), p, w, s, now)
					}
				})
			})
		}
	})
}

var emptyWords = map[string]string{
	client.PhaseNeeds:   "Nothing waits for you",
	client.PhaseWorking: "No team at work",
	client.PhaseAccept:  "Nothing to accept",
}

// finishedColumn: one line, "N finished today", that unfolds the cards.
func finishedColumn(c *ui.Context, p *nui.Page, w *client.Workspace, list []client.TaskSummary, now time.Time) {
	k := nui.Tok(c)
	y, mo, d := now.Date()
	today := 0
	for _, s := range list {
		if !s.Ended.Before(time.Date(y, mo, d, 0, 0, 0, 0, now.Location())) {
			today++
		}
	}
	line := nui.T("{0} finished today", today)
	if len(list) > today {
		line += " · " + nui.T("{0} in all", len(list))
	}
	b := ui.ButtonBase(c).Gap(6).Padding(6).Radius(nui.RTile).Justify(ui.Start).Label(line)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		icon := "chevron.right"
		if pageStateOf(p.App).st.cols.finOpen {
			icon = "chevron.down"
		}
		nui.Icon(c, icon, 11).TextColor(k.Text3)
		ui.Text(c, line).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
	})
	if b.Clicked() {
		pageStateOf(p.App).st.cols.finOpen = !pageStateOf(p.App).st.cols.finOpen
	}
	if pageStateOf(p.App).st.cols.finOpen {
		for _, s := range list {
			taskCard(c.Key(s.Task.ID), p, w, s, now)
		}
	}
}

// taskCard is one task's card: its project, title, what it needs or
// does, and its members.
func taskCard(c *ui.Context, p *nui.Page, w *client.Workspace, s client.TaskSummary, now time.Time) {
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
	if card.Clicked() && s.Lead != "" && !nui.Beside(p.App, card, s.Lead) {
		p.Go("/session/" + s.Lead)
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
	k := nui.Tok(c)
	canApprove := nui.Can(w, "approve")
	show := s.Needs
	if len(show) > 3 {
		show = show[:3]
	}
	for i, n := range show {
		n := n
		ui.Column(c.Key(i)).Gap(5).Padding(7, 8).Radius(nui.RTile).Background(k.OrangeBG).Children(func() {
			line := ui.ButtonBase(c).Justify(ui.Start).Label(NeedText(n)).Tooltip(n.Agent + " · " + n.Text)
			line.Children(func() {
				ui.Text(c, NeedText(n)).FontSize(nui.FSXs).FontWeight(600).LineHeight(1.35).TextColor(k.OrangeFG).MaxLines(2)
			})
			if line.Clicked() {
				p.Go("/session/" + n.AgentID)
			}
			if n.Kind == client.NeedApproval && n.Approval != nil && canApprove {
				id := n.Approval.ID
				ui.Row(c).Gap(6).Children(func() {
					if nui.Btn(c.Key("ok"+id), nui.T("Approve"), "", nui.BtnPrimary, nui.BtnXs).Clicked() {
						approvals.AnswerWith(p, client.AnswerInput{ID: id, Decision: "allow_once"})
					}
					if nui.Btn(c.Key("no"+id), nui.T("Reject"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
						approvals.AnswerWith(p, client.AnswerInput{ID: id, Decision: "reject_once"})
					}
					ui.Spacer(c)
					nui.Faint(c, n.Agent).SingleLine().Shrink(1).MinWidth(0)
				})
			}
		})
	}
	if more := len(s.Needs) - len(show); more > 0 {
		nui.Faint(c, nui.T("{0} more", more))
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
		if s.Deliverables > 0 {
			nui.Pill(c, nui.T("{0} deliverables", s.Deliverables), nui.ToneGray)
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
	pending := nui.ApprovalsOf(w)
	ui.Row(c).Gap(4).MarginTop(2).Children(func() {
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
				if pending[a.ID] > 0 {
					col = k.Orange
				}
				ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(9, 9).Radius(4.5).Background(over(k.FrostBG, k.WindowTint.Alpha(1))).Center().
					Children(func() { nui.Dot(c, col, 6) })
			})
			if b.Clicked() {
				p.Go("/session/" + a.ID)
			}
		}
		if n > 8 {
			nui.Faint(c, fmt.Sprintf("+%d", n-8))
		}
		ui.Spacer(c)
		if s.Accepted && nui.Can(w, "approve") {
			if nui.Btn(c.Key("undo"+s.Task.ID), nui.T("Undo accept"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
				acceptTask(p, s.Task.ID, false)
			}
		}
	})
}
