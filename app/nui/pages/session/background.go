package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Background tasks, Codex's reviews and its goal.
//
// What the agent keeps running in the background (a command put there, a
// sub-agent sent there) shows as the header's Background chip while the
// session has any: their number, its dot pulsing while one runs. It opens
// a panel (a sheet on a phone) listing them with how long they ran, their
// last lines of output and Stop where the agent can stop one. A task that
// ends is a quiet line of the conversation, not a notification.
//
// A Codex session reviews its changes ("Review changes…" in the header's
// ⋯ and the Changes panel: the uncommitted changes, against a branch, one
// commit) as a turn of the conversation, which ends in a review card; a
// finding opens its file's diff in the Changes panel. "Set a goal…" gives
// Codex an objective it keeps pursuing over turns: the goal bar above the
// composer shows it, with Pause, Resume, Edit and Clear. Both are Codex's
// own commands (/review, /review-branch, /review-commit, /goal), sent as
// messages to Paddock's Codex driver and the Codex ACP adapter alike; only
// pausing and clearing a goal go at once, where the source can
// (BackgroundOps.ControlGoal: Paddock's driver), since a message would
// wait for the turn the goal runs.

// bgState is the background panel's and the review and goal dialogs'.
type bgState struct {
	open bool
	err  string
	// review asks for the branch or commit to review; goal for the
	// objective (edit: the goal there is changed).
	review *reviewAsk
	goal   *goalAsk
}

type reviewAsk struct {
	cmd   string // client.CmdReviewBranch or client.CmdReviewCommit
	value string
	open  bool
}

type goalAsk struct {
	text string
	edit bool
	open bool
}

func bgOps(s client.Source) (client.BackgroundOps, error) {
	if b, ok := s.(client.BackgroundOps); ok {
		return b, nil
	}
	return nil, client.ErrUnsupported
}

// ── the Background chip and its panel ────────────────────────

// runningTasks counts the tasks that go on.
func runningTasks(d *client.SessionDetail) int {
	n := 0
	for _, t := range d.Tasks {
		if t.Running() {
			n++
		}
	}
	return n
}

// bgChip is the header's Background chip, while the session has tasks:
// how many, a dot that pulses while one runs. It opens the panel (below
// it; a sheet on a phone).
func bgChip(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, width float32) {
	if len(d.Tasks) == 0 {
		st.bg.open = false
		return
	}
	k := nui.Tok(c)
	running := runningTasks(d)
	label := nui.T("Background")
	count := fmt.Sprint(len(d.Tasks))
	tip := nui.T("{0} running in the background", running)
	if running == 0 {
		tip = nui.T("Background tasks, all ended")
	} else {
		count = fmt.Sprint(running)
	}
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Gap(6).Radius(nui.RBtn).Shrink(0).Background(k.BtnBG).Border(1, k.BtnBorder).
		TextColor(k.Text).Label(label + " · " + count).Tooltip(tip)
	if st.bg.open {
		b.Background(k.AccentSoft)
	} else if b.Hovered() {
		b.Opacity(0.92)
	}
	b.Children(func() {
		dot := ui.Box(c).Size(7, 7).Radius(4).Background(k.Text3)
		if running > 0 {
			dot.Background(k.Green).Opacity(0.35 + 0.65*dot.Loop("pulse", 1400*time.Millisecond, ui.Bounce(ui.EaseInOut)))
		}
		if width >= 1100 && !p.Phone {
			ui.Text(c, label).FontSize(nui.FSSm).FontWeight(500).SingleLine()
		}
		ui.Text(c, count).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
	})
	if b.Clicked() {
		st.bg.open, st.bg.err = !st.bg.open, ""
	}
	if p.Phone {
		return // the sheet is one of the page's overlays
	}
	ui.PopoverBase(c, b, &st.bg.open, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomRight, ui.AnchorTopRight)
		nui.MenuGlass(c, panel.Margin(8, 0, 0, 0).Width(400).MaxHeight(520)).Label(nui.T("Background tasks"))
		panel.Children(func() { tasksPanel(c, p, st, d) })
	})
}

