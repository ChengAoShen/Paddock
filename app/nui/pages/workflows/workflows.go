// Package workflows is workflows.tsx natively: the marks and controls of
// the workflows that keep going (loops, review loops, pipelines,
// schedules, triggers, watches), for the pages that show trees and cards.
// It registers no page; pages import it.
//
// # API
//
//	workflows.Kinds[kind]                       // Icon and English Name of a kind ("single" … "watch")
//	workflows.KeepsGoing(kind) bool             // not a one-off team (single, lead_workers, versions)
//	workflows.TriggerSources, WatchTargets      // the choices, English labels ([]nui.Option)
//	workflows.SourceLabel(v), TargetLabel(v)    // a choice's label, translated
//	workflows.Of(w, taskID) *client.WorkflowInfo // the workflow a tree belongs to, or nil
//	workflows.ShortText(f), MetaText(f), Tooltip(f) string
//
//	workflows.Badge(c, f)                       // .wfbadge: the kind's icon and a short state
//	workflows.Controls(c, app, f, onOpenTask)   // .wfpop's content: what it waits for,
//	                                            // the last runs, Pause / Run now / Turn off
//	workflows.Menu(c, app, f, onOpenTask)       // a Badge that opens Controls in a popover
//	workflows.TreeBadges(c, app, w, task, onOpenTask) // a tree head's glass badges (task.Badges),
//	                                            // opening Controls; nothing when it has none
//	workflows.LimitCard(c, app, ap, onAnswered) // the card of a workflow_limit approval:
//	                                            // used / max, Stop and Continue
//
// onOpenTask (may be nil) opens a run's tree: rows of the runs list are
// clickable only with it. The actions go to the source's
// client.Workflows (Pause, RunNow, Disable) and Answer, then the
// workspace is read again; an error shows in the popover or card.
package workflows

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// KindInfo is a workflow kind's icon and English name (shown through T).
type KindInfo struct{ Icon, Name string }

// Kinds are the kinds by their client.Workflow* names.
var Kinds = map[string]KindInfo{
	client.WorkflowSingle:      {"people", "Single agent"},
	client.WorkflowLeadWorkers: {"people", "Lead + workers"},
	client.WorkflowVersions:    {"arrow.triangle.branch", "Best of versions"},
	client.WorkflowLoop:        {"loop", "Loop until done"},
	client.WorkflowReview:      {"loop", "Implement + review loop"},
	client.WorkflowPipeline:    {"arrow.right", "Pipeline"},
	client.WorkflowSchedule:    {"schedule", "Scheduled"},
	client.WorkflowTrigger:     {"trigger", "Event trigger"},
	client.WorkflowWatch:       {"watch", "Watch"},
}

// KeepsGoing tells a workflow that goes on after its first tree: every
// kind but the one-off teams.
func KeepsGoing(kind string) bool {
	switch kind {
	case client.WorkflowSingle, client.WorkflowLeadWorkers, client.WorkflowVersions:
		return false
	}
	return true
}

// TriggerSources are the events a trigger starts on (labels English).
var TriggerSources = nui.Opts("push", "Push", "pr", "PR opened", "ci_failed", "CI failed", "file_change", "File change", "webhook", "Webhook")

// WatchTargets are what a watch follows (labels English).
var WatchTargets = nui.Opts("pr", "PR", "ci", "CI run", "deploy", "Deploy")

func label(list []nui.Option, v string) string {
	for _, o := range list {
		if o.Value == v {
			return nui.T(o.Label)
		}
	}
	return v
}

// SourceLabel is a trigger source's label, translated.
func SourceLabel(v string) string { return label(TriggerSources, v) }

// TargetLabel is a watch target's label, translated.
func TargetLabel(v string) string { return label(WatchTargets, v) }

func kindOf(f *client.WorkflowInfo) KindInfo {
	if k, ok := Kinds[f.Kind]; ok {
		return k
	}
	return KindInfo{"schedule", f.Kind}
}

