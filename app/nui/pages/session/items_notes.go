package session

import (
	"context"
	"regexp"
	"strings"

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
func noteLine(c *ui.Context, it *client.Item) {
	k := nui.Tok(c)
	n := it.Note
	col := k.Text3
	switch n.Severity {
	case "warning":
		col = k.OrangeFG
	case "error":
		col = k.RedFG
	}
	ui.Row(c).Justify(ui.Center).Children(func() {
		row := ui.Row(c).Gap(5).Padding(2, 10).Shrink(1).MinWidth(0)
		if n.Kind == "compaction" && n.Detail != "" {
			row.Tooltip(n.Detail)
		}
		row.Children(func() {
			nui.Icon(c, iconOr(noteIcon, n.Kind, "bell"), 12).TextColor(col)
			ui.Text(c, noteText(n)).FontSize(nui.FSXs).TextColor(col).Shrink(1)
		})
	})
}

// compatLine is "This turn ran in Compatible mode · reason: …" (the pool's
// Claude Code ran the turn as -p) with Retry: the interactive mode is
// tried again and the turn sent again.
func compatLine(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	k := nui.Tok(c)
	ui.Row(c).Justify(ui.Center).Children(func() {
		ui.Row(c).Gap(5).Padding(2, 10).Shrink(1).MinWidth(0).Children(func() {
			nui.Icon(c, "bell", 12).TextColor(k.Text3)
			ui.Text(c, noteText(it.Note)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(1)
			if nui.Btn(c, nui.T("Retry"), "restore", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("Try Save mode again and send this turn again")).Clicked() {
				id := st.id
				p.App.Do(func(ctx context.Context, s client.Source) error {
					r, ok := s.(interface {
						RetryInteractive(ctx context.Context, sessionID string) error
					})
					if !ok {
						return client.ErrUnsupported
					}
					return r.RetryInteractive(ctx, id)
				}, func() { p.App.Reload("session:" + id) })
			}
		})
	})
}

// notice is a short line in a pill, centered (.notice-item).
// quietLine is a line of the record that asks for nothing: a checkpoint,
// a permission answered by itself. Faint, centred, with more in its tip.
func quietLine(c *ui.Context, icon, text, tip string) {
	k := nui.Tok(c)
	ui.Row(c).Justify(ui.Center).Children(func() {
		row := ui.Row(c).Gap(5).Padding(1, 10).Shrink(1).MinWidth(0)
		if tip != "" {
			row.Tooltip(tip)
		}
		row.Children(func() {
			nui.Icon(c, icon, 11).TextColor(k.Text3)
			ui.Text(c, text).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1)
		})
	})
}

func notice(c *ui.Context, fg, bg ui.Color, icon, text string) ui.Element {
	return ui.Row(c).Justify(ui.Center).Children(func() {
		kit.Fill(ui.Row(c).Gap(4).Padding(4, 10), bg, 999).Shrink(1).MinWidth(0).Children(func() {
			if icon != "" {
				nui.Icon(c, icon, 12).TextColor(fg)
			}
			ui.Text(c, text).FontSize(nui.FSXs).TextColor(fg).Shrink(1)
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

// originCard is a message the person did not type (an advisor's answer, a
// review, a teammate's message…): its source and first line, folded; a
// click shows all of it. It never sits in the send queue.
func originCard(c *ui.Context, it *client.Item) {
	k := nui.Tok(c)
	n := it.Note
	src := nui.T(client.PromptSource(strings.TrimPrefix(n.Kind, "prompt_")))
	first, _, more := strings.Cut(strings.TrimSpace(n.Detail), "\n")
	if l, ok := taskEnded(first); ok {
		first, more = l, true // what Paddock told the agent, in a line
	}
	box := kit.Well(c, ui.Column(c).Gap(4).Padding(6, 12), nui.RTile).FillWidth()
	open := ui.Local(box, "open", func() bool { return false })
	box.Children(func() {
		head := ui.ButtonBase(c).Gap(6).Justify(ui.Start).FillWidth().Label(src)
		head.Children(func() {
			nui.Icon(c, "bell", 12).TextColor(k.Text3)
			ui.Text(c, nui.T("From {0}", src)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text2)
			if !*open {
				ui.Text(c, first).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1)
			}
			if more || *open {
				nui.Icon(c, map[bool]string{true: "chevron.up", false: "chevron.down"}[*open], 11).TextColor(k.Text3)
			}
		})
		if head.Clicked() {
			*open = !*open
		}
		if *open {
			ui.Text(c, n.Detail).FontSize(nui.FSSm).TextColor(k.Text2).Selectable()
		}
	})
}