// tasksSheet is the panel as a phone's sheet.
func tasksSheet(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	nui.GuardDialog(c, &st.bg.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.ScrimSoft).Justify(ui.End).AlignItems(ui.Stretch)
		_, h := c.Size()
		panel.MaxHeight(h*.8).Radius(18, 18, 0, 0).Clip().Background(k.SheetBG).Border(1, k.GlassBorder).Label(nui.T("Background tasks"))
		panel.Children(func() { tasksPanel(c, p, st, d) })
	})
}

// tasksPanel lists the session's background tasks, running ones first.
func tasksPanel(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	full := nui.Can(p.Workspace(), "full")
	ui.Row(c).Padding(12, 12, 8, 16).Gap(8).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
		nui.Icon(c, "terminal", 14).TextColor(k.AccentInk)
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, nui.T("Background tasks")).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Text(c, nui.T("Tasks still running after the turn")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1)
		})
		if nui.IconBtn(c, "xmark", nui.T("Close"), 12).Clicked() {
			st.bg.open = false
		}
	})
	if st.bg.err != "" {
		ui.Text(c, st.bg.err).FontSize(nui.FSSm).TextColor(k.RedFG).Padding(6, 16)
	}
	var order []client.BackgroundTask
	for _, t := range d.Tasks {
		if t.Running() {
			order = append(order, t)
		}
	}
	for i := len(d.Tasks) - 1; i >= 0; i-- {
		if !d.Tasks[i].Running() {
			order = append(order, d.Tasks[i])
		}
	}
	nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(8, 12, 12, 12).Gap(8).Children(func() {
			for _, t := range order {
				taskRow(c.Key(t.ID), p, st, d, t, full)
			}
		})
	})
}

// taskRow is one task: its state, title, how long it ran, its command and
// last lines; Stop while it runs, where the agent can stop it.
func taskRow(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, t client.BackgroundTask, full bool) {
	k := nui.Tok(c)
	col, status := k.Text3, taskStatusText(t.Status)
	switch t.Status {
	case client.TaskRunning, client.TaskPaused:
		col = k.Green
	case client.TaskFailed:
		col = k.RedFG
	}
	nui.Card(c).Padding(10, 12).Gap(6).Label(t.Title).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(col).Shrink(0)
			ui.Text(c, t.Title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).Tooltip(t.Title)
			ui.Text(c, status+" · "+taskElapsed(t)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
			if t.Running() && t.CanStop && full {
				if nui.Btn(c, nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnXs).Label(nui.T("Stop {0}", t.Title)).Tooltip(nui.T("Stop this task. The agent goes on.")).Clicked() {
					stopTask(p, st, d.Agent.ID, t.ID)
				}
			}
		})
		if t.Command != "" && t.Command != t.Title {
			ui.Text(c, "$ "+t.Command).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Tooltip(t.Command)
		}
		if out := lastLines(t.Output, 6); out != "" {
			ui.Text(c, out).Font(nui.Mono).FontSize(10.5).TextColor(k.Text2).Padding(6, 8).Radius(6).Background(k.Well).FillWidth()
		}
		if t.Summary != "" && !t.Running() {
			ui.Text(c, t.Summary).FontSize(nui.FSXs).TextColor(k.Text3)
		}
	})
}

// taskStatusText words a task's status.
func taskStatusText(s string) string {
	switch s {
	case client.TaskPaused:
		return nui.T("Paused")
	case client.TaskDone:
		return nui.T("Done")
	case client.TaskFailed:
		return nui.T("Failed")
	case client.TaskStopped:
		return nui.T("Stopped")
	}
	return nui.T("Running")
}

// taskElapsed is how long a task has run, or ran.
func taskElapsed(t client.BackgroundTask) string {
	end := t.Ended
	if end.IsZero() {
		end = time.Now()
	}
	if t.Started.IsZero() || end.Before(t.Started) {
		return ""
	}
	return nui.DurationText(end.Sub(t.Started).Round(time.Second).Seconds())
}

// lastLines is the end of a task's output, n lines at most.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func stopTask(p *nui.Page, st *state, id, tid string) {
	st.bg.err = ""
	p.App.Do(func(ctx context.Context, s client.Source) error {
		b, err := bgOps(s)
		if err != nil {
			return err
		}
		err = b.StopBackground(ctx, id, tid)
		if err != nil {
			p.App.Update(func() { st.bg.err = nui.ErrText(err) })
		}
		return err
	}, func() { p.App.Reload("session:" + id) })
}