// Of finds the workflow a tree (a task) belongs to: its current run or
// one of its past runs; nil when none.
func Of(w *client.Workspace, taskID string) *client.WorkflowInfo {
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

// ShortText is what follows a workflow's icon on its badge: off, paused,
// the next run, the event, the round.
func ShortText(f *client.WorkflowInfo) string {
	if f.Disabled {
		return nui.T("Off")
	}
	if f.Paused {
		return nui.T("Paused")
	}
	switch f.Kind {
	case client.WorkflowSchedule:
		if !f.NextRun.IsZero() {
			return clock(f.NextRun)
		}
	case client.WorkflowTrigger:
		if f.Trigger != nil {
			return SourceLabel(f.Trigger.Source)
		}
	case client.WorkflowWatch:
		if f.Watch != nil {
			return TargetLabel(f.Watch.Target)
		}
	case client.WorkflowLoop, client.WorkflowReview:
		if f.Limits != nil && f.Limits.MaxRounds > 0 {
			return fmt.Sprintf("%d/%d", f.Round, f.Limits.MaxRounds)
		}
		if f.Round > 0 {
			return fmt.Sprint(f.Round)
		}
	}
	return ""
}

var scheme = regexp.MustCompile(`^https?://(www\.)?`)

// MetaText is one line saying what the workflow waits for or where it is.
func MetaText(f *client.WorkflowInfo) string {
	switch f.Kind {
	case client.WorkflowSchedule:
		if !f.NextRun.IsZero() && !f.Disabled {
			return nui.T("Next {0} · in {1}", clock(f.NextRun), nui.Until(f.NextRun))
		}
		return f.Cron
	case client.WorkflowTrigger:
		if f.Trigger == nil {
			return ""
		}
		return joinNonEmpty(" · ", SourceLabel(f.Trigger.Source), f.Trigger.Filter)
	case client.WorkflowWatch:
		if f.Watch == nil {
			return ""
		}
		return TargetLabel(f.Watch.Target) + " · " + scheme.ReplaceAllString(f.Watch.Ref, "")
	case client.WorkflowLoop, client.WorkflowReview:
		r := nui.T("Round {0}", f.Round)
		if f.Limits != nil && f.Limits.MaxRounds > 0 {
			r += fmt.Sprintf(" / %d", f.Limits.MaxRounds)
		}
		cost := ""
		if f.CostUSD > 0 {
			cost = fmt.Sprintf("$%.2f", f.CostUSD)
		}
		return joinNonEmpty(" · ", r, cost)
	}
	return ""
}

// Tooltip is a workflow's hover: its kind, title, state, cron, next run
// and id.
func Tooltip(f *client.WorkflowInfo) string {
	next := ""
	if !f.NextRun.IsZero() {
		next = nui.T("Next run: {0}", nui.FullTime(f.NextRun))
	}
	return joinNonEmpty("\n", nui.T(kindOf(f).Name), f.Title, MetaText(f), f.Cron, next, f.ID)
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

// ── The badge ───────────────────────────────────────────────

// badgeColors are a badge's text and background (.wfbadge, .off, .ask).
func badgeColors(c *ui.Context, off, ask bool) (fg, bg ui.Color) {
	k := nui.Tok(c)
	switch {
	case off:
		return k.Text3, k.Well
	case ask:
		return k.OrangeFG, k.OrangeBG
	}
	return k.AccentInk, k.AccentSoft
}

// Badge marks a tree or card that a workflow started (.wfbadge): the
// kind's icon and a short state (next run, round, event).
func Badge(c *ui.Context, f *client.WorkflowInfo) ui.Element {
	fg, bg := badgeColors(c, f.Paused || f.Disabled, f.Status == client.StatusWaiting)
	icon := kindOf(f).Icon
	if f.Paused {
		icon = "pause"
	}
	s := ShortText(f)
	return ui.Row(c).Height(18).Padding(0, 6).Gap(4).Radius(nui.RTag).Background(bg).TextColor(fg).Shrink(0).
		Tooltip(Tooltip(f)).Children(func() {
		nui.Icon(c, icon, 11)
		if s != "" {
			ui.Text(c, s).FontSize(nui.FS2xs).FontWeight(600).TextColor(fg).SingleLine()
		}
	})
}

// ── The controls ────────────────────────────────────────────

type ctlState struct {
	busy, err string
	copied    bool
}

// act runs a workflow action off the main thread, noting it is busy and
// what went wrong, then reads the workspace again.
func act(app *nui.App, st *ctlState, what string, fn func(ctx context.Context, s client.Source) error) {
	st.busy, st.err = what, ""
	app.Do(func(ctx context.Context, s client.Source) error {
		err := fn(ctx, s)
		app.Update(func() {
			st.busy = ""
			if err != nil {
				st.err = nui.ErrText(err)
			}
		})
		return nil
	}, nil)
}

func flows(s client.Source) (client.Workflows, error) {
	if f, ok := s.(client.Workflows); ok {
		return f, nil
	}
	return nil, client.ErrUnsupported
}

// popBG is the popover's background (.wfpop).
func popBG(k *nui.Tokens) ui.Color {
	if k.Dark {
		return ui.RGBA(40, 40, 44, .97)
	}
	return ui.RGBA(255, 255, 255, .97)
}

// Controls are what a badge opens (.wfpop): what the workflow waits for,
// its webhook, its last five runs, and Pause / Run now / Turn off. It
// builds a column 300 wide, for a popover or a card.
func Controls(c *ui.Context, app *nui.App, f *client.WorkflowInfo, onOpenTask func(taskID string)) ui.Element {
	k := nui.Tok(c)
	col := ui.Column(c.Key("wfctl:" + f.ID)).Width(300).Gap(8)
	st := ui.Local(col, "wfctl", func() ctlState { return ctlState{} })
	kd := kindOf(f)
	id := f.ID
	return col.Children(func() {
		ui.Row(c).Gap(7).Children(func() {
			nui.Icon(c, kd.Icon, 14).TextColor(k.AccentInk)
			ui.Text(c, f.Title).FontSize(nui.FSSm).Bold().TextColor(k.Text).SingleLine().Grow(1).MinWidth(0).Tooltip(Tooltip(f))
			if f.Paused {
				nui.Chip(c, "", nui.T("Paused"))
			}
			if f.Disabled {
				nui.Chip(c, "", nui.T("Off"))
			}
		})
		meta := MetaText(f)
		if meta == "" {
			meta = nui.T(kd.Name)
		}
		nui.Faint(c, meta).SingleLine()
		if f.WebhookURL != "" {
			ui.Row(c).Gap(4).Children(func() {
				ui.Text(c, f.WebhookURL).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).SingleLine().
					Grow(1).MinWidth(0).Padding(4, 6).Radius(nui.RTag).Background(k.Well).Tooltip(f.WebhookURL)
				icon, text := "link", nui.T("Copy")
				if st.copied {
					icon, text = "check", nui.T("Copied")
				}
				if nui.Btn(c, text, icon, nui.BtnGhost, nui.BtnSm).Clicked() {
					c.WriteClipboard(f.WebhookURL)
					st.copied = true
				}
			})
		}
		runs := f.Runs
		if len(runs) > 5 {
			runs = runs[:5]
		}
		if len(runs) > 0 {
			ui.Column(c).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).PaddingTop(4).Children(func() {
				for _, r := range runs {
					runRow(c, r, onOpenTask)
				}
			})
		}
		if st.err != "" {
			nui.ErrorText(c, st.err)
		}
		if KeepsGoing(f.Kind) {
			busy := st.busy != ""
			ui.Row(c).Gap(6).Children(func() {
				pl, pi := nui.T("Pause"), "pause"
				if f.Paused {
					pl, pi = nui.T("Resume"), "play"
				}
				paused := f.Paused
				if nui.Btn(c, pl, pi, nui.BtnDefault, nui.BtnSm).Disabled(busy || f.Disabled).Clicked() {
					act(app, st, "pause", func(ctx context.Context, s client.Source) error {
						wf, err := flows(s)
						if err != nil {
							return err
						}
						return wf.Pause(ctx, id, !paused)
					})
				}
				if nui.Btn(c, nui.T("Run now"), "play", nui.BtnDefault, nui.BtnSm).
					Disabled(busy || f.Disabled || f.Status == client.StatusWaiting).Clicked() {
					act(app, st, "run", func(ctx context.Context, s client.Source) error {
						wf, err := flows(s)
						if err != nil {
							return err
						}
						return wf.RunNow(ctx, id)
					})
				}
				ui.Spacer(c)
				off := f.Disabled
				kind, text := nui.BtnDanger, nui.T("Turn off")
				if off {
					kind, text = nui.BtnGhost, nui.T("Turn on")
				}
				b := nui.Btn(c, text, "", kind, nui.BtnSm).Disabled(busy)
				if !off {
					// .btn.sm.ghost.danger: no frame, red words.
					b.Background(ui.Transparent).Border(0, ui.Transparent)
				}
				if b.Clicked() {
					act(app, st, "disable", func(ctx context.Context, s client.Source) error {
						wf, err := flows(s)
						if err != nil {
							return err
						}
						return wf.Disable(ctx, id, !off)
					})
				}
			})
		}
	})
}

