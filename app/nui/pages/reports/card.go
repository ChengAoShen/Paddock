package reports

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

var (
	// body is a card's text.
	body = s.Of(s.FontSize(nui.FSSm), s.LineHeight(1.45), s.TextColor(nui.Tok().Text), s.MinWidth(0))
	// name is who a card is about.
	name = s.Of(s.FontSize(nui.FSSm), s.FontWeight(650), s.TextColor(nui.Tok().Text), s.SingleLine(true))
	// tags is a line of chips or buttons.
	tags = s.Of(s.Wrap(true), s.Gap(6), s.Align(s.Center), s.MinWidth(0))
	// mdOpts draw a report shown whole.
	mdOpts markdown.Options
)

func init() {
	k := nui.Tok()
	mdOpts.Theme = &markdown.Theme{FontSize: nui.FSSm, CodeFont: nui.Mono, LineHeight: 1.5, Text: k.Text, Muted: k.Text3,
		Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.5}
	nui.SidewaysCode(&mdOpts)
}

// outcomePill is a report's outcome as a pill.
func outcomePill(r client.Report) {
	switch r.Outcome {
	case client.ReportDone:
		kit.Pill(nui.T("Done"), kit.Done)
	case client.ReportFailed:
		kit.Pill(nui.T("Failed"), kit.Err)
	case client.ReportReplied:
		// Not Done: the agent only stopped here with this reply.
		kit.Pill(nui.T("Replied"), kit.Idle).Tooltip(nui.T("The agent stopped with this reply; it did not say the task is done"))
	default:
		kit.Pill(nui.T("Stuck"), kit.Wait)
	}
}

// touch makes a button a finger's size on a phone.
func touch(p *nui.Page, b ui.Element) ui.Element {
	if p.Phone {
		b.Style(s.Height(40), s.MinWidth(44))
	}
	return b
}

func small(icon string) {
	nui.Icon(icon, 13).Style(s.TextColor(nui.Tok().Text3), s.NoShrink(true))
}

// unreadMark is the blue dot of a report not read yet.
func unreadMark(p *nui.Page, r client.Report, size float32) {
	ui.Show(func() bool { return p.App.ReportUnread(r) }, func() { nui.StateMark(nui.MarkUnread, size) })
}

// filesMax is how many changed files a card names; the rest are counted.
const filesMax = 6

