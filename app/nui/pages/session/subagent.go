package session

import (
	"cmp"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	s "github.com/egoist/mygo/style"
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

// tall makes a button a finger's on a phone.
func tall(p *nui.Page, b ui.Element) ui.Element {
	if p.Phone {
		b.Style(s.Height(nui.PhoneTap))
	}
	return b
}

// liveKindIcon is what a sub-agent's live line is: a step it took, a
// message it said, or a thought it had.
var liveKindIcon = map[string]string{"tool": "wrench", "message": "bubble", "thought": "brain"}

// subAgentState is the word and the color of a sub-agent's status.
func subAgentState(k *nui.Tokens, s client.Status) (string, style.Color) {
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

// member is whether session id is a member of the team (delegated, with a
// conversation of its own), not one of its program's sub-agents.
func member(w *client.Workspace, id string) bool {
	a, ok := agentOf(w, id)
	return id != "" && ok && a.Role != client.RoleSubagent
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

// subAgent is a sub-agent: one inside this session (Claude Code's Task tool,
// Codex's spawned agents, any agent's spawn tool) is a card that shows its
// latest step or message in one line and opens to its steps, each as a tool
// card, its final message and a way to its own conversation (subview.go);
// one with a session of its own (Paddock's delegate) opens that session.
func (cv *convo) subAgent(it *ui.Memo[*client.Item]) {
	k, p, id := nui.Tok(), cv.p, ui.Untrack(it.Get).ID
	var last *client.SubAgentRef
	sub := func() *client.SubAgentRef {
		if x := it.Get().Sub; x != nil {
			last = x
		}
		return last
	}
	// A session of its own says how it is now, not how it began.
	type live struct {
		status client.Status
		member bool
		own    string // its own conversation's id
	}
	now := nui.Pick(p, func(w *client.Workspace) live {
		x := sub()
		l := live{status: x.Status, member: member(w, x.SessionID)}
		if x.SessionID != "" {
			if a, ok := agentOf(w, x.SessionID); ok && a.Status != "" {
				l.status = a.Status
			}
		} else if cv.kind != kindSide && cv.kind != kindSub {
			// not from a side question's copy of the conversation, nor from a
			// sub-agent's (a nested one's is its card's business)
			l.own = client.SubAgentID(w, cv.id, x)
		}
		return l
	})
	c := ui.Current()
	state := func() string {
		word, _ := subAgentState(k, now.Get().status)
		dur := sub().Duration
		if at := it.Get().Time; dur == 0 && now.Get().status == client.StatusRunning && !at.IsZero() {
			cv.w() // moves on with the workspace
			dur = c.Now().Sub(at).Seconds()
		}
		if dur > 0 {
			return nui.T(word) + " · " + nui.DurationText(dur)
		}
		return nui.T(word)
	}
	color := func() s.Color { _, col := subAgentState(k, now.Get().status); return col }
	title := ui.NewMemo(func() string { return subTitle(sub(), now.Get().member) })
	word := func(text func() string, col func() s.Color) {
		ui.Text(text).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(col), s.NoShrink(true))
	}
	task := func() string { return sub().Task }
	ui.Show(func() bool { return sub().SessionID != "" }, func() { cv.subSessionCard(sub, title, func() { word(state, color) }) }, func() {
		open := cv.opened(id)
		openOwn := func() {
			if p.Phone {
				p.Go("/session/" + now.Peek().own)
			} else {
				openBeside(cv.app, now.Peek().own)
			}
		}
		card().Children(func() {
			ui.ButtonBase().Style(s.Height(rowHeight(p, 36)), s.Padding(0, 12), s.Gap(8), s.Justify(s.Start), s.MinWidth(0)).Expanded(open).Label(title).OnClick(func() {
				if now.Peek().own != "" && !p.Phone && nui.CmdClick() {
					openOwn() // its conversation, read-only, beside
				} else {
					cv.toggle(id) // a quick look, in place
				}
			}).Children(func() {
				nui.Icon("people", 15).Style(s.TextColor(k.Text3))
				ui.Text(title).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
				ui.Text(task).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true), s.Grow(1), s.Shrink(1))
				nui.ShownLine(func() string {
					if n := sub().Tools; n > 0 {
						return nui.T("{0} tool calls", n)
					}
					return ""
				}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.NoShrink(true))
				word(state, color)
				chevron("chevron.down", 14, 180, open)
			})
			ui.Show(open, func() {
				cv.subBody(id, sub, func() bool { return now.Get().status == client.StatusRunning }, func() bool { return now.Get().own != "" }, openOwn)
			}, func() {
				line := ui.NewMemo(func() [2]string { l, kind := subLive(sub(), now.Get().status); return [2]string{l, kind} })
				ui.Show(func() bool { return line.Get()[0] != "" }, func() {
					ui.Row().Style(s.Padding(0, 12, 10, 12), s.Gap(6), s.MinWidth(0), s.Align(s.Center)).Children(func() {
						nui.Icon(func() string { return iconOr(liveKindIcon, line.Get()[1], "bubble") }, 13).Style(s.TextColor(k.Text3))
						ui.Text(func() string { return line.Get()[0] }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true), s.Grow(1), s.Shrink(1))
					})
				})
			})
		})
	})
}

