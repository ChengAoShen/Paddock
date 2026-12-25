package home

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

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
				_, r := nui.SecretaryOffAction(w)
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

func botExtra(p *nui.Page, _ *client.Workspace, _, _ int) {
	ui.Show(func() bool { return botOn(p.Workspace()) }, func() { // off, the button that turns it on says it (botOff)
		nui.Dot(nui.ToneDot(nui.ToneOK), 7)
		kit.Faint(func() string { return nui.T("Watching {0} projects", len(p.Workspace().Projects)) })
	})
}

func botOn(w *client.Workspace) bool { return w != nil && w.Secretary != nil && w.Secretary.Enabled }

// botOff is the widget while the Bot is off: the button that leads to
// turning it on (nui.SecretaryOffAction, as the sidebar's pinned row says
// it), alone: "Not on" beside it said 没打开 by 打开.
func botOff(p *nui.Page, small bool) {
	label := func() string { l, _ := nui.SecretaryOffAction(p.Workspace()); return l }
	button := func() ui.Element {
		return nui.Btn(label, "", nui.BtnPrimary, nui.BtnXs).OnClick(func() {
			_, route := nui.SecretaryOffAction(p.Workspace())
			p.Go(route)
		})
	}
	if small {
		button().Style(style.Shrink(1), style.MinWidth(0), style.AlignSelf(style.Start))
		return
	}
	// What turning it on means is one plain line over the button, the same
	// on the desktop and a phone; on the desktop both sit in the middle of
	// the empty area.
	col, line := style.Of(style.Align(style.Center)), style.TextAlign(style.Center)
	if p.Phone {
		col, line = style.Align(style.Start), style.Attr{}
	}
	ui.Column().Style(style.Gap(10), style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Justify(style.Center), col).Children(func() {
		ui.Text(nui.T("It watches every team once it is on; it uses quota only then.")).
			Style(style.FontSize(nui.FSSm), style.LineHeight(1.45), style.TextColor(nui.Tok().Text2), style.MaxLines(3), style.MinWidth(0), line)
		button()
	})
}

// botView is the widget while the Bot is on.
type botView struct {
	p       *nui.Page
	st      *state
	session func() string
	detail  func() *client.SessionDetail // its conversation, once read
}

func botWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	small := ww == 1 && hh == 1
	ui.Show(func() bool { return botOn(p.Workspace()) }, func() {
		if small {
			kit.Stat(func() string { return fmt.Sprint(suggestions(p.Workspace())) }, style.Color{}, func() string { return nui.T("suggestions") }, func() string { return nui.T("for you") })
			return
		}
		newBotView(p, hh > 1).draw(hh)
	}, func() { botOff(p, small) })
}

func newBotView(p *nui.Page, talks bool) *botView {
	b := &botView{p: p, st: homeState(p.App)}
	b.session = func() string { s, _ := botRoute(p.Workspace()); return s }
	b.detail = func() *client.SessionDetail { return nil }
	if p.Phone || !talks {
		return b
	}
	// The same cache entry as the conversation page: live.
	d := nui.LoadLatest(p, func() (string, nui.Fetch[*client.SessionDetail]) {
		id := b.session()
		if id == "" {
			return "", nil
		}
		return "session:" + id, func(ctx context.Context, s client.Source) (*client.SessionDetail, error) { return s.Session(ctx, id) }
	})
	b.detail = d.Value
	return b
}