// card is one report: where it is from, what was asked, its four lines,
// the files and deliverables, the person's answer, its buttons, and the
// whole of it as the agent wrote it.
func card(p *nui.Page, r client.Report) {
	k := nui.Tok()
	b := r.Lines4()
	kit.Card().Style(s.Gap(12), s.Padding(18, 20)).Children(func() {
		// Where: the project and its task; the outcome and when.
		kit.Row().Style(s.Wrap(true)).Children(func() {
			kit.Avatar(r.Icon, r.Agent, 22)
			ui.Text(r.Agent).Style(name, s.NoShrink(true), s.MaxWidth(200))
			where := nui.PickList(p, func(w *client.Workspace) string {
				_, project := projectOf(w, r)
				if r.Task != "" && r.Task != project && r.Task != r.Agent {
					project += " › " + r.Task
				}
				return project
			})
			kit.Muted(where).Style(s.SingleLine(true), s.Shrink(1), s.Grow(1), s.MinWidth(0)).Tooltip(where)
			if r.ByName != "" && r.By != "you" {
				kit.Faint(nui.T("to {0}", r.ByName)).Style(s.NoShrink(true))
			}
			outcomePill(r)
			kit.Faint(p.Ago(r.Time)).Style(s.NoShrink(true)).Tooltip(nui.FullTime(r.Time))
		})
		ui.Text(r.Title()).Style(s.FontSize(nui.FSH2), s.FontWeight(650), s.LineHeight(1.35), s.TextColor(k.Text), s.MaxLines(3), s.MaxWidth(readW), s.MinWidth(0)).Selectable()
		result := b.Result
		if result == r.Title() {
			result = ""
		}
		how := b.How
		if how == "" && len(r.Files) > 0 {
			how = nui.T("Changed {0} files", len(r.Files))
			if len(r.Files) == 1 {
				how = nui.T("Changed 1 file")
			}
		}
		if result+how+b.Next != "" {
			kit.Well(ui.Column(), nui.RTile).Style(s.Padding(12, 14), s.Gap(8), s.MinWidth(0)).Children(func() {
				line(nui.T("Result"), result, k.Text)
				line(nui.T("How it was done"), how, k.Text)
				line(nui.T("For you"), b.Next, k.OrangeFG)
			})
		}
		// What the work changed and presented.
		if len(r.Files) > 0 {
			ui.Row().Style(tags).Children(func() {
				small("code")
				for _, f := range r.Files[:min(len(r.Files), filesMax)] {
					tip := f.Path
					if f.Added+f.Removed > 0 {
						tip += fmt.Sprintf("  +%d −%d", f.Added, f.Removed)
					}
					kit.Chip(path.Base(f.Path)).Tooltip(tip)
				}
				if more := len(r.Files) - filesMax; more > 0 {
					kit.Faint(nui.T("{0} more", more))
				}
			})
		}
		if len(r.Deliverables) > 0 {
			ui.Row().Style(tags).Children(func() {
				for _, d := range r.Deliverables {
					nui.Btn(cmp.Or(d.Title, path.Base(d.Path), d.URL), "photo_library", nui.BtnGhost, nui.BtnXs).Tooltip(cmp.Or(d.Path, d.URL)).OnClick(func() {
						if d.ID != "" {
							p.Go("/deliverables/" + url.PathEscape(d.ID))
						}
					})
				}
			})
		}
		// What the person did with it.
		if r.State == client.ReportSentBack {
			kit.Row().Style(s.Align(s.Start)).Children(func() {
				nui.Icon("undo", 14).Style(s.TextColor(k.Text3), s.NoShrink(true))
				ago := p.AgoText(r.StateAt)
				ui.Text(func() string { return nui.T("You answered {0}: {1}", ago(), r.Comment) }).
					Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.MaxLines(3), s.Grow(1), s.MinWidth(0))
			})
		}
		if !r.Latest && r.State == "" {
			kit.Faint(nui.T("An earlier report: {0} reported again since", r.Agent))
		}
		buttons(p, r)
		// All of it, when it says more than the lines above.
		if all := strings.TrimSpace(cmp.Or(r.Summary, strings.Join(r.Lines, "\n\n"))); all != "" && all != b.Result {
			ui.Box().Style(s.Height(1), s.Background(k.Hairline))
			ui.Column().Style(s.MinWidth(0), s.MaxWidth(readW)).Children(func() { markdown.View(all, &mdOpts) })
		}
	})
}

// line is one of a report's lines after its name; none for "".
func line(label, text string, col s.Color) {
	if text == "" {
		return
	}
	ui.Row().Style(s.Gap(10), s.Align(s.Start), s.MinWidth(0)).Children(func() {
		ui.Text(label).Style(s.FontSize(nui.FSSm), s.LineHeight(1.45), s.TextColor(nui.Tok().Text3), s.Width(56), s.NoShrink(true))
		ui.Text(text).Style(body, s.TextColor(col), s.Grow(1), s.Basis(0), s.MaxWidth(readW)).Selectable()
	})
}

// buttons are a report's: Reply with a comment, Open the conversation.
func buttons(p *nui.Page, r client.Report) {
	st := stateOf(p.App)
	busy := func() bool { return st.busy.has(r.ID) }
	ui.Row().Style(tags, s.Gap(8)).Children(func() {
		ui.Show(func() bool { return r.Latest && nui.Can(p.Workspace(), "full") }, func() {
			open := ui.NewSignal(false)
			b := touch(p, nui.Btn(nui.T("Reply…"), "undo", nui.BtnDefault, nui.BtnSm)).Disabled(busy).OnClick(func() { open.Set(!open.Peek()) })
			kit.Popover(b, open, kit.PopoverOpts{Width: 340}, func(done func()) { reply(p, r, done) })
		})
		touch(p, nui.Btn(nui.T("Open conversation"), "forum", nui.BtnGhost, nui.BtnSm)).OnClick(func() { nui.OpenAgentID(p.App, r.SessionID, false) })
		ui.Show(busy, func() { kit.Faint(nui.T("Sending…")) })
	})
}

