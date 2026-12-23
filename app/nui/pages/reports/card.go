package reports

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/markdown"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// outcomePill is a report's outcome as a pill.
func outcomePill(c *ui.Context, r client.Report) {
	switch r.Outcome {
	case client.ReportDone:
		kit.Pill(c, nui.T("Done"), kit.Done)
	case client.ReportFailed:
		kit.Pill(c, nui.T("Failed"), kit.Err)
	case client.ReportReplied:
		// Not Done: the agent only stopped here with this reply.
		kit.Pill(c, nui.T("Replied"), kit.Idle).Tooltip(nui.T("The agent stopped with this reply; it did not say the task is done"))
	default:
		kit.Pill(c, nui.T("Stuck"), kit.Wait)
	}
}

// filesMax is how many changed files a card names; the rest are counted.
const filesMax = 6

// Card is one report: who and which task, the outcome, its lines, the
// files and deliverables, the person's answer, and its buttons.
func Card(c *ui.Context, p *nui.Page, w *client.Workspace, r client.Report) {
	k := nui.Tok(c)
	kit.Card(c).Gap(8).Children(func() {
		// Who, to whom, the outcome and when.
		kit.Row(c).Children(func() {
			kit.Avatar(c, r.Icon, r.Agent, 22)
			if p.App.ReportUnread(r) {
				nui.StateMark(c, nui.MarkUnread, 8)
			}
			ui.Text(c, r.Agent).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(0).MaxWidth(200)
			if r.ByName != "" && r.By != "you" {
				kit.Faint(c, nui.T("to {0}", r.ByName)).Shrink(1)
			}
			ui.Spacer(c)
			outcomePill(c, r)
			kit.Faint(c, nui.Ago(r.Time)).Shrink(0).Tooltip(nui.FullTime(r.Time))
		})
		// Which task.
		if r.Task != "" || r.Project != "" {
			kit.Row(c).Children(func() {
				nui.Icon(c, "task_alt", 13).TextColor(k.Text3).Shrink(0)
				kit.Muted(c, cmp.Or(r.Task, firstLine(r.Assignment))).Grow(1).Tooltip(r.Assignment)
				if r.Outcome != client.ReportReplied {
					kit.Faint(c, r.ID).Shrink(0)
				}
				if r.Project != "" {
					kit.Chip(c, r.Project)
				}
			})
		}
		// The task it was given, when the team's title does not say it.
		if a := firstLine(r.Assignment); a != "" && r.Task != "" && a != r.Task {
			ui.Text(c, a).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(2).Wrap().Tooltip(r.Assignment)
		}
		words(c, p, r)
		// What the work changed and presented.
		if len(r.Files) > 0 {
			ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.Icon(c, "code", 13).TextColor(k.Text3).Shrink(0)
				for i, f := range r.Files {
					if i == filesMax {
						break
					}
					tip := f.Path
					if f.Added+f.Removed > 0 {
						tip += fmt.Sprintf("  +%d −%d", f.Added, f.Removed)
					}
					kit.Chip(c.Key(f.Path), path.Base(f.Path)).Tooltip(tip)
				}
				if more := len(r.Files) - filesMax; more > 0 {
					kit.Faint(c, nui.T("{0} more", more))
				}
			})
		}
		if len(r.Deliverables) > 0 {
			ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				for i, d := range r.Deliverables {
					title := cmp.Or(d.Title, path.Base(d.Path), d.URL)
					b := nui.Btn(c.Key(fmt.Sprint(i)), title, "photo_library", nui.BtnGhost, nui.BtnXs).Tooltip(cmp.Or(d.Path, d.URL))
					if b.Clicked() && d.ID != "" {
						p.Go("/deliverables/" + url.PathEscape(d.ID))
					}
				}
			})
		}
		// What the person did with it.
		if r.State == client.ReportSentBack {
			kit.Row(c).AlignItems(ui.Start).Children(func() {
				nui.Icon(c, "undo", 14).TextColor(k.Text3).Shrink(0)
				ui.Text(c, nui.T("You answered {0}: {1}", nui.AgoText(r.StateAt), r.Comment)).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(3).Wrap().Grow(1).MinWidth(0)
			})
		}
		if !r.Latest && r.State == "" {
			kit.Faint(c, nui.T("An earlier report: {0} reported again since", r.Agent))
		}
		buttons(c, p, w, r)
	})
}

// words are what a report says: its three lines, or all of it as the agent
// wrote it. Opening all of it reads the report: the person need not open
// the conversation.
func words(c *ui.Context, p *nui.Page, r client.Report) {
	k, st := nui.Tok(c), stateOf(p.App)
	lines := r.ShownLines()
	long := strings.TrimSpace(r.Summary) != "" && len(strings.TrimSpace(r.Summary)) > len(strings.Join(lines, "\n"))+2
	if long && st.whole[r.ID] {
		if st.mdTok != k {
			st.mdTok = k
			st.md.Theme = &markdown.Theme{FontSize: nui.FSSm, CodeFont: nui.Mono, LineHeight: 1.5, Text: k.Text, Muted: k.Text3,
				Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.5}
			nui.SidewaysCode(&st.md)
		}
		ui.Column(c).MinWidth(0).Children(func() { markdown.View(c, r.Summary, &st.md) })
	} else {
		ui.Column(c).Gap(3).MinWidth(0).Children(func() {
			for i, l := range lines {
				l = strings.NewReplacer("**", "", "`", "").Replace(l)
				ui.Text(c.Key(fmt.Sprint(i)), l).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text).MaxLines(2).Wrap()
			}
		})
	}
	unread := p.App.ReportUnread(r) && !r.Open() // a stuck one is answered, not noted
	if !long && !unread {
		return
	}
	ui.Row(c).Children(func() {
		label := nui.T("Read it all")
		switch {
		case !long:
			label = nui.T("Got it")
		case st.whole[r.ID]:
			label = nui.T("Show less")
		}
		if nui.Btn(c.Key("whole"), label, "", nui.BtnGhost, nui.BtnXs).Clicked() {
			if long {
				st.whole[r.ID] = !st.whole[r.ID]
			}
			p.App.ReportRead(r)
		}
	})
}

