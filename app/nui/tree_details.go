package nui

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"strings"
)

// ── The hover card ──────────────────────────────────────────

var nameSources = map[string]string{"user": "Named by you", "delegate": "Named by its lead", "auto": "Named from its task", "fallback": "Default name"}

// HoverCard shows an agent's card by anchor after the pointer rests on it
// (treeops.tsx AgentHoverCard): its name, vendor, model, machine, who
// delegated it and what it was asked to do.
func (a *App) HoverCard(c *ui.Context, anchor ui.Element, n TreeNode) {
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.AttachTo(anchor, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0)
		a.hoverCardBody(c, tip, n)
	})
}

// AgentNote is an agent in a few words: a sub-agent's state, what the
// agent is doing ("Wants to run npm install"), else its state.
func AgentNote(ag client.Agent) string {
	switch {
	case ag.Role == client.RoleSubagent:
		return T("Sub-agent") + " · " + StatusText(ag.Status)
	case ag.Asleep:
		return AsleepText(ag) + mergeWord(ag) // cleanwt.go
	case ag.Background:
		return T("Running in the background")
	case ag.Activity != "":
		return ShortPaths(ag.Activity)
	}
	return StatusText(ag.Status)
}

func (a *App) hoverCardBody(c *ui.Context, card ui.Element, n TreeNode) {
	k := Tok(c)
	w := a.Workspace()
	var ag *client.Agent
	if w != nil {
		for i := range w.Agents {
			if w.Agents[i].ID == n.ID {
				ag = &w.Agents[i]
			}
		}
	}
	name, model, device, src, by, fork, desc := n.Name, n.Model, n.Device, "", "", "", ""
	if ag != nil {
		name, model, device = RoleName(*ag), ag.Model, ag.Device
		if s, ok := nameSources[ag.NameSource]; ok {
			src = T(s)
		}
		byID := ag.DelegatedBy
		if byID == "" && ag.Origin == "" {
			byID = ag.ParentID
		}
		by = WhoName(w, byID)
		for _, x := range w.Agents {
			if ag.Origin != "" && x.ID == ag.Origin {
				fork = RoleName(x)
			}
		}
		desc = ag.TaskDesc
	}
	bg := ui.RGBA(255, 255, 255, .97)
	if k.Dark {
		bg = ui.RGBA(40, 40, 44, .97)
	}
	card.Width(280).Padding(12, 14).Gap(6).Radius(RTile).Background(bg).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow)
	card.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			Mark(c, n.Icon, n.ProgramName, 28)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontWeight(600).TextColor(k.Text).SingleLine()
				sub := n.ProgramName
				if src != "" {
					sub += " · " + src
				}
				Faint(c, sub).SingleLine()
			})
		})
		row := func(label, value string, mono bool) {
			if value == "" {
				return
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, label).FontSize(FSXs).TextColor(k.Text3).Width(84).Shrink(0)
				t := ui.Text(c, value).FontSize(FSXs).TextColor(k.Text).SingleLine().Shrink(1)
				if mono {
					t.Font(Mono)
				}
			})
		}
		if ag != nil {
			// What it is doing, or its state: the line under its name the
			// session page's agent tree had.
			ui.Text(c, AgentNote(*ag)).FontSize(FSXs).TextColor(k.Text2).Wrap().MaxLines(2)
		}
		row(T("Model"), model, true)
		row(T("Machine"), device, false)
		row(T("Task from"), by, false)
		if ag != nil {
			row(T("Branch"), MergeText(*ag), false)
		}
		row(T("Forked from"), fork, false)
		if desc != "" {
			ui.Text(c, desc).FontSize(FSXs).TextColor(k.Text2).Wrap().MaxLines(4).Padding(6, 0, 0, 0).
				BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline)
		}
	})
}

// ── Links ───────────────────────────────────────────────────

// SplitLinks shows, at a node, the "Split out →" links to the trees split
// out of it, indented by indent.
func (a *App) SplitLinks(c *ui.Context, w *client.Workspace, id string, indent float32) {
	if w == nil {
		return
	}
	k := Tok(c)
	here := ""
	for _, x := range w.Agents {
		if x.ID == id {
			here = ProjectOf(w, x)
		}
	}
	for _, x := range w.Agents {
		if x.SplitFrom != id {
			continue
		}
		label := T("Split out →") + " " + NodeLabel(NodeOfAgent(w, x))
		if p := ProjectOf(w, x); p != here {
			for _, pr := range w.Projects {
				if pr.ID == p {
					label += " · " + pr.Name
				}
			}
		}
		to := "/session/" + x.ID
		b := ui.ButtonBase(c.Key("split:"+x.ID)).Height(22).Padding(0, 8, 0, indent).Gap(5).Radius(RItem).Justify(ui.Start).
			TextColor(k.Text3).Tooltip(T("Split out into its own tree"))
		if b.Hovered() {
			treeRowFill(b, indent, k.Hover).TextColor(k.AccentInk)
		}
		b.Children(func() {
			Icon(c, "cut", 11)
			ui.Text(c, label).FontSize(FSXs).SingleLine().Shrink(1)
		})
		if b.Clicked() {
			a.Go(to)
		}
	}
}

// ── Workflow badges ─────────────────────────────────────────