func (b *botView) draw(hh int) {
	p := b.p
	last := func() string {
		if w := p.Workspace(); botOn(w) {
			return w.Secretary.Last
		}
		return ""
	}
	ui.Column().Style(style.Gap(9), style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
		// The goals it drives first (秘书总控), with a way to give one.
		if !p.Phone && hh > 1 {
			kit.GoalsStrip(p, max(hh-1, 1))
		}
		ui.Show(func() bool { return !p.Phone && hh > 1 && b.session() != "" }, b.chat, func() { // the conversation in place: the reply streams in here
			ui.Show(func() bool { return last() == "" }, tellIt, func() { b.lastSaid(last, hh) })
		})
		if p.Phone {
			// A phone's Overview only shows (SPEC §11.2): what it said last;
			// a tap opens its conversation, where the person types.
			return
		}
		if hh >= 4 {
			b.suggestion()
		}
	})
	if botComposer(p.Phone, hh) {
		// The line alone: New is the Overview's own button (0.0.23, E4).
		// While the Bot works, Stop shows.
		working := func() bool {
			d := b.detail()
			return d != nil && (d.Busy || d.Agent.Status == client.StatusRunning)
		}
		b.st.comp.Draw(p, nui.T("Say something, or assign a task…"), working, func() bool { return false }, b.send, func() {
			id := b.session()
			p.App.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "cancel") }, func() { p.App.Reload("session:" + id) })
		})
	}
}

func tellIt() {
	nui.Note(nui.T("Tell it what you want done, such as \"finish the login page by Friday\"."))
}

// lastSaid is what the Bot said last, without its conversation: whole and
// scrolling when long on a computer (0.0.23, C11: read here, not by opening
// its conversation), a few lines on a phone.
func (b *botView) lastSaid(last func() string, hh int) {
	row := func(body func()) {
		ui.Row().Style(style.Gap(8), style.Align(style.Start), style.MinWidth(0)).Children(func() {
			kit.SecretaryAvatar(22)
			body()
		})
	}
	if !b.p.Phone {
		nui.Scroll().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			row(func() { ui.DynamicOn(last, secReply) })
		})
		return
	}
	row(func() {
		// Its words, not its Markdown: no ** or ` in a widget.
		ui.Text(func() string { return plainReply(client.ScrubIDs(client.SecretaryPreview(last()))) }).
			Style(style.FontSize(nui.FSSm), style.LineHeight(1.55), style.TextColor(nui.Tok().Text), style.MaxLines(botLines(true, hh)), style.Shrink(1), style.MinWidth(0))
	})
}

// suggestion is the first of what the Bot proposes.
func (b *botView) suggestion() {
	k := nui.Tok()
	type vm struct{ what, pattern string }
	ui.DynamicOn(func() vm {
		w := b.p.Workspace()
		if w == nil {
			return vm{}
		}
		items := client.ProposalItems(w)
		if len(items) == 0 {
			return vm{}
		}
		pr := items[0].Proposal
		v := vm{what: cmp.Or(pr.Reason(), items[0].Title)}
		if pr.Rule != nil {
			v.pattern = pr.Rule.Pattern
		}
		return v
	}, func(v vm) {
		if v.what == "" {
			return
		}
		kit.Panel(k.AccentSoft).Children(func() {
			ui.Text(nui.T("Suggestion: {0}", v.what)).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.MaxLines(2))
			if v.pattern != "" {
				ui.Text(v.pattern).Style(style.Font(nui.Mono), style.FontSize(nui.FSXs), style.TextColor(k.Text2), style.SingleLine(true))
			}
			nui.Btn(nui.T("See it"), "", nui.BtnDefault, nui.BtnXs).OnClick(func() { b.p.Go("/reports") }) // the confirm card is on the report page
		})
	})
}

// chatRow is a message in the widget; state is what is under its words
// while it is on its way.
type chatRow struct {
	key, text, state string
	mine             bool
}

const chatRows = 12

// rows are the Bot's recent messages (what the person said, what it said),
// then what waits for the turn under way, then what is on its way to the
// Hub: a message shows from the moment it is sent.
func (b *botView) rows() []chatRow {
	d := b.detail()
	var rows []chatRow
	if d != nil {
		for i, it := range d.Items {
			if (it.Kind == "user" || it.Kind == "agent") && strings.TrimSpace(it.Text) != "" {
				rows = append(rows, chatRow{key: cmp.Or(it.ID, fmt.Sprint("i", i)), text: it.Text, mine: it.Kind == "user"})
			}
		}
	}
	rows = rows[max(0, len(rows)-chatRows):]
	add := func(key, text, state string) {
		rows = append(rows, chatRow{key: key, text: cmp.Or(text, nui.T("Attachment")), state: state, mine: true})
	}
	if d != nil {
		for i, q := range d.Queue {
			if q.Origin == "" {
				add(fmt.Sprint("q", i, q.ID), strings.TrimSpace(q.Text), nui.T("Queued"))
			}
		}
	}
	for _, s := range b.st.sent.Get() {
		if said(d, s.in.Text) <= s.before {
			add(fmt.Sprint("s", s.n), s.in.Text, nui.T("Sending…"))
		}
	}
	return rows
}

