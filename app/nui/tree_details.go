package nui

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"strings"
)

// ── The hover card ──────────────────────────────────────────

var nameSources = map[string]string{"user": "Named by you", "delegate": "Named by its lead", "auto": "Named from its task", "fallback": "Default name"}

// HoverCard shows an agent's card by anchor after the pointer rests on it
// (treeops.tsx AgentHoverCard): its name, vendor, model, machine, who
// delegated it and what it was asked to do.
// It shows under anchor; a row of the sidebar has it beside the sidebar.
func (a *App) HoverCard(anchor ui.Element, id string) {
	a.hoverCard(anchor, id, ui.Placement{Offset: popGap, EdgeMargin: popEdge})
}

// treeCardPlace puts a sidebar row's card to the right of the sidebar, its
// top on the row's: over the page, never over the rows below. The card
// takes no pointer, so the way to another row is free.
var treeCardPlace = ui.Placement{Side: ui.SideRight, Offset: navPad + popGap, EdgeMargin: popEdge}

func (a *App) hoverCard(anchor ui.Element, id string, place ui.Placement) {
	name := func() string { ag, _ := a.agentNow(id); return RoleName(ag) }
	ui.TooltipBase(anchor.TooltipPlacement(place), name, func(tip ui.Element) {
		if ag, ok := agentIn(a.ws.Peek(), id); ok {
			a.hoverCardBody(tip, ag)
		}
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

// cardBG is the hover card's ground, opaque: nothing under it shows
// through.
var cardBG = style.LightDark(style.RGB(255, 255, 255), style.RGB(40, 40, 44))

func (a *App) hoverCardBody(card ui.Element, ag client.Agent) {
	k := Tok()
	w := a.ws.Peek()
	src := T(nameSources[ag.NameSource])
	byID := ag.DelegatedBy
	if byID == "" && ag.Origin == "" {
		byID = ag.ParentID
	}
	by, fork := WhoName(w, byID), ""
	if ag.Origin != "" {
		if x, ok := agentIn(w, ag.Origin); ok {
			fork = RoleName(x)
		}
	}
	card.Style(style.Width(280), style.Padding(12, 14), style.Gap(6), style.Radius(RTile), style.Background(cardBG), style.BorderWidth(1), style.BorderColor(k.GlassBorder),
		style.Shadow(style.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow}))
	card.Children(func() {
		ui.Row().Style(style.Gap(10)).Children(func() {
			Mark(ag.Icon, ag.ProgramName, 28)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(RoleName(ag)).Style(style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true))
				sub := ag.ProgramName
				if src != "" {
					sub += " · " + src
				}
				Faint(sub).Style(style.SingleLine(true))
			})
		})
		row := func(label, value string, mono bool) {
			if value == "" {
				return
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				ui.Text(label).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.Width(84), style.NoShrink(true))
				t := ui.Text(value).Style(style.FontSize(FSXs), style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1))
				if mono {
					t.Style(style.Font(Mono))
				}
			})
		}
		// What it is doing, or its state.
		ui.Text(AgentNote(ag)).Style(style.FontSize(FSXs), style.TextColor(k.Text2), style.MaxLines(2))
		row(T("Model"), ag.Model, true)
		row(T("Machine"), ag.Device, false)
		row(T("Task from"), by, false)
		row(T("Branch"), MergeText(ag), false)
		row(T("Forked from"), fork, false)
		if ag.TaskDesc != "" {
			ui.Text(ag.TaskDesc).Style(style.FontSize(FSXs), style.TextColor(k.Text2), style.MaxLines(4), style.Padding(6, 0, 0, 0), style.BorderColor(k.Hairline), style.BorderWidth(1, 0, 0, 0))
		}
	})
}

// ── Links ───────────────────────────────────────────────────

// splitLink is a "Split out →" link to a tree split out of an agent.
type splitLink struct{ id, label string }