var workflowKinds = map[string][2]string{
	"single": {"people", "Single agent"}, "lead_workers": {"people", "Lead + workers"}, "versions": {"arrow.triangle.branch", "Best of versions"},
	"loop": {"loop", "Loop until done"}, "review": {"loop", "Implement + review loop"}, "pipeline": {"arrow.right", "Pipeline"},
	"schedule": {"schedule", "Scheduled"}, "trigger": {"trigger", "Event trigger"}, "watch": {"watch", "Watch"},
}

// WorkflowOf is the workflow a tree (a task) belongs to: its current run
// or one of its past runs.
func WorkflowOf(w *client.Workspace, taskID string) *client.WorkflowInfo {
	if w == nil {
		return nil
	}
	wid := ""
	for _, t := range w.Tasks {
		if t.ID == taskID {
			wid = t.Workflow
		}
	}
	for i := range w.Workflows {
		f := &w.Workflows[i]
		if (wid != "" && f.ID == wid) || f.TaskID == taskID {
			return f
		}
		for _, r := range f.Runs {
			if r.TaskID == taskID {
				return f
			}
		}
	}
	return nil
}

// TreeBadges are a tree's workflow marks (workflows.tsx TreeBadges): the
// kinds' icons, the next run or the round; they open the workflow's menu
// (pause, run now, turn off).
func (a *App) TreeBadges(c *ui.Context, w *client.Workspace, task client.Task) {
	if len(task.Badges) == 0 {
		return
	}
	k := Tok(c)
	f := WorkflowOf(w, task.ID)
	tip := ""
	if f != nil {
		kind := workflowKinds[f.Kind]
		parts := []string{T(kind[1]), f.Title}
		if f.Cron != "" {
			parts = append(parts, f.Cron)
		}
		if !f.NextRun.IsZero() {
			parts = append(parts, T("Next run: {0}", f.NextRun.Local().Format("Jan 2 15:04")))
		}
		tip = strings.Join(parts, "\n")
	}
	b := ui.ButtonBase(c).Height(18).Padding(0, 5).Gap(4).Radius(9).Shrink(0).Background(k.Well).TextColor(k.Text2)
	if f != nil {
		b.Tooltip(tip).Label(tip)
		if f.Paused || f.Disabled {
			b.Opacity(.6)
		}
		if f.Status == client.StatusWaiting {
			b.TextColor(k.OrangeFG)
		}
	}
	b.Children(func() {
		for _, key := range task.Badges {
			Icon(c, key, 11)
			if f == nil {
				continue
			}
			switch {
			case key == "schedule" && !f.NextRun.IsZero() && !f.Paused:
				ui.Text(c, f.NextRun.Local().Format("15:04")).FontSize(FS2xs).SingleLine()
			case key == "loop" && f.Round > 0:
				s := fmt.Sprint(f.Round)
				if f.Limits != nil && f.Limits.MaxRounds > 0 {
					s = fmt.Sprintf("%d/%d", f.Round, f.Limits.MaxRounds)
				}
				ui.Text(c, s).FontSize(FS2xs).SingleLine()
			}
		}
	})
	if f == nil {
		return
	}
	id, paused, disabled := f.ID, f.Paused, f.Disabled
	keepsGoing := f.Kind != "single" && f.Kind != "lead_workers" && f.Kind != "versions"
	do := func(fn func(ctx context.Context, wf client.WorkspaceAPI) error) {
		a.Do(func(ctx context.Context, s client.Source) error {
			wf, ok := s.(client.WorkspaceAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return fn(ctx, wf)
		}, nil)
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		m.Item(f.Title).ID("title").Disabled(true)
		if !keepsGoing {
			return
		}
		pl := T("Pause")
		if paused {
			pl = T("Resume")
		}
		if m.Item(pl).ID("pause").Disabled(disabled).Chosen() {
			do(func(ctx context.Context, wf client.WorkspaceAPI) error { return wf.Pause(ctx, id, !paused) })
		}
		if m.Item(T("Run now")).ID("run").Disabled(disabled).Chosen() {
			do(func(ctx context.Context, wf client.WorkspaceAPI) error { return wf.RunNow(ctx, id) })
		}
		m.Separator()
		ol := T("Turn off")
		if disabled {
			ol = T("Turn on")
		}
		it := m.Item(ol).ID("off")
		if !disabled {
			it.Danger()
		}
		if it.Chosen() {
			do(func(ctx context.Context, wf client.WorkspaceAPI) error { return wf.Disable(ctx, id, !disabled) })
		}
	}, MenuLook(c))
}

// ── Fields and text ─────────────────────────────────────────

// Highlight is text with every match of q marked (conversations.tsx Hl);
// base styles the whole text.
func Highlight(c *ui.Context, text, q string, base ui.Span) ui.Element {
	k := Tok(c)
	if q == "" {
		base.Text = text
		return ui.RichText(c, base)
	}
	var spans []ui.Span
	lo, ql := strings.ToLower(text), strings.ToLower(q)
	i := 0
	for n := 0; n < 20; n++ {
		j := strings.Index(lo[i:], ql)
		if j < 0 || len(lo) != len(text) {
			break
		}
		j += i
		s := base
		s.Text = text[i:j]
		spans = append(spans, s)
		m := base
		m.Text = text[j : j+len(q)]
		m.Background = k.Gold.Alpha(.3)
		m.Radius = 3
		spans = append(spans, m)
		i = j + len(q)
	}
	s := base
	s.Text = text[i:]
	spans = append(spans, s)
	return ui.RichText(c, spans...)
}