func runRow(c *ui.Context, r client.WorkflowRun, onOpenTask func(string)) {
	k := nui.Tok(c)
	click := r.TaskID != "" && onOpenTask != nil
	cost := ""
	if r.CostUSD > 0 {
		cost = fmt.Sprintf("$%.2f", r.CostUSD)
	}
	ended := ""
	if !r.Ended.IsZero() {
		ended = nui.T("Ended {0}", nui.FullTime(r.Ended))
	}
	tip := joinNonEmpty("\n", r.Summary, nui.T("Started {0}", nui.FullTime(r.Started)), ended, r.Trigger, cost, r.ID)
	row := ui.ButtonBase(c.Key(r.ID)).Gap(8).Padding(4).Radius(6).MinWidth(0).Justify(ui.Start).Tooltip(tip).Label(r.Summary)
	if !click {
		row.Disabled(true)
	} else if row.Hovered() {
		row.Background(k.Hover)
	}
	row.Children(func() {
		nui.StatusDot(c, r.Status, 7)
		nui.Faint(c, nui.Ago(r.Started)).Width(52).Shrink(0).SingleLine()
		text := r.Summary
		switch {
		case r.Skipped:
			text = nui.T("Skipped")
		case text == "":
			text = nui.StatusText(r.Status)
		}
		ui.Text(c, text).FontSize(nui.FSXs).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
	})
	if click && row.Clicked() {
		onOpenTask(r.TaskID)
	}
}

