package session

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
	"strings"
)

// itemRow is an item, then what split off after it and the branches that
// fork there. A message shows its actions while the pointer is on it; a
// right-click opens them as a menu, with splitting from it. On a phone a
// long press selects its text, and Copy is under it.
// mdListIndent is the room of a list's markers, in ems: the library
// measures a number without the tabular figures it draws it with, and at
// its own 1.6 the point of "44." fell to a line of its own.
const mdListIndent = 2.2

func itemRow(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, ss *client.SplitState, it *client.Item, streaming, full, imageDetail bool, cards []client.SecretaryAction) {
	k := nui.Tok(c)
	ui.Column(c).AlignItems(ui.Center).Children(func() {
		col := ui.Column(c).FillWidth().MaxWidth(760).Gap(16)
		msg, split := isMessage(it), full && splittable(it)
		var menu func(m *ui.Menu)
		if msg || split {
			cur := *it
			menu = func(m *ui.Menu) {
				if msg {
					messageItems(m, c, p, st, d, &cur, full)
				}
				if split {
					if msg {
						m.Separator()
					}
					if m.Item(nui.T("Split into lines")).Chosen() {
						openSplit(st, client.SplitSelection{Items: []string{cur.ID}}, "")
					}
					if m.Item(nui.T("Split from here…")).Chosen() {
						openSplit(st, client.SplitSelection{From: cur.ID}, cur.ID)
					}
					if !msg && !cur.Time.IsZero() {
						if m.Item(nui.T("Fork from here")).Tooltip(nui.T("A new conversation from this point")).Chosen() {
							forkFrom(p, d, &cur)
						}
					}
				}
				m.Separator()
				m.EditItems()
			}
			// On a phone a long press selects text, as in most apps: the
			// message has no menu there (its Copy is under it, phoneCopy).
			if !p.Phone {
				col.PopoverMenu(menu, nui.ContextLook(c))
			}
		}
		if p.Phone && msg {
			// Its own selection: Select All in the system's menu takes this
			// message, not the whole conversation.
			col.Selectable()
		}
		// What a search found: the current match in the accent, the others
		// tinted.
		if f := &st.find; f.open && f.hit[it.ID] {
			col.Radius(nui.RTile).Padding(4, 8).Margin(-4, -8)
			if f.at < len(f.ids) && f.ids[f.at] == it.ID {
				col.Background(k.AccentSoft).Border(1, k.Accent)
			} else {
				col.Background(k.Hover)
			}
		}
		menuOpen := st.menuOpen && st.menuItem == it.ID
		shown := menuOpen || col.Hovered() || it.ID == st.latest
		col.Children(func() {
			if msg && !p.Phone {
				// The actions are a row of the message's own, under it, kept
				// whether shown or not: they never lie over its text or the
				// next message's, and showing them moves nothing.
				ui.Column(c).Gap(4).Children(func() {
					itemView(c, p, st, w, it, streaming)
					line := ui.Row(c).Height(barH).Margin(0, -5)
					if it.Kind == "user" {
						line.Justify(ui.End)
					}
					line.Opacity(line.Animate("bar", b2f(shown), 120e6))
					line.Children(func() {
						if shown {
							msgBar(c, p, st, d, it, full, menu)
						}
					})
				})
			} else if msg && p.Phone {
				ui.Column(c).Gap(4).Children(func() {
					itemView(c, p, st, w, it, streaming)
					phoneCopy(c, p, it)
				})
			} else if imageDetail {
				card(c).Children(func() { toolRow(c, p, st, it.ID, it.Tool, it.Duration, 36, true) })
			} else {
				itemView(c, p, st, w, it, streaming)
			}
			for _, card := range cards {
				secretaryActionCard(c.Key(card.ID), p, st, w, card)
			}
			if ss != nil {
				splitInline(c, p, st, ss, it.ID, nil)
			}
			if w != nil {
				branchSwitch(c, p, d, w, it.ID)
			}
		})
	})
}

var toolIcon = map[string]string{"edit": "code", "execute": "terminal", "read": "doc", "fetch": "globe", "search": "search",
	"think": "brain", "delete": "trash", "move": "arrow.right"}

