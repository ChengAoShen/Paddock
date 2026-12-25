package session

import (
	"context"
	"regexp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

var noteIcon = map[string]string{"compaction": "collapse", "notice": "bell", "mode": "checkmark.shield", "model": "cpu", "model_refused": "cpu", "title": "rename",
	"account": "person.crop.circle", "account_switch": "arrow.triangle.2.circlepath", "outage": "bolt", "task": "terminal", "stopped": "stop", "team_tools": "link", "browser": "globe"}

// noteText words a note (client.Note): what happened around the
// conversation, in the page's language. A notice is in the agent's words.
func noteText(n *client.Note) string {
	switch n.Kind {
	case "compaction":
		if n.Running {
			if n.Percent > 0 {
				return nui.T("Compacting at {0}% of the context", n.Percent)
			}
			return nui.T("Compacting context…")
		}
		s := nui.T("Context compacted")
		switch {
		case n.Before > 0 && n.After > 0:
			s += " · " + nui.T("{0} → {1} tokens", nui.TokensText(n.Before), nui.TokensText(n.After))
		case n.Before > 0:
			s += " · " + nui.T("from {0} tokens", nui.TokensText(n.Before))
		}
		return s
	case "mode":
		name := n.Title
		for _, m := range modes {
			if m[0] == name || m[0] == name+"s" { // agentd's "edit" is the page's "edits"
				name = nui.T(m[1])
			}
		}
		return nui.T("Mode: {0}", name)
	case "model":
		return nui.T("Model: {0}", nui.ProgramModelName(n.Title))
	case "model_refused":
		running := nui.ProgramModelName(n.Detail)
		if running == "" {
			running = nui.T("its own default model")
		}
		return nui.T("{0} could not switch to {1} and stays on {2}", n.Agent, n.Title, running)
	case "title":
		return nui.T("Title: {0}", n.Title)
	case "account":
		return accountNote(n)
	case "account_switch":
		return accountSwitchNote(n)
	case "allowance":
		return allowanceNote(n)
	case "outage":
		return outageNote(n)
	case "task": // a background task ended (Detail its status)
		switch n.Detail {
		case client.TaskFailed:
			return nui.T("Background task failed: {0}", n.Title)
		case client.TaskStopped:
			return nui.T("Background task stopped: {0}", n.Title)
		}
		return nui.T("Background task finished: {0}", n.Title)
	}
	s := nui.T(n.Title)
	if n.Detail != "" {
		s += " · " + noticeDetail(n.Detail)
	}
	return s
}

var attemptOf = regexp.MustCompile(`^attempt (\d+)(?: of (\d+))?$`)

var inDelay = regexp.MustCompile(`^in (.+)$`)

// becauseOf is a notice's reason ("reason: Save mode didn't start").
var becauseOf = regexp.MustCompile(`^reason: (.+)$`)

// noticeDetail words a notice's detail in the UI's language: a retry's
// "attempt 2 of 10 · in 4s · overloaded" is told by the agent's driver in
// English, so its parts go through the translation table; anything it does
// not know stays as told.
func noticeDetail(d string) string {
	parts := strings.Split(d, " · ")
	for i, part := range parts {
		switch m := attemptOf.FindStringSubmatch(part); {
		case m != nil && m[2] != "":
			parts[i] = nui.T("attempt {0} of {1}", m[1], m[2])
		case m != nil:
			parts[i] = nui.T("attempt {0}", m[1])
		default:
			if m := inDelay.FindStringSubmatch(part); m != nil {
				parts[i] = nui.T("in {0}", m[1])
			} else if m := becauseOf.FindStringSubmatch(part); m != nil {
				parts[i] = nui.T("reason: {0}", nui.T(m[1]))
			} else {
				parts[i] = nui.T(part)
			}
		}
	}
	return strings.Join(parts, " · ")
}

// noteLine is a note: a quiet line, centered, that is not a pill. Only a
// warning or an error takes a color; a compaction's summary is its tooltip.
func noteLine(it *client.Item) {
	k := nui.Tok()
	n := it.Note
	col := k.Text3
	switch n.Severity {
	case "warning":
		col = k.OrangeFG
	case "error":
		col = k.RedFG
	}
	tip := ""
	if n.Kind == "compaction" {
		tip = n.Detail
	}
	centered(tip, func() {
		nui.Icon(iconOr(noteIcon, n.Kind, "bell"), 12).Style(s.TextColor(col))
		ui.Text(noteText(n)).Style(s.FontSize(nui.FSXs), s.TextColor(col), s.Shrink(1))
	})
}

// quietLine is a line of the record that asks for nothing: a checkpoint, a
// permission answered by itself. Faint, centred, with more in its tip.
func quietLine(icon, text, tip string) {
	k := nui.Tok()
	centered(tip, func() {
		nui.Icon(icon, 11).Style(s.TextColor(k.Text3))
		ui.Text(text).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(1))
	})
}