// popover shows Controls under an anchor while *open.
func popover(c *ui.Context, app *nui.App, anchor ui.Element, open *bool, f *client.WorkflowInfo, onOpenTask func(string)) {
	k := nui.Tok(c)
	ui.PopoverBase(c, anchor, open, func(panel ui.Element) {
		panel.Margin(6, 0, 0, 0).Padding(12).Radius(nui.RCard).Background(popBG(k)).Border(1, k.FrostBorder).
			Shadow(0, 10, 34, 0, ui.RGBA(0, 0, 0, .16))
		var open2 func(string)
		if onOpenTask != nil {
			open2 = func(id string) { *open = false; onOpenTask(id) }
		}
		Controls(c, app, f, open2)
	})
}

type menuState struct{ open bool }

// Menu is a badge that opens the workflow's Controls in a popover
// (.wfmenu).
func Menu(c *ui.Context, app *nui.App, f *client.WorkflowInfo, onOpenTask func(taskID string)) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c.Key("wfmenu:" + f.ID)).Radius(nui.RTag).Shrink(0).Label(nui.T(kindOf(f).Name))
	st := ui.Local(b, "wfmenu", func() menuState { return menuState{} })
	if b.Hovered() {
		b.Shadow(0, 0, 0, 1, k.AccentLine)
	}
	b.Children(func() { Badge(c, f) })
	if b.Clicked() {
		st.open = !st.open
	}
	popover(c, app, b, &st.open, f, onOpenTask)
	return b
}

// badgeNames are the Hub's badge keys (Task.Badges) and their names.
var badgeNames = map[string]string{"loop": "Loop", "schedule": "Scheduled", "trigger": "Event trigger", "watch": "Watch"}

// badgeTip is what a tree badge's hover says: the next run and the last
// result.
func badgeTip(key string, f *client.WorkflowInfo) string {
	name := key
	if n, ok := badgeNames[key]; ok {
		name = nui.T(n)
	}
	if f == nil {
		return name
	}
	next, round, last, paused := "", "", "", ""
	if !f.NextRun.IsZero() {
		next = nui.T("Next run: {0}", nui.FullTime(f.NextRun))
	}
	if (f.Kind == client.WorkflowLoop || f.Kind == client.WorkflowReview) && f.Round > 0 {
		round = MetaText(f)
	}
	for _, r := range f.Runs {
		if r.Status != client.StatusRunning {
			last = nui.T("Last: {0}", joinNonEmpty(" · ", nui.StatusText(r.Status), r.Summary))
			break
		}
	}
	if f.Paused {
		paused = nui.T("Paused")
	}
	return joinNonEmpty("\n", name+" · "+f.Title, next, round, last, paused)
}

