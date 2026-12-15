package session

import (
	"cmp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// rowHeight is a row's height: the desktop's, or a finger's on a phone.
func rowHeight(p *nui.Page, desktop float32) float32 {
	if p.Phone {
		return 44
	}
	return desktop
}

// liveKindIcon is what a sub-agent's live line is: a step it took, a
// message it said, or a thought it had.
var liveKindIcon = map[string]string{"tool": "wrench", "message": "bubble", "thought": "brain"}

// subAgentState is the word and the color of a sub-agent's status.
func subAgentState(k *nui.Tokens, s client.Status) (string, ui.Color) {
	switch s {
	case client.StatusDone, client.StatusIdle, client.StatusStopped, "completed":
		return "Done", k.GreenFG
	case client.StatusError:
		return "Error", k.RedFG
	case client.StatusWaiting:
		return "Waiting", k.OrangeFG
	}
	return "Running", k.AccentInk
}

// subAgent is a sub-agent: one inside this session (Claude Code's Task
// tool, Codex's spawned agents, any agent's spawn tool) is a card that
// shows its latest step or message in one line and opens to its steps,
// each as a tool card, its final message and a way to its own
// conversation (subview.go); one with a session of its own (Paddock's
// delegate) opens that session.
func subAgent(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it *client.Item) {
	k := nui.Tok(c)
	sub := it.Sub
	status := sub.Status
	if sub.SessionID != "" && w != nil {
		// A session of its own says how it is now, not how it began.
		for _, a := range w.Agents {
			if a.ID == sub.SessionID && a.Status != "" {
				status = a.Status
			}
		}
	}
	word, col := subAgentState(k, status)
	state := nui.T(word)
	dur := sub.Duration
	if dur == 0 && status == client.StatusRunning && !it.Time.IsZero() {
		dur = time.Since(it.Time).Seconds()
	}
	if dur > 0 {
		state += " · " + nui.DurationText(dur)
	}
	title := nui.T("Sub-agent")
	if member(w, sub.SessionID) {
		title = nui.T("Member")
	}
	if sub.Name != "" && sub.Name != "Sub-agent" {
		title += " · " + sub.Name
	}
	if sub.Workflow {
		title = nui.T("Workflow") // a Claude Code Workflow run (client/workflow.go)
	}
	if sub.SessionID != "" {
		subSessionCard(c, p, it, title, state, col)
		return
	}
	open := st.open[it.ID]
	// its own conversation (subview.go): not from a side question's copy
	// of the conversation, nor from a sub-agent's (a nested one's is its
	// card's business)
	own := ""
	if !strings.HasPrefix(st.id, "side:") && !strings.HasPrefix(st.id, subColPrefix) && st.colID == "" {
		own = client.SubAgentID(w, st.id, sub)
	}
	openOwn := func() {
		if p.Phone {
			p.Go("/session/" + own)
		} else {
			openBeside(p.App, own)
		}
	}
	card(c).Children(func() {
		h := ui.ButtonBase(c).Height(rowHeight(p, 36)).Padding(0, 12).Gap(8).Justify(ui.Start).MinWidth(0).Expanded(open).Label(title)
		if h.Clicked() {
			if own != "" && !p.Phone && h.ClickModifiers()&ui.Cmd != 0 {
				openOwn() // its conversation, read-only, beside
			} else {
				toggle(st, it.ID) // a quick look, in place
			}
		}
		h.Children(func() {
			nui.Icon(c, "people", 15).TextColor(k.Text3)
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine().Shrink(0)
			ui.Text(c, sub.Task).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Grow(1).Shrink(1)
			if sub.Tools > 0 {
				ui.Text(c, nui.T("{0} tool calls", sub.Tools)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
			}
			ui.Text(c, state).FontSize(nui.FSSm).FontWeight(600).TextColor(col).Shrink(0)
			ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*180, 150e6)).Children(func() { nui.Icon(c, "chevron.down", 14) })
		})
		if !open {
			if line, kind := subLive(sub, status); line != "" {
				ui.Row(c).Padding(0, 12, 10, 12).Gap(6).MinWidth(0).Children(func() {
					nui.Icon(c, iconOr(liveKindIcon, kind, "bubble"), 13).TextColor(k.Text3)
					ui.Text(c, line).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1)
				})
			}
			return
		}
		ui.Column(c).Padding(0, 0, 8, 0).Gap(2).Children(func() {
			if own != "" {
				ui.Row(c).Padding(0, 12, 4, 12).Children(func() {
					b := nui.Btn(c, nui.T("Open its own conversation"), "bubble", nui.BtnDefault, nui.BtnXs)
					if !p.Phone {
						b.Tooltip(nui.T("Everything it did and said, in a column of its own · ⌘-click"))
					}
					if b.Clicked() {
						openOwn()
					}
				})
			}
			for i, s := range sub.Steps {
				if s != nil {
					toolRow(c.Key(i), p, st, it.ID+"\x00"+s.ID, s, 0, rowHeight(p, 32), false)
				}
			}
			label, text := "Latest message", sub.Message
			if sub.Final != "" {
				label, text = "Final message", sub.Final
			} else if status != client.StatusRunning {
				label, text = "Final message", cmp.Or(text, sub.Summary)
			}
			if text == "" {
				return
			}
			ui.Column(c).Padding(6, 12, 4, 12).Gap(4).Children(func() {
				nui.Faint(c, nui.T(label))
				kit.Well(c, ui.Column(c).Padding(8, 10), nui.RBtn).Children(func() { markdown.View(c, text, &st.mdSoft) })
			})
		})
	})
}