// subTitle names a sub-agent's card.
func subTitle(sub *client.SubAgentRef, member bool) string {
	if sub.Workflow {
		return nui.T("Workflow") // a Claude Code Workflow run (client/workflow.go)
	}
	title := nui.T("Sub-agent")
	if member {
		title = nui.T("Member")
	}
	if sub.Name != "" && sub.Name != "Sub-agent" {
		title += " · " + sub.Name
	}
	return title
}

// subBody is an open card's: a way to the sub-agent's own conversation, its
// steps, and its last message.
func (cv *convo) subBody(key string, sub func() *client.SubAgentRef, running, own func() bool, openOwn func()) {
	k, phone := nui.Tok(), cv.p.Phone
	ui.Column().Style(s.Padding(0, 0, 8, 0), s.Gap(2)).Children(func() {
		ui.Show(own, func() {
			ui.Row().Style(s.Padding(0, 12, 4, 12)).Children(func() {
				b := nui.Btn(nui.T("Open its own conversation"), "bubble", nui.BtnDefault, nui.BtnXs).OnClick(openOwn)
				if !phone {
					b.Tooltip(nui.KeysText(nui.T("Everything it did and said, in a column of its own · ⌘-click")))
				}
			})
		})
		cv.subSteps(func(id string) string { return key + "\x00" + id }, sub)
		label, text := lastMessage(sub, running)
		ui.Show(func() bool { return text() != "" }, func() {
			ui.Column().Style(s.Padding(6, 12, 4, 12), s.Gap(4)).Children(func() {
				nui.Faint(label)
				kit.Well(ui.Column().Style(s.Padding(8, 10)), nui.RBtn).Style(s.TextColor(k.Text2)).Children(func() { markdown.View(text, cv.st.mdSoft) })
			})
		})
	})
}

// subSteps are a sub-agent's calls, each as a tool card's row.
func (cv *convo) subSteps(key func(id string) string, sub func() *client.SubAgentRef) {
	ids := ui.NewMemoFunc(func() []string {
		var l []string
		for _, x := range sub().Steps {
			if x != nil {
				l = append(l, x.ID)
			}
		}
		return l
	}, slices.Equal[[]string])
	ui.For(ids, func(id string) string { return id }, func(id string) {
		last := &client.ToolCall{ID: id}
		step := ui.NewMemoFunc(func() *client.ToolCall {
			for _, x := range sub().Steps {
				if x != nil && x.ID == id {
					last = x
				}
			}
			return last
		}, func(a, b *client.ToolCall) bool { return reflect.DeepEqual(a, b) })
		cv.toolRow(key(id), step.Get, func() float64 { return 0 }, rowHeight(cv.p, 32), false)
	})
}

// lastMessage is what a sub-agent said last, and what it is.
func lastMessage(sub func() *client.SubAgentRef, running func() bool) (label, text func() string) {
	return func() string {
			if sub().Final != "" || !running() {
				return nui.T("Final message")
			}
			return nui.T("Latest message")
		}, func() string {
			x := sub()
			if running() {
				return cmp.Or(x.Final, x.Message)
			}
			return cmp.Or(x.Final, x.Message, x.Summary)
		}
}

// agentOf is agent id of the workspace.
func agentOf(w *client.Workspace, id string) (client.Agent, bool) {
	if w == nil {
		return client.Agent{}, false
	}
	return findAgent(w.Agents, id)
}

// findAgent is the agent of all with id.
func findAgent(all []client.Agent, id string) (client.Agent, bool) {
	for _, a := range all {
		if a.ID == id {
			return a, true
		}
	}
	return client.Agent{}, false
}

// subSessionCard is a sub-agent that has a session of its own: the card does
// not pretend to hold its steps, it opens the session.
func (cv *convo) subSessionCard(sub func() *client.SubAgentRef, title *ui.Memo[string], state func()) {
	k, p := nui.Tok(), cv.p
	nui.Frost(ui.ButtonBase()).Style(s.Direction(s.Vertical), s.MinHeight(rowHeight(p, 0)), s.Padding(10, 12), s.Gap(4), s.Radius(nui.RTile), s.Align(s.Stretch), s.Hover(s.Background(k.Hover))).
		Label(func() string { return nui.T("Open") + " " + sub().Name }).OnClick(func() {
		if id := sub().SessionID; !nui.Beside(cv.app, id) {
			p.Go("/session/" + id)
		}
	}).Children(func() {
		ui.Row().Style(s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
			ui.Text(func() string { return sub().Task }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			state()
			ui.Text(nui.T("Open")).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.AccentInk), s.NoShrink(true))
			nui.Icon("chevron.right", 14).Style(s.TextColor(k.Text3))
		})
		nui.ShownLine(func() string { return firstText(sub().Summary) }, nil, s.FontSize(nui.FSSm), s.TextColor(k.Text2))
	})
}