func splitLinks(w *client.Workspace, id string) []splitLink {
	var out []splitLink
	for _, x := range w.Agents {
		if x.SplitFrom != id {
			continue
		}
		label := T("Split out →") + " " + NodeLabel(NodeOfAgent(w, x))
		here, _ := agentIn(w, id)
		if p := ProjectOf(w, x); p != ProjectOf(w, here) {
			for _, pr := range w.Projects {
				if pr.ID == p {
					label += " · " + pr.Name
				}
			}
		}
		out = append(out, splitLink{x.ID, label})
	}
	return out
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

// flowBadge is a tree's workflow as its row marks it: the kinds' icons,
// the next run, the round ("" where there is none).
type flowBadge struct {
	ID, Title, Kind, Tip string
	Icons                string // joined by spaces
	Next, Round          string
	Paused, Off, Waiting bool
}

func flowOf(w *client.Workspace, taskID string) flowBadge {
	var b flowBadge
	for _, t := range w.Tasks {
		if t.ID == taskID {
			b.Icons = strings.Join(t.Badges, " ")
		}
	}
	f := WorkflowOf(w, taskID)
	if b.Icons == "" || f == nil {
		return b
	}
	b.ID, b.Title, b.Kind = f.ID, f.Title, f.Kind
	b.Paused, b.Off, b.Waiting = f.Paused, f.Disabled, f.Status == client.StatusWaiting
	parts := []string{T(workflowKinds[f.Kind][1]), f.Title}
	if f.Cron != "" {
		parts = append(parts, f.Cron)
	}
	if !f.NextRun.IsZero() {
		parts = append(parts, T("Next run: {0}", f.NextRun.Local().Format("Jan 2 15:04")))
		if !f.Paused {
			b.Next = f.NextRun.Local().Format("15:04")
		}
	}
	b.Tip = strings.Join(parts, "\n")
	if f.Round > 0 {
		b.Round = fmt.Sprint(f.Round)
		if f.Limits != nil && f.Limits.MaxRounds > 0 {
			b.Round = fmt.Sprintf("%d/%d", f.Round, f.Limits.MaxRounds)
		}
	}
	return b
}

// treeFlow are a tree's workflow marks; they open the workflow's menu
// (pause, run now, turn off).
func (a *App) treeFlow(flow *ui.Store[flowBadge]) {
	k := Tok()
	ui.DynamicOn(flow.Get, func(f flowBadge) {
		if f.Icons == "" {
			return
		}
		b := ui.ButtonBase().Style(style.Height(18), style.Padding(0, 5), style.Gap(4), style.Radius(9), style.NoShrink(true), style.Background(k.Well), style.TextColor(k.Text2), style.FontSize(FS2xs), style.FontWeight(400))
		if f.Paused || f.Off {
			b.Style(style.Opacity(.6))
		}
		if f.Waiting {
			b.Style(style.TextColor(k.OrangeFG))
		}
		b.Children(func() {
			for _, key := range strings.Fields(f.Icons) {
				Icon(key, 11)
				switch {
				case key == "schedule" && f.Next != "":
					ui.Text(f.Next).Style(style.SingleLine(true))
				case key == "loop" && f.Round != "":
					ui.Text(f.Round).Style(style.SingleLine(true))
				}
			}
		})
		if f.ID == "" {
			return
		}
		do := func(fn func(ctx context.Context, wf client.WorkspaceAPI) error) func() {
			return func() { a.Do(nodeOp(fn), nil) }
		}
		MenuButton(b.Tooltip(f.Tip).Label(f.Tip), func(m *Menu) {
			m.Head(f.Title).ID("title")
			if f.Kind == "single" || f.Kind == "lead_workers" || f.Kind == "versions" {
				return // it does not go on by itself
			}
			pause := T("Pause")
			if f.Paused {
				pause = T("Resume")
			}
			m.Item(pause).ID("pause").Disabled(f.Off).OnClick(do(func(ctx context.Context, wf client.WorkspaceAPI) error { return wf.Pause(ctx, f.ID, !f.Paused) }))
			m.Item(T("Run now")).ID("run").Disabled(f.Off).OnClick(do(func(ctx context.Context, wf client.WorkspaceAPI) error { return wf.RunNow(ctx, f.ID) }))
			m.Separator()
			turn := do(func(ctx context.Context, wf client.WorkspaceAPI) error { return wf.Disable(ctx, f.ID, !f.Off) })
			if f.Off {
				m.Item(T("Turn on")).ID("off").OnClick(turn)
			} else {
				m.Item(T("Turn off")).ID("off").Danger().OnClick(turn)
			}
		})
	})
}

// ── Fields and text ─────────────────────────────────────────

// Highlight is text with every match of q marked; base styles the whole.
func Highlight[V, Q ui.StringValue](text V, q Q, base style.Attr) ui.Element {
	txt, query := StringOf(text), StringOf(q)
	return ui.Spans(func() []ui.Span { return highlight(txt(), query(), base) })
}

func highlight(text, q string, base style.Attr) []ui.Span {
	lo, ql := strings.ToLower(text), strings.ToLower(q)
	if q == "" || len(lo) != len(text) {
		return []ui.Span{{Text: text, Style: base}}
	}
	mark := style.Of(base, style.Background(tokens.Gold.Alpha(.3)), style.Radius(3))
	var spans []ui.Span
	i := 0
	for range 20 {
		j := strings.Index(lo[i:], ql)
		if j < 0 {
			break
		}
		j += i
		spans = append(spans, ui.Span{Text: text[i:j], Style: base}, ui.Span{Text: text[j : j+len(ql)], Style: mark})
		i = j + len(ql)
	}
	return append(spans, ui.Span{Text: text[i:], Style: base})
}