// ── Codex: reviews and the goal ──────────────────────────────

// nativeCodex: the session runs Codex through Paddock's own driver, which
// takes Codex's commands whether it has listed them yet or not.
func nativeCodex(d *client.SessionDetail) bool {
	return d.Agent.Program == "codex" && d.Agent.Driver == "native"
}

// canReview: a Codex session that reviews (Paddock's driver, or an
// adapter that lists /review).
func canReview(d *client.SessionDetail) bool {
	return d.Agent.Program == "codex" && (nativeCodex(d) || client.HasCommand(d.Commands, client.CmdReview))
}

// canGoal: a Codex session that takes a goal.
func canGoal(d *client.SessionDetail) bool {
	return d.Agent.Program == "codex" && (nativeCodex(d) || client.HasCommand(d.Commands, client.CmdGoal))
}

// sendCommand sends one of Codex's commands as a message: it runs as a
// turn, after the one running.
func sendCommand(p *nui.Page, id, text string) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		return s.Prompt(ctx, id, client.PromptInput{Text: text})
	}, func() { p.App.Reload("session:" + id) })
}

// reviewMenu is "Review changes…"'s choices: the uncommitted changes at
// once; a branch or a commit asks which.
func reviewMenu(m *ui.Menu, p *nui.Page, st *state, d *client.SessionDetail) {
	id := d.Agent.ID
	if m.Item(nui.T("Uncommitted changes")).Chosen() {
		sendCommand(p, id, "/"+client.CmdReview)
	}
	if m.Item(nui.T("Against a branch…")).Chosen() {
		st.bg.review = &reviewAsk{cmd: client.CmdReviewBranch, value: "main", open: true}
	}
	if m.Item(nui.T("A commit…")).Chosen() {
		st.bg.review = &reviewAsk{cmd: client.CmdReviewCommit, open: true}
	}
}

// reviewButton is the Changes panel's "Review changes…".
func reviewButton(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	if !canReview(d) || !nui.Can(p.Workspace(), "full") {
		return
	}
	nui.Btn(c, nui.T("Review changes…"), "magnifyingglass", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Codex reviews the changes")).
		PopoverMenuButton(func(m *ui.Menu) { reviewMenu(m, p, st, d) })
}

// reviewDialog asks for the branch or the commit to review.
func reviewDialog(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	ra := st.bg.review
	if ra == nil {
		return
	}
	k := nui.Tok(c)
	title, label := nui.T("Review against a branch"), nui.T("Base branch")
	if ra.cmd == client.CmdReviewCommit {
		title, label = nui.T("Review a commit"), nui.T("Commit")
	}
	send := func() {
		v := strings.TrimSpace(ra.value)
		if v == "" {
			return
		}
		ra.open = false
		sendCommand(p, d.Agent.ID, "/"+ra.cmd+" "+v)
	}
	nui.GuardDialog(c, &ra.open, []nui.DialogOpt{nui.Busy(strings.TrimSpace(ra.value) != "")}, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(400).Padding(20).Gap(12).Radius(nui.RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(title)
		panel.Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text)
			in := ui.TextInput(c, &ra.value).FillWidth().AutoFocus().Label(label).Placeholder(label)
			if ra.cmd == client.CmdReviewCommit {
				in.Font(nui.Mono)
			}
			if in.Submitted() {
				send()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					ra.open = false
				}
				if nui.Btn(c, nui.T("Review"), "", nui.BtnPrimary, nui.BtnMd).Disabled(strings.TrimSpace(ra.value) == "").Clicked() {
					send()
				}
			})
		})
	})
	if !ra.open {
		st.bg.review = nil
	}
}