// reply is Reply's popover: the answer, and Send.
func reply(p *nui.Page, r client.Report, done func()) {
	answer := ui.NewSignal("")
	text := func() string { return strings.TrimSpace(answer.Get()) }
	ui.Column().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
		nui.TextAreaBox(answer, nui.T("Your answer, or what to do instead")).Lines(3, 8).AutoFocus()
		kit.Row().Children(func() {
			ui.Spacer()
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).OnClick(done)
			nui.Btn(nui.T("Send"), "arrow.up", nui.BtnPrimary, nui.BtnSm).Disabled(func() bool { return text() == "" }).OnClick(func() {
				text := text()
				done()
				p.App.ReportRead(r)
				if r.Open() {
					act(p, r.ID, func(ctx context.Context, a client.ReportsAPI) error { return a.AnswerReport(ctx, r.ID, text) })
					return
				}
				// Its work is over: the answer is the conversation's next
				// message, which the agent goes on from.
				p.App.Do(func(ctx context.Context, src client.Source) error {
					return src.Prompt(ctx, r.SessionID, client.PromptInput{Text: text})
				}, func() { p.App.Toast(nui.T("Sent")) })
			})
		})
	})
}

// act runs an action on a report, then reads the reports again.
func act(p *nui.Page, id string, fn func(ctx context.Context, a client.ReportsAPI) error) {
	busy := stateOf(p.App).busy
	busy.set(id, true)
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		a, ok := src.(client.ReportsAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, a)
	}, func(error) {
		busy.set(id, false)
		if w := p.Workspace(); w != nil {
			kit.ReloadReports(p.App, w)
		}
	})
}

// need is one thing that waits on the person, with the approval that
// answers it (ID "" for none) and its agent's icon.
type need struct {
	client.AttentionItem
	ap   client.Approval
	icon string
}

// needCard is one thing that needs the person, answered in place: an
// approval or a question in the card that answers it; anything else (an
// agent stopped by an error, a merge conflict, a deadline at risk) in a
// report's look with a way to it.
func needCard(p *nui.Page, it need) {
	if it.ap.ID != "" {
		approvals.Item(p, it.ap)
		return
	}
	kit.Card().Style(s.Gap(8)).Children(func() {
		kit.Row().Children(func() {
			kit.Avatar(it.icon, it.Agent, 22)
			ui.Text(cmp.Or(it.Agent, it.ProjectName, nui.T("Agent"))).Style(name, s.Shrink(1))
			ui.Spacer()
			label, state := nui.T("Stuck"), kit.Wait
			switch {
			case it.Kind == client.AttentionDeadlineRisk:
				label = nui.T("Deadline")
			case it.SubKind == "error":
				label, state = nui.T("Error"), kit.Err
			case it.SubKind == "conflict":
				label, state = nui.T("Merge conflict"), kit.Err
			case it.Kind == client.AttentionApproval:
				label = nui.T("Waiting for you")
			}
			kit.Pill(label, state)
			if !it.Created.IsZero() {
				kit.Faint(p.Ago(it.Created)).Style(s.NoShrink(true))
			}
		})
		if it.Title != "" {
			kit.Row().Children(func() {
				small("task_alt")
				kit.Muted(it.Title).Style(s.Grow(1))
				if it.ProjectName != "" {
					kit.Chip(it.ProjectName)
				}
			})
		}
		if it.Detail != "" {
			ui.Text(it.Detail).Style(body, s.MaxLines(3))
		}
		if it.SessionID != "" {
			ui.Row().Style(tags).Children(func() {
				touch(p, nui.Btn(nui.T("Open conversation"), "forum", nui.BtnDefault, nui.BtnSm)).OnClick(func() { nui.OpenAgentID(p.App, it.SessionID, false) })
			})
		}
	})
}
