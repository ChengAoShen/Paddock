package session

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

var noteIcon = map[string]string{"compaction": "collapse", "notice": "bell", "mode": "checkmark.shield", "model": "cpu", "model_refused": "cpu", "title": "rename",
	"account": "person.crop.circle", "outage": "bolt", "task": "terminal", "stopped": "stop", "team_tools": "link", "browser": "globe"}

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
		ui.Row(c).Gap(4).Padding(4, 10).Radius(999).Background(bg).Shrink(1).MinWidth(0).Children(func() {
			if icon != "" {
				nui.Icon(c, icon, 12).TextColor(fg)
			}
			ui.Text(c, text).FontSize(nui.FSXs).TextColor(fg).Shrink(1)
		})
	})
}