// chat is the Bot's conversation, scrolling, following the end unless
// scrolled up.
func (b *botView) chat() {
	k, st := nui.Tok(), b.st
	rows := ui.NewMemoFunc(b.rows, slices.Equal)
	// What the conversation shows by now is on its way no more.
	ui.WatchFunc(func() []botSent {
		d := b.detail()
		return slices.DeleteFunc(slices.Clone(st.sent.Get()), func(s botSent) bool { return s.told && said(d, s.in.Text) > s.before })
	}, func(left, _ []botSent) {
		if len(left) != len(st.sent.Peek()) {
			st.sent.Set(left)
		}
	}, nil)
	ui.Show(func() bool { return len(rows.Get()) == 0 }, tellIt, func() {
		ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			list := ui.List(rows, func(r chatRow) string { return r.key }, func(r chatRow, _ ui.ListRow) {
				row := ui.Row().Style(style.Gap(8), style.Align(style.Start), style.MinWidth(0), style.Padding(0, 0, 8, 0))
				if !r.mine {
					row.Children(func() {
						kit.SecretaryAvatar(22)
						secReply(r.text)
					})
					return
				}
				row.Style(style.Justify(style.End)).Children(func() {
					ui.Column().Style(style.Gap(2), style.Align(style.End), style.Shrink(1), style.MinWidth(0)).Children(func() {
						kit.Panel(k.AccentSoft).Style(style.Shrink(1)).Children(func() {
							ui.Text(plainReply(r.text)).Style(style.FontSize(nui.FSSm), style.LineHeight(1.5), style.TextColor(k.Text))
						})
						if r.state != "" {
							nui.Faint(r.state).Style(style.FontSize(nui.FS2xs))
						}
					})
				})
			}).FollowEnd()
			list.Style(style.Grow(1), style.MinHeight(0))
			st.toEnd = list.ScrollToEnd
		})
	})
}

// replyLook draws the Bot's Markdown.
var replyLook = func() *markdown.Options {
	k := nui.Tok()
	o := &markdown.Options{Theme: &markdown.Theme{FontSize: nui.FSSm, CodeFont: nui.Mono, LineHeight: 1.5, Text: k.Text, Muted: k.Text3,
		Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.5}}
	nui.SidewaysCode(o)
	return o
}()

// secReply is what the Bot said, as it is laid out: under each heading
// it wrote (需要你, 待你确认, 已处理) its lines, one a row; any other answer
// is Markdown, drawn as such: a table is a table, not its pipes. No ids.
func secReply(text string) {
	k := nui.Tok()
	text = client.ScrubIDs(text)
	parts, ok := client.SecretaryParts(text)
	ui.Column().Style(style.Gap(6), style.Shrink(1), style.MinWidth(0)).Children(func() {
		if !ok {
			markdown.View(text, replyLook)
			return
		}
		line := style.Of(style.FontSize(nui.FSSm), style.LineHeight(1.5))
		for _, part := range parts {
			if len(part.Lines) == 0 {
				continue
			}
			ui.Column().Style(style.Gap(3), style.MinWidth(0)).Children(func() {
				col := k.Text3
				if part.Kind == client.PartNeeds {
					col = k.Accent
				}
				ui.Text(partName(part.Kind)).Style(style.FontSize(nui.FSXs), style.FontWeight(650), style.TextColor(col), style.SingleLine(true))
				for _, l := range part.Lines {
					ui.Row().Style(style.Gap(6), style.Align(style.Start), style.MinWidth(0)).Children(func() {
						ui.Text("·").Style(line, style.TextColor(k.Text3), style.NoShrink(true))
						ui.Text(mdPlain(l)).Style(line, style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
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