// buttons are a report's: Reply with a comment, Open the conversation.
func buttons(c *ui.Context, p *nui.Page, w *client.Workspace, r client.Report) {
	st := stateOf(p.App)
	busy := st.busy[r.ID]
	may := nui.Can(w, "full")
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
		size := func(b ui.Element) ui.Element {
			if p.Phone {
				b.Height(40).MinWidth(44)
			}
			return b
		}
		if may && r.Latest {
			anchor := size(nui.Btn(c, nui.T("Reply…"), "undo", nui.BtnDefault, nui.BtnSm)).Disabled(busy)
			if anchor.Clicked() {
				st.back, st.text, st.open = r.ID, "", true
			}
			if st.back == r.ID {
				kit.Popover(c, anchor, &st.open, kit.PopoverOpts{Width: 340}, func() { reply(c, p, r) })
			}
		}
		if size(nui.Btn(c, nui.T("Open conversation"), "forum", nui.BtnGhost, nui.BtnSm)).Clicked() {
			nui.OpenAgentID(p.App, r.SessionID, false)
		}
		if busy {
			kit.Faint(c, nui.T("Sending…"))
		}
	})
}

// reply is Reply's popover: the answer, and Send.
func reply(c *ui.Context, p *nui.Page, r client.Report) {
	st := stateOf(p.App)
	ph := nui.T("Your answer, or what to do instead")
	ui.Column(c).Gap(8).MinWidth(0).Children(func() {
		nui.TextAreaBox(c, &st.text, ph).Lines(3, 8).AutoFocus()
		kit.Row(c).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.open = false
			}
			text := strings.TrimSpace(st.text)
			if nui.Btn(c, nui.T("Send"), "arrow.up", nui.BtnPrimary, nui.BtnSm).Disabled(text == "").Clicked() && text != "" {
				st.open = false
				p.App.ReportRead(r)
				if r.Open() {
					act(p, r.ID, func(ctx context.Context, a client.ReportsAPI) error { return a.AnswerReport(ctx, r.ID, text) })
				} else {
					// Its work is over: the answer is the conversation's
					// next message, which the agent goes on from.
					p.App.Do(func(ctx context.Context, s client.Source) error {
						return s.Prompt(ctx, r.SessionID, client.PromptInput{Text: text})
					}, func() { p.App.Toast(nui.T("Sent")) })
				}
			}
		})
	})
}

// act runs an action on a report, then reads the reports again.
func act(p *nui.Page, id string, fn func(ctx context.Context, a client.ReportsAPI) error) {
	st := stateOf(p.App)
	st.busy[id] = true
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		a, ok := s.(client.ReportsAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, a)
	}, func(error) {
		delete(st.busy, id)
		if w := p.Workspace(); w != nil {
			p.App.Reload(key(w))
		}
	})
}

// NeedCard is one thing that needs the person, answered in place: an
// approval or a question in the card that answers it; anything else (an
// agent stopped by an error, a merge conflict, a deadline at risk) in a
// report's look with a way to it.
func NeedCard(c *ui.Context, p *nui.Page, w *client.Workspace, it client.AttentionItem) {
	if it.Kind == client.AttentionApproval && it.ApprovalID != "" {
		for _, ap := range w.Approvals {
			if ap.ID == it.ApprovalID {
				approvals.Item(c, p, w, ap)
				return
			}
		}
	}
	k := nui.Tok(c)
	icon := ""
	for _, a := range w.Agents {
		if a.ID == it.SessionID {
			icon = a.Icon
		}
	}
	kit.Card(c).Gap(8).Children(func() {
		kit.Row(c).Children(func() {
			kit.Avatar(c, icon, it.Agent, 22)
			ui.Text(c, cmp.Or(it.Agent, it.ProjectName, nui.T("Agent"))).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1)
			ui.Spacer(c)
			label, s := nui.T("Stuck"), kit.Wait
			switch {
			case it.Kind == client.AttentionDeadlineRisk:
				label = nui.T("Deadline")
			case it.SubKind == "error":
				label, s = nui.T("Error"), kit.Err
			case it.SubKind == "conflict":
				label, s = nui.T("Merge conflict"), kit.Err
			case it.Kind == client.AttentionApproval:
				label = nui.T("Waiting for you")
			}
			kit.Pill(c, label, s)
			if !it.Created.IsZero() {
				kit.Faint(c, nui.Ago(it.Created)).Shrink(0)
			}
		})
		if it.Title != "" {
			kit.Row(c).Children(func() {
				nui.Icon(c, "task_alt", 13).TextColor(k.Text3).Shrink(0)
				kit.Muted(c, it.Title).Grow(1)
				if it.ProjectName != "" {
					kit.Chip(c, it.ProjectName)
				}
			})
		}
		if it.Detail != "" {
			ui.Text(c, it.Detail).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text).MaxLines(3).Wrap()
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if it.SessionID != "" {
				b := nui.Btn(c, nui.T("Open conversation"), "forum", nui.BtnDefault, nui.BtnSm)
				if p.Phone {
					b.Height(40)
				}
				if b.Clicked() {
					nui.OpenAgentID(p.App, it.SessionID, false)
				}
			}
		})
	})
}

// firstLine is the first line of s with something in it.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}