// reviewCard is a review the agent ran: what it reviewed, its verdict and
// its findings; a finding opens its file's diff in the Changes panel.
func reviewCard(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	k := nui.Tok(c)
	r := it.Review
	nui.Card(c).Padding(12, 14).Gap(10).Label(nui.T("Review")).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "magnifyingglass", 13).TextColor(k.AccentInk)
			head := nui.T("Review")
			if r.Target != "" {
				head = nui.T("Review of {0}", r.Target)
			}
			ui.Text(c, head).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
			ui.Spacer(c)
			switch {
			case r.Running:
				ui.Spinner(c).Size(12, 12)
				ui.Text(c, nui.T("Reviewing…")).FontSize(nui.FSXs).TextColor(k.Text3)
			case len(r.Findings) == 0:
				ui.Text(c, nui.T("No findings")).FontSize(nui.FSXs).TextColor(k.GreenFG)
			default:
				ui.Text(c, nui.T("{0} findings", len(r.Findings))).FontSize(nui.FSXs).TextColor(k.Text3)
			}
		})
		if r.Text != "" {
			ui.Text(c, r.Text).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		for i, f := range r.Findings {
			finding(c.Key(fmt.Sprintf("%s:%d", it.ID, i)), p, st, f)
		}
	})
}

// finding is one finding: its priority, title and place; a click opens the
// file's diff.
func finding(c *ui.Context, p *nui.Page, st *state, f client.ReviewFinding) {
	k := nui.Tok(c)
	file := displayPath(st, f.File)
	where := file
	switch {
	case f.Start > 0 && f.End > f.Start:
		where += fmt.Sprintf(":%d–%d", f.Start, f.End)
	case f.Start > 0:
		where += fmt.Sprintf(":%d", f.Start)
	}
	b := ui.ButtonBase(c).Padding(8, 10).Gap(4).Radius(8).Justify(ui.Start).AlignItems(ui.Stretch).Column().Border(1, k.Hairline).
		Label(f.Title).Tooltip(nui.T("Open {0}'s diff", file))
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if f.Priority != "" {
				col, bg := k.Text2, k.Well
				switch f.Priority {
				case "P0", "P1":
					col, bg = k.RedFG, k.RedBG
				case "P2":
					col, bg = k.OrangeFG, k.OrangeBG
				}
				ui.Text(c, f.Priority).FontSize(nui.FS2xs).FontWeight(600).TextColor(col).Padding(1, 5).Radius(4).Background(bg).Shrink(0)
			}
			ui.Text(c, f.Title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).Shrink(1)
		})
		if where != "" {
			ui.Text(c, where).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.AccentInk).SingleLine().TruncateStart()
		}
		if f.Body != "" {
			ui.Text(c, f.Body).FontSize(nui.FSXs).TextColor(k.Text2)
		}
	})
	if b.Clicked() && f.File != "" {
		openInChanges(p, st, file)
	}
}

// displayPath is a path under the session's directory without it.
func displayPath(st *state, path string) string {
	if st.dir != "" {
		if rest, ok := strings.CutPrefix(path, strings.TrimRight(st.dir, "/")+"/"); ok {
			return rest
		}
	}
	return path
}

// goalStatusText words a goal's status.
func goalStatusText(s string) string {
	switch s {
	case "active":
		return nui.T("Active")
	case "paused":
		return nui.T("Paused")
	case "blocked":
		return nui.T("Blocked")
	case "usageLimited":
		return nui.T("Usage limit reached")
	case "budgetLimited":
		return nui.T("Token budget used up")
	case "complete":
		return nui.T("Complete")
	}
	return s
}

// goalBar is the goal above the composer while the session has one: its
// objective and status, and Pause or Resume, Edit and Clear.
func goalBar(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	g := d.Goal
	if g == nil {
		return
	}
	k := nui.Tok(c)
	full := nui.Can(w, "full")
	pad := float32(24)
	if p.Phone {
		pad = 12
	}
	ui.Column(c).Shrink(0).Padding(6, pad, 0, pad).AlignItems(ui.Center).Children(func() {
		bar := ui.Row(c).FillWidth().MaxWidth(760).Gap(8).Padding(6, 8, 6, 12).Radius(12).AlignItems(ui.Center).
			Background(k.AccentSoft).Label(nui.T("Goal"))
		bar.Children(func() {
			nui.Icon(c, "pin", 13).TextColor(k.AccentInk)
			ui.Text(c, nui.T("Goal")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.AccentInk).Shrink(0)
			ui.Text(c, g.Objective).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).Tooltip(goalTip(g))
			col := k.Text2
			if g.Status == "active" {
				col = k.GreenFG
			}
			ui.Text(c, goalStatusText(g.Status)).FontSize(nui.FSXs).TextColor(col).SingleLine().Shrink(0)
			if !full {
				return
			}
			id := d.Agent.ID
			switch g.Status {
			case "active":
				if nui.IconBtn(c, "pause", nui.T("Pause the goal"), 13).Clicked() {
					goalNow(p, d, "pause")
				}
			case "paused", "blocked", "usageLimited":
				if nui.IconBtn(c, "play", nui.T("Resume the goal"), 13).Clicked() {
					sendCommand(p, id, "/"+client.CmdGoal+" resume")
				}
			}
			if nui.IconBtn(c, "rename", nui.T("Edit the goal"), 13).Clicked() {
				st.bg.goal = &goalAsk{text: g.Objective, edit: true, open: true}
			}
			if nui.IconBtn(c, "xmark", nui.T("Clear the goal"), 12).Clicked() {
				goalNow(p, d, "clear")
			}
		})
	})
}

