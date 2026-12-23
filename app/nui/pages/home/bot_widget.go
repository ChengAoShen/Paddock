package home

import (
	"cmp"
	"context"
	"fmt"
	"github.com/egoist/mygo/ui/markdown"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The Secretary Bot's widget (SPEC §2.1): at 1×1 how many suggestions
// wait; two rows high what it said last; three and more the conversation
// so far (what it said, what it proposes); four and more its suggestion
// to act on; a line to it at the bottom from two rows up. On a phone it
// only shows what it said last (three lines at most) and a tap opens its
// conversation.
func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "bot", Name: func() string { return nui.T("Secretary Bot") },
		Icon: nui.WidgetSecretaryIcon, Color: kit.SecretaryColor,
		Route: func(w *client.Workspace) string {
			if !botOn(w) {
				_, r := botOffAction(w)
				return r
			}
			_, r := botRoute(w)
			return r
		},
		Sizes: [][2]int{{1, 1}, {2, 2}, {2, 4}, {4, 4}},
		Extra: botExtra,
		Draw:  botWidget,
	})
}

// suggestions is how many of the Bot's suggestions wait for the person.
func suggestions(w *client.Workspace) int {
	if w == nil || w.Secretary == nil || !w.Secretary.Enabled {
		return 0
	}
	return len(client.ProposalItems(w)) + w.Secretary.Unread
}

func botExtra(c *ui.Context, p *nui.Page, w *client.Workspace, _, _ int) {
	sec := w.Secretary
	if sec == nil || !sec.Enabled {
		return // the button that turns it on says it (botOff)
	}
	nui.Dot(c, nui.ToneDot(c, nui.ToneOK), 7)
	kit.Faint(c, nui.T("Watching {0} projects", len(w.Projects)))
}

func botOn(w *client.Workspace) bool { return w != nil && w.Secretary != nil && w.Secretary.Enabled }

// botOffAction is what turns the Bot on (nui.SecretaryOffAction, as the
// sidebar's pinned row says it).
func botOffAction(w *client.Workspace) (label, route string) { return nui.SecretaryOffAction(w) }

// botOff is the widget while the Bot is off: the button that leads to
// turning it on, alone: "Not on" beside it said 没打开 by 打开.
func botOff(c *ui.Context, p *nui.Page, w *client.Workspace, small bool) {
	label, route := botOffAction(w)
	if small {
		if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnXs).Shrink(1).MinWidth(0).AlignSelf(ui.Start).Clicked() {
			p.Go(route)
		}
		return
	}
	// What turning it on means is one plain line over the button.
	what := nui.T("It watches every team once it is on; it uses quota only then.")
	// Desktop and phone say the same: the line, then the button. On the
	// desktop both sit in the middle of the empty area.
	col := ui.Column(c).Gap(10).Grow(1).MinHeight(0).MinWidth(0).Justify(ui.Center)
	if !p.Phone {
		col = col.AlignItems(ui.Center)
	}
	col.Children(func() {
		t := ui.Text(c, what).FontSize(nui.FSSm).LineHeight(1.45).TextColor(nui.Tok(c).Text2).MaxLines(3).MinWidth(0)
		if !p.Phone {
			t.TextAlign(ui.Center)
		}
		if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnXs).Clicked() {
			p.Go(route)
		}
	})
}

func botWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	sec := w.Secretary
	on := sec != nil && sec.Enabled
	k := nui.Tok(c)
	if ww == 1 && hh == 1 {
		if !on {
			botOff(c, p, w, true)
			return
		}
		kit.Stat(c, fmt.Sprint(suggestions(w)), ui.Color{}, nui.T("suggestions"), nui.T("for you"))
		return
	}
	st := homeState(p.App)
	session, route := botRoute(w)
	var detail *client.SessionDetail
	if !p.Phone && hh > 1 && session != "" {
		// The same cache entry as the conversation page: live.
		d := nui.Load(p.App, "session:"+session, func(ctx context.Context, s client.Source) (*client.SessionDetail, error) {
			return s.Session(ctx, session)
		})
		if d.Ready {
			detail = d.Value
		}
	}
	ui.Column(c).Gap(9).Grow(1).MinHeight(0).MinWidth(0).Clip().Children(func() {
		// The goals it drives first (秘书总控), with a way to give one.
		if on && !p.Phone && hh > 1 {
			kit.GoalsStrip(c, p, w, max(hh-1, 1))
		}
		switch {
		case !on:
			botOff(c, p, w, false)
		case !p.Phone && hh > 1 && session != "":
			// The conversation in place: the reply streams in here.
			chatList(c, p, st, session, detail)
		case sec.Last == "":
			nui.Note(c, nui.T("Tell it what you want done, such as \"finish the login page by Friday\"."))
		case !p.Phone:
			// Its latest reply whole (0.0.23, C11), scrolling when long:
			// read here, not by opening its conversation.
			nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Start).MinWidth(0).Children(func() {
					kit.SecretaryAvatar(c, 22)
					secReply(c, st, sec.Last)
				})
			})
		default:
			ui.Row(c).Gap(8).AlignItems(ui.Start).MinWidth(0).Children(func() {
				kit.SecretaryAvatar(c, 22)
				lines := botLines(p.Phone, hh)
				// Its words, not its Markdown: no ** or ` in a widget.
				said := plainReply(client.ScrubIDs(client.SecretaryPreview(sec.Last)))
				ui.Text(c, said).FontSize(nui.FSSm).LineHeight(1.55).TextColor(k.Text).MaxLines(lines).Shrink(1).MinWidth(0)
			})
		}
		if p.Phone {
			// A phone's Overview only shows (SPEC §11.2): what it said last;
			// a tap opens its conversation, where the person types.
			return
		}
		if hh >= 3 {
			proposalCard(c, p, w, st, session, route)
		}
		if items := client.ProposalItems(w); hh >= 4 && on && len(items) > 0 {
			pr := items[0].Proposal
			kit.Panel(c, k.AccentSoft).Children(func() {
				ui.Text(c, nui.T("Suggestion: {0}", cmp.Or(pr.Reason(), items[0].Title))).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).MaxLines(2)
				if pr.Rule != nil && pr.Rule.Pattern != "" {
					ui.Text(c, pr.Rule.Pattern).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
				}
				if nui.Btn(c, nui.T("See it"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
					p.Go("/reports") // the confirm card is on the report page
				}
			})
		}
	})
	// Off: no line to it and no buttons; the explanation and the
	// button that turns it on are all there is.
	if on && botComposer(p.Phone, hh) {
		composer(c, p, w, st, detail)
	}
}