// notice is a short line in a pill, centered (.notice-item).
func notice(fg, bg s.Color, icon, text string) ui.Element {
	return ui.Row().Style(s.Justify(s.Center)).Children(func() {
		kit.Fill(ui.Row().Style(s.Gap(4), s.Padding(4, 10)), bg, 999).Style(s.Shrink(1), s.MinWidth(0)).Children(func() {
			if icon != "" {
				nui.Icon(icon, 12).Style(s.TextColor(fg))
			}
			ui.Text(text).Style(s.FontSize(nui.FSXs), s.TextColor(fg), s.Shrink(1))
		})
	})
}

// taskEndedRe is the line Paddock tells an agent one of its background
// tasks ended with (agentd wakeAfterTaskLocked).
var taskEndedRe = regexp.MustCompile(`^\[Paddock\] Your background task "(.*)" has ended \((\w+)\)\.$`)

// taskEnded says that line in the person's words: "Background task
// "Sidebar CSS" finished".
func taskEnded(line string) (string, bool) {
	m := taskEndedRe.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	switch m[2] {
	case "done":
		return nui.T("Background task \"{0}\" finished", m[1]), true
	case "failed":
		return nui.T("Background task \"{0}\" failed", m[1]), true
	}
	return nui.T("Background task \"{0}\" stopped", m[1]), true
}

// centered is a quiet line in the middle of the column, tip its tooltip.
func centered(tip string, body func()) {
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(5), s.Padding(2, 10), s.Shrink(1), s.MinWidth(0)).Tooltip(tip).Children(body)
	})
}

// compatLine is "This turn ran in Compatible mode · reason: …" (the pool's
// Claude Code ran the turn as -p) with Retry: the interactive mode is tried
// again and the turn sent again.
func (cv *convo) compatLine(it *client.Item) {
	k := nui.Tok()
	centered("", func() {
		nui.Icon("bell", 12).Style(s.TextColor(k.Text3))
		ui.Text(noteText(it.Note)).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Shrink(1))
		nui.Btn(nui.T("Retry"), "restore", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("Try Save mode again and send this turn again")).OnClick(func() {
			cv.do(func(ctx context.Context, src client.Source) error {
				r, ok := src.(interface {
					RetryInteractive(ctx context.Context, sessionID string) error
				})
				if !ok {
					return client.ErrUnsupported
				}
				return r.RetryInteractive(ctx, cv.id)
			})
		})
	})
}

// originCard is a message the person did not type (an advisor's answer, a
// review, a teammate's message…): its source and first line, folded; a
// click shows all of it. It never sits in the send queue.
func (cv *convo) originCard(it *client.Item) {
	k := nui.Tok()
	n := it.Note
	src := nui.T(client.PromptSource(strings.TrimPrefix(n.Kind, "prompt_")))
	first, _, more := strings.Cut(strings.TrimSpace(n.Detail), "\n")
	if l, ok := taskEnded(first); ok {
		first, more = l, true // what Paddock told the agent, in a line
	}
	open := cv.opened(it.ID)
	kit.Well(ui.Column().Style(s.Gap(4), s.Padding(6, 12)), nui.RTile).Style(s.Width(s.Fill)).Children(func() {
		ui.ButtonBase().Style(s.Gap(6), s.Justify(s.Start), s.Width(s.Fill)).Label(src).Expanded(open).OnClick(func() { cv.toggle(it.ID) }).Children(func() {
			nui.Icon("bell", 12).Style(s.TextColor(k.Text3))
			ui.Text(nui.T("From {0}", src)).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(k.Text2), s.NoShrink(true))
			ui.Show(func() bool { return !open() }, func() {
				ui.Text(first).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(1))
			})
			if more {
				chevron("chevron.down", 11, 180, open)
			}
		})
		ui.Show(open, func() { ui.Text(n.Detail).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2)) })
	})
}