// goalTip is the goal in full, with what it used.
func goalTip(g *client.Goal) string {
	tip := g.Objective
	if g.TokensUsed > 0 {
		used := nui.TokensText(g.TokensUsed) + " tokens"
		if g.TokenBudget > 0 {
			used += " / " + nui.TokensText(g.TokenBudget)
		}
		tip += "\n" + used
	}
	if g.Seconds > 0 {
		tip += " · " + nui.DurationText(float64(g.Seconds))
	}
	return tip
}

// goalNow pauses or clears the goal: at once where the source can (the
// running turn may be the goal's), else as /goal, after the turn.
func goalNow(p *nui.Page, d *client.SessionDetail, action string) {
	id, native := d.Agent.ID, nativeCodex(d)
	p.App.Do(func(ctx context.Context, s client.Source) error {
		if b, err := bgOps(s); err == nil && native {
			return b.ControlGoal(ctx, id, action, "")
		}
		return s.Prompt(ctx, id, client.PromptInput{Text: "/" + client.CmdGoal + " " + action})
	}, func() { p.App.Reload("session:" + id) })
}

// goalDialog asks for the goal's objective, a new one or the one there
// edited; it is sent as /goal, which starts Codex on it.
func goalDialog(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	ga := st.bg.goal
	if ga == nil {
		return
	}
	k := nui.Tok(c)
	title := nui.T("Set a goal")
	if ga.edit {
		title = nui.T("Edit the goal")
	}
	send := func() {
		v := strings.TrimSpace(ga.text)
		if v == "" {
			return
		}
		ga.open = false
		sendCommand(p, d.Agent.ID, "/"+client.CmdGoal+" "+v)
	}
	nui.GuardDialog(c, &ga.open, []nui.DialogOpt{nui.Busy(strings.TrimSpace(ga.text) != "")}, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(460).Padding(20).Gap(12).Radius(nui.RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(title)
		panel.Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text)
			nui.Faint(c, nui.T("Codex keeps working toward it until done, paused or cleared."))
			ui.TextArea(c, &ga.text).Lines(3, 8).FillWidth().AutoFocus().Label(nui.T("Objective")).Placeholder(nui.T("What should be true when Codex is done?"))
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					ga.open = false
				}
				if nui.Btn(c, nui.T("Set goal"), "", nui.BtnPrimary, nui.BtnMd).Disabled(strings.TrimSpace(ga.text) == "").Clicked() {
					send()
				}
			})
		})
	})
	if !ga.open {
		st.bg.goal = nil
	}
}

// codexMenu is the header ⋯'s lines for Codex's commands.
func codexMenu(m *ui.Menu, p *nui.Page, st *state, d *client.SessionDetail) {
	if canReview(d) {
		nui.MenuLine(m.Submenu(nui.T("Review changes…"), func(m *ui.Menu) { reviewMenu(m, p, st, d) }), "eye", nui.T("Review changes…"), "")
	}
	if canGoal(d) {
		label := nui.T("Set a goal…")
		if d.Goal != nil {
			label = nui.T("Edit the goal…")
		}
		if nui.MenuLine(m.Item(label), "result", label, nui.T("Codex keeps working toward it")).Chosen() {
			ga := &goalAsk{open: true}
			if d.Goal != nil {
				ga.text, ga.edit = d.Goal.Objective, true
			}
			st.bg.goal = ga
		}
	}
}