// TreeBadges marks a tree head with its workflow's badges (the task's
// badge keys: loop, schedule, trigger, watch) as small glass badges; the
// hover tells the next run and the last result, a click opens the
// Controls when the workflow is known. A task without badges builds an
// empty box.
func TreeBadges(c *ui.Context, app *nui.App, w *client.Workspace, task client.Task, onOpenTask func(taskID string)) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c.Key("wftree:" + task.ID)).Gap(3).Radius(nui.RTag).Shrink(0).Label(nui.T("Workflow"))
	if len(task.Badges) == 0 {
		return b.Disabled(true)
	}
	st := ui.Local(b, "wftree", func() menuState { return menuState{} })
	f := Of(w, task.ID)
	if f == nil {
		b.Disabled(true)
	}
	b.Children(func() {
		for _, key := range task.Badges {
			fg := k.Text2
			border := k.GlassBorder
			if f != nil && f.Paused {
				fg = k.Text3
			}
			if f != nil && f.Status == client.StatusWaiting {
				fg, border = k.OrangeFG, k.Orange.Alpha(.4)
			}
			s := ""
			if f != nil {
				switch {
				case key == "schedule" && !f.NextRun.IsZero() && !f.Paused:
					s = clock(f.NextRun)
				case key == "loop" && f.Round > 0:
					s = ShortText(f)
				}
			}
			ui.Row(c.Key(key)).Height(18).Padding(0, 6).Gap(4).Radius(nui.RTag).Background(k.GlassBG).
				Border(1, border).InsetShadow(0, 1, 0, 0, k.GlassHighlight).TextColor(fg).Tooltip(badgeTip(key, f)).Children(func() {
				nui.Icon(c, key, 11)
				if s != "" {
					ui.Text(c, s).FontSize(nui.FS2xs).FontWeight(600).TextColor(fg).SingleLine()
				}
			})
		}
	})
	if f != nil {
		if b.Clicked() {
			st.open = !st.open
		}
		popover(c, app, b, &st.open, f, onOpenTask)
	}
	return b
}

// ── The limit card ──────────────────────────────────────────

// LimitCard is the approval card of a workflow_limit item (.wflimit):
// which limit the run reached, how much is used, and Stop / Continue.
// Only a person's explicit answer counts: batch answers leave these out.
// onAnswered (may be nil) runs after an answer went through.
func LimitCard(c *ui.Context, app *nui.App, ap client.Approval, onAnswered func()) ui.Element {
	k := nui.Tok(c)
	li := ap.Limit
	card := nui.Card(c.Key("wflimit:" + ap.ID)).Padding(12).Gap(8).BorderColor(k.Orange.Alpha(.45))
	st := ui.Local(card, "wflimit", func() ctlState { return ctlState{} })
	unit := func(v float64) string {
		switch li.Limit {
		case "cost":
			return fmt.Sprintf("$%.2f", v)
		case "duration":
			return fmt.Sprint(math.Round(v/60)) + nui.T(" min")
		}
		return fmt.Sprint(math.Round(v))
	}
	tip := ap.ID
	if li != nil {
		tip = joinNonEmpty("\n", li.RunName, li.Run, ap.ID)
	}
	id := ap.ID
	answer := func(d string) {
		act(app, st, d, func(ctx context.Context, s client.Source) error {
			if err := s.Answer(ctx, id, d); err != nil {
				return err
			}
			if onAnswered != nil {
				app.Update(onAnswered)
			}
			return nil
		})
	}
	return card.Tooltip(tip).Children(func() {
		ui.Row(c).Gap(7).Children(func() {
			icon := "loop"
			if li != nil && li.Kind == client.WorkflowWatch {
				icon = "watch"
			}
			nui.Icon(c, icon, 14).TextColor(k.OrangeFG)
			title := ap.Title
			if title == "" && li != nil {
				title = li.Message
			}
			ui.Text(c, title).FontSize(nui.FSSm).Bold().TextColor(k.Text).Grow(1).MinWidth(0)
		})
		if li != nil {
			ui.Row(c).Gap(8).Children(func() {
				who := li.RunName
				if who == "" {
					who = ap.Agent
				}
				nui.Faint(c, who).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, unit(li.Used)+" / "+unit(li.Max)).FontSize(nui.FSXs).TextColor(k.Text).FontFeatures("tnum")
			})
			pct := float32(1)
			if li.Max > 0 {
				pct = float32(min(1, li.Used/li.Max))
			}
			nui.FillBar(c, pct, k.Orange, 4)
		}
		if st.err != "" {
			nui.ErrorText(c, st.err)
		}
		busy := st.busy != ""
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnSm).Disabled(busy).Clicked() {
				answer("stop")
			}
			if nui.Btn(c, nui.T("Continue"), "play", nui.BtnPrimary, nui.BtnSm).Disabled(busy).Clicked() {
				answer("continue")
			}
		})
	})
}

// clock is a time of day as the pages write it (lib.ts clock): "02:30 PM",
// "14:30" in Chinese.
func clock(t time.Time) string {
	if nui.Lang() == "zh" {
		return t.Local().Format("15:04")
	}
	return t.Local().Format("03:04 PM")
}