// kindIcon is a deliverable's icon by its kind.
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe"}

// thoughtHead is a thought's folded line: "Thinking", with how long it
// took once that is a second or more (Codex sends its summary at once:
// "Thinking · 0s" said nothing).
func thoughtHead(seconds float64) string {
	if seconds < 1 {
		return nui.T("Thinking")
	}
	return nui.T("Thinking") + " · " + nui.DurationText(seconds)
}

func iconOr(m map[string]string, key, def string) string {
	if v, ok := m[key]; ok {
		return v
	}
	return def
}

// itemView is one item of the conversation, by its kind (session.tsx
// ItemView).
func itemView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it *client.Item, streaming bool) {
	k := nui.Tok(c)
	switch it.Kind {
	case "user":
		if it.Resumed {
			// Paddock's "continue" once the allowance is back: a quiet line
			// in the page's words, the prompt in its tooltip.
			quietLine(c, "clock", nui.T("Allowance is back; carrying on with the work"), it.Text)
			return
		}
		if it.Goal {
			// Sent by the goal, not typed: a quiet line, the prompt in its
			// tooltip.
			text := it.Text
			if obj, _ := client.GoalReply(text); obj != "" {
				text = strings.TrimPrefix(obj, "/goal ") // the objective, not Paddock's note
			}
			quietLine(c, "pin", nui.T("Goal")+" · "+nui.MidTrunc(strings.Join(strings.Fields(text), " "), 80), it.Text)
			return
		}
		if n, ok := client.ReadPaddockNote(it.Text); ok && len(it.Images) == 0 {
			// The marks before 0.0.7 keep their own labels; the five of
			// now are labelled by kind.
			label := nui.T("Paddock told the agent")
			if l, ok := sysLabel[n.Mark]; ok {
				label = nui.T(l)
			}
			if l := noteFrom(n); l != "" {
				label = l // a review sent back, a rule's message: whose
			}
			icon := n.Mark
			var msgs []busMsg
			if n.Messages {
				icon = "team bus"
				msgs = busMessages(n.Body)
				if fromPerson(msgs) {
					// The person's own message to this agent: theirs, as
					// they wrote it, marked as come through the team.
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, nui.T("From you, through the team")).FontSize(nui.FSXs).TextColor(k.Text3)
						own := *it
						var texts []string
						for _, x := range msgs {
							texts = append(texts, x.text)
						}
						own.Text = strings.Join(texts, "\n\n")
						userBubble(c, p, st, &own)
					})
					return
				}
				label = busLabel(msgs)
			}
			fold(c, st, it.ID, true, func() {
				nui.Icon(c, iconOr(sysIcon, icon, "suggest"), 13).TextColor(k.Text2)
				ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
			}, func() {
				if len(msgs) == 0 {
					ui.Text(c, n.Body).FontSize(nui.FSSm).TextColor(k.Text2)
					return
				}
				// Each message under its sender, without what Paddock
				// tells the agent about answering (the reply hints).
				ui.Column(c).Gap(8).Children(func() {
					for i, m := range msgs {
						ui.Column(c.Key(fmt.Sprint(i))).Gap(2).Children(func() {
							ui.Text(c, busLabel([]busMsg{m})).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text2)
							ui.Text(c, m.text).FontSize(nui.FSSm).TextColor(k.Text2).Selectable()
						})
					}
				})
			})
			return
		}
		if brief, task, ok := teamBrief(it.Text); ok {
			// What Paddock put before the task (who the agent is on the
			// team, the tools it has) is folded away: the message is the task.
			ui.Column(c).Gap(6).Children(func() {
				fold(c, st, it.ID+"\x00brief", true, func() {
					nui.Icon(c, "people", 13).TextColor(k.Text2)
					ui.Text(c, nui.T("Paddock's team instructions")).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
				}, func() {
					ui.Text(c, brief).FontSize(nui.FSSm).TextColor(k.Text2)
				})
				if task != "" || len(it.Images) > 0 || len(it.Files) > 0 {
					own := *it
					own.Text = task
					userBubble(c, p, st, &own)
				}
			})
			return
		}
		userBubble(c, p, st, it)
	case "agent":
		// A goal's echo and verdict are Paddock's machinery: the goal's
		// prompt above is its quiet line already (one per round), the
		// verdict is the goal strip's state.
		echo, reply := client.GoalReply(it.Text)
		if echo != "" {
			if strings.TrimSpace(reply) == "" && len(it.Images) == 0 {
				break
			}
			own := *it
			own.Text = reply
			itemView(c, p, st, w, &own, streaming)
			break
		}
		if strings.TrimSpace(reply) == "" && len(it.Images) == 0 {
			break // the verdict alone
		}
		show := func() {
			text := linkLocalImages(reply)
			if streaming {
				markdown.Stream(c, text, &st.md)
			} else {
				markdown.View(c, text, &st.md)
			}
		}
		if len(it.Images) == 0 {
			show()
			break
		}
		// The images the agent shows, under what it says.
		ui.Column(c).Gap(8).Children(func() {
			if it.Text != "" {
				show()
			}
			thumbs(c, p, st, it.ID, imageRefs(nil, it.Images))
		})
	case "thought":
		head := thoughtHead(it.Duration)
		fold(c, st, it.ID, true, func() {
			nui.Icon(c, "brain", 13).TextColor(k.Text2)
			ui.Text(c, head).FontSize(nui.FSSm).TextColor(k.Text2)
		}, func() {
			markdown.View(c, it.Text, &st.mdSoft)
		})
	case "tool":
		if consultTool(it) {
			consultLine(c, st, it) // advisor.go
		} else if it.Tool != nil {
			toolCard(c, p, st, it)
		}
	case "subagent":
		if it.Sub != nil {
			subAgent(c, p, st, w, it)
		}
	case "review":
		if it.Review != nil && it.Review.ID != "" {
			agentReviewCard(c, p, st, it) // review.go: another agent's
		} else if it.Review != nil {
			reviewCard(c, p, st, it)
		}
	case "deliverable":
		deliverable(c, p, st, w, it)
	case "permission":
		if w != nil {
			for _, ap := range w.Approvals {
				if ap.ID == it.Approval {
					approvals.Item(c, p, w, ap)
					return
				}
			}
			// Waiting on the agent that delegated the work: who handles
			// it, and Allow / Deny to step in (not "Answered").
			for _, ap := range w.Routed {
				if ap.ID == it.Approval && !approvals.Leaving(p.App, ap.ID) {
					approvals.HandledItem(c, p, w, ap)
					return
				}
			}
		}
		if it.Approval == "" {
			// Answered, with no call of its own to mark (approvalmarks.go):
			// one faint line, the command cut to its first line.
			quietLine(c, "checkmark.shield", answeredLine(it), it.Text)
			return
		}
		nui.Card(c).Padding(10, 12).BorderColor(k.Orange.Alpha(.55)).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				nui.Icon(c, "checkmark.shield", 14).TextColor(k.Text2)
				ui.Text(c, it.Text).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).Shrink(1)
				ui.Text(c, nui.T("Answered")).FontSize(nui.FSSm).TextColor(k.Text3)
			})
		})
	case "checkpoint":
		quietLine(c, "restore", it.Text+" · "+nui.Clock(it.Time), it.Detail)
	case "error":
		// An agent's protocol error in plain words; its own in the tooltip.
		text, raw := nui.PlainError(it.Text)
		kit.Fill(ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.RedFG).Padding(8, 12), k.RedBG, nui.RTile).
			Border(1, k.Red.Alpha(.4)).Tooltip(raw)
	default:
		if it.Note != nil && advisorNoteKind(it.Note) {
			advisorNote(c, p, st, w, it) // advisor.go
			return
		}
		if it.Note != nil && strings.HasPrefix(it.Note.Kind, "prompt_") {
			originCard(c, it) // items_notes.go: a message from elsewhere, folded
			return
		}
		if it.Note != nil && it.Note.Kind == "compat" {
			compatLine(c, p, st, it) // items_notes.go: with Retry
			return
		}
		if it.Note != nil {
			noteLine(c, it)
			return
		}
		text, raw := nui.PlainError(it.Text)
		notice(c, k.OrangeFG, k.OrangeBG, "", text).Tooltip(raw)
	}
}