// chatList is the Bot's recent messages (what the person said, what it
// said), scrolling, following the end unless scrolled up.
func chatList(c *ui.Context, p *nui.Page, st *state, session string, d *client.SessionDetail) {
	k := nui.Tok(c)
	var msgs []client.Item
	if d != nil {
		for _, it := range d.Items {
			if (it.Kind == "user" || it.Kind == "agent") && strings.TrimSpace(it.Text) != "" {
				msgs = append(msgs, it)
			}
		}
	}
	if len(msgs) > 12 {
		msgs = msgs[len(msgs)-12:]
	}
	if len(msgs) == 0 {
		nui.Note(c, nui.T("Tell it what you want done, such as \"finish the login page by Friday\"."))
		return
	}
	st.chat.FollowEnd = true
	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		ui.List(c, &st.chat, len(msgs), func(i int) {
			it := msgs[i]
			row := ui.Row(c).Gap(8).AlignItems(ui.Start).MinWidth(0).Padding(0, 0, 8, 0)
			if it.Kind == "user" {
				row.Justify(ui.End)
			}
			row.Children(func() {
				if it.Kind == "user" {
					kit.Panel(c, k.AccentSoft).Shrink(1).Children(func() {
						ui.Text(c, plainReply(it.Text)).FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text)
					})
					return
				}
				kit.SecretaryAvatar(c, 22)
				secReply(c, st, it.Text)
			})
		})
	})
}

// secReply is what the Bot said, as it is laid out: under each heading
// it wrote (需要你, 待你确认, 已处理) its lines, one a row; any other answer
// line by line. No Markdown marks, no ids.
func secReply(c *ui.Context, st *state, text string) {
	k := nui.Tok(c)
	text = client.ScrubIDs(text)
	parts, ok := client.SecretaryParts(text)
	ui.Column(c).Gap(6).Shrink(1).MinWidth(0).Children(func() {
		if !ok {
			// Any other answer is Markdown, drawn as such: a table is a
			// table, not its pipes.
			if st.mdTok != k {
				st.mdTok = k
				st.md.Theme = &markdown.Theme{FontSize: nui.FSSm, CodeFont: nui.Mono, LineHeight: 1.5, Text: k.Text, Muted: k.Text3,
					Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.5}
				nui.SidewaysCode(&st.md)
			}
			markdown.View(c, text, &st.md)
			return
		}
		for _, part := range parts {
			if len(part.Lines) == 0 {
				continue
			}
			ui.Column(c.Key(part.Kind)).Gap(3).MinWidth(0).Children(func() {
				col := k.Text3
				if part.Kind == client.PartNeeds {
					col = k.Accent
				}
				ui.Text(c, partName(part.Kind)).FontSize(nui.FSXs).FontWeight(650).TextColor(col).SingleLine()
				for i, l := range part.Lines {
					ui.Row(c.Key(fmt.Sprint(i))).Gap(6).AlignItems(ui.Start).MinWidth(0).Children(func() {
						ui.Text(c, "·").FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text3).Shrink(0)
						ui.Text(c, mdPlain(l)).FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text).Grow(1).MinWidth(0)
					})
				}
			})
		}
	})
}

// partName is a heading of the Bot's answer.
func partName(kind string) string {
	switch kind {
	case client.PartHandled:
		return nui.T("Handled")
	case client.PartConfirm:
		return nui.T("For you to confirm")
	}
	return nui.T("Needs you")
}

// mdPlain is a line without Markdown's marks and bullets.
func mdPlain(l string) string {
	l = strings.TrimSpace(strings.NewReplacer("**", "", "__", "", "`", "").Replace(l))
	return strings.TrimSpace(strings.TrimLeft(l, "#>-*• "))
}

// botLines is how many lines of what the Bot said last its widget shows:
// on a phone never more than three (SPEC §11.2).
func botLines(phone bool, hh int) int {
	switch {
	case phone:
		return 3
	case hh == 1:
		return 1
	case hh >= 3:
		return 3 * hh
	}
	return 2
}

// plainReply is a reply as one run of words for a few lines: Markdown's
// marks and list bullets gone, its lines joined ("有两个 Agent 卡住了：
// 前端在等你允许…", not "- **前端**在等…" on a line of its own).
func plainReply(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = mdPlain(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

// botComposer says whether the widget has the line to the Bot: from two
// rows up on a computer, never on a phone (the keyboard would leave no
// room; the Bot's conversation has the line).
func botComposer(phone bool, hh int) bool { return !phone && hh > 1 }