// member is whether session id is a member of the team (delegated, with a
// conversation of its own), not one of its program's sub-agents.
func member(w *client.Workspace, id string) bool {
	if w == nil || id == "" {
		return false
	}
	for _, a := range w.Agents {
		if a.ID == id {
			return a.Role != client.RoleSubagent
		}
	}
	return false
}

// subCardOf is the item of det's conversation that is the card of the
// sub-agent id (the sidebar opened it): the card of its tool call (the Hub
// names it "<parent>:<tool call>"), its session's, or else the one of its
// name.
func subCardOf(det *client.SessionDetail, w *client.Workspace, id string) string {
	call := strings.TrimPrefix(id, det.Agent.ID+":")
	name := ""
	if w != nil {
		for _, a := range w.Agents {
			if a.ID == id {
				name = a.Name
			}
		}
	}
	byName := ""
	for _, it := range det.Items {
		if it.Kind != "subagent" || it.Sub == nil {
			continue
		}
		switch {
		case it.Sub.SessionID == id, it.Sub.ToolCall != "" && it.Sub.ToolCall == call:
			return it.ID
		case byName == "" && name != "" && it.Sub.SessionID == "" && it.Sub.Name == name:
			byName = it.ID
		}
	}
	return byName
}

// subLive is the one line a closed card shows: what the sub-agent did or
// said last while it works, how it ended once it has.
func subLive(sub *client.SubAgentRef, status client.Status) (line, kind string) {
	if status != client.StatusRunning {
		if s := firstText(sub.Final, sub.Summary); s != "" {
			return s, "message"
		}
	}
	return sub.Live, sub.LiveKind
}

// mdMarks takes the Markdown marks out of a line shown as plain text.
var mdMarks = strings.NewReplacer("`", "", "**", "", "__", "")

// firstText is the first line of the first of texts that has one.
func firstText(texts ...string) string {
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			l, _, _ := strings.Cut(t, "\n")
			// One plain line: Markdown's marks would show as they are.
			return mdMarks.Replace(l)
		}
	}
	return ""
}

// subSessionCard is a sub-agent that has a session of its own: the card
// does not pretend to hold its steps, it opens the session.
func subSessionCard(c *ui.Context, p *nui.Page, it *client.Item, title, state string, col ui.Color) {
	k := nui.Tok(c)
	sub := it.Sub
	b := nui.Frost(c, ui.ButtonBase(c)).Column().MinHeight(rowHeight(p, 0)).Padding(10, 12).Gap(4).Radius(nui.RTile).AlignItems(ui.Stretch).
		Label(nui.T("Open") + " " + sub.Name)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	if b.Clicked() && !nui.Beside(p.App, b, sub.SessionID) {
		p.Go("/session/" + sub.SessionID)
	}
	b.Children(func() {
		ui.Row(c).Gap(8).MinWidth(0).Children(func() {
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
			ui.Text(c, sub.Task).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Grow(1).Shrink(1)
			ui.Text(c, state).FontSize(nui.FSSm).FontWeight(600).TextColor(col).Shrink(0)
			ui.Text(c, nui.T("Open")).FontSize(nui.FSSm).FontWeight(500).TextColor(k.AccentInk).Shrink(0)
			nui.Icon(c, "chevron.right", 14).TextColor(k.Text3)
		})
		if s := firstText(sub.Summary); s != "" {
			ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2)
		}
	})
}
