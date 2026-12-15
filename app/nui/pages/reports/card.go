package reports

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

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
	default:
		kit.Pill(c, nui.T("Stuck"), kit.Wait)
	}
}

// filesMax is how many changed files a card names; the rest are counted.
const filesMax = 6

// Card is one report: who and which task, the outcome, its lines, the
// files and deliverables, what the person did with it, and its buttons.
func Card(c *ui.Context, p *nui.Page, w *client.Workspace, r client.Report) {
	k := nui.Tok(c)
	kit.Card(c).Gap(8).Children(func() {
		// Who, to whom, the outcome and when.
		kit.Row(c).Children(func() {
			kit.Avatar(c, r.Icon, r.Agent, 22)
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
				kit.Faint(c, r.ID).Shrink(0)
				if r.Project != "" {
					kit.Chip(c, r.Project)
				}
			})
		}
		// The task it was given, when the team's title does not say it.
		if a := firstLine(r.Assignment); a != "" && r.Task != "" && a != r.Task {
			ui.Text(c, a).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(2).Wrap().Tooltip(r.Assignment)
		}
		// Its three lines.
		ui.Column(c).Gap(3).MinWidth(0).Children(func() {
			for i, l := range r.ShownLines() {
				ui.Text(c.Key(fmt.Sprint(i)), l).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text).MaxLines(2).Wrap()
			}
		})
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
		switch r.State {
		case client.ReportAccepted:
			kit.Row(c).Children(func() {
				nui.Icon(c, "check", 14).TextColor(nui.ToneFG(c, nui.ToneOK)).Shrink(0)
				kit.Muted(c, nui.T("Accepted {0}", nui.AgoText(r.StateAt)))
			})
		case client.ReportSentBack:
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

// buttons are a report's: Accept a done one, Send back (a done one) or
// Reply (a blocked or failed one) with a comment, Open the conversation.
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
		if may && r.Acceptable() {
			if size(nui.Btn(c, nui.T("Accept"), "check", nui.BtnPrimary, nui.BtnSm)).Disabled(busy).Clicked() {
				act(p, r.ID, func(ctx context.Context, a client.ReportsAPI) error { return a.AcceptReport(ctx, r.ID) })
			}
		}
		if may && r.Open() {
			label := nui.T("Send back…")
			if r.Outcome != client.ReportDone {
				label = nui.T("Reply…")
			}
			anchor := size(nui.Btn(c, label, "undo", nui.BtnDefault, nui.BtnSm)).Disabled(busy)
			if anchor.Clicked() {
				st.back, st.text, st.open = r.ID, "", true
			}
			if st.back == r.ID {
				kit.Popover(c, anchor, &st.open, kit.PopoverOpts{Width: 340}, func() { sendBack(c, p, r) })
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

// sendBack is Send back's popover: what to change, and Send.
func sendBack(c *ui.Context, p *nui.Page, r client.Report) {
	st := stateOf(p.App)
	ph := nui.T("What should change?")
	if r.Outcome != client.ReportDone {
		ph = nui.T("Your answer, or what to do instead")
	}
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
				act(p, r.ID, func(ctx context.Context, a client.ReportsAPI) error { return a.SendBackReport(ctx, r.ID, text) })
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
				ui.Column(c).Gap(4).MinWidth(0).Children(func() {
					triageNote(c, w, it)
					approvals.Item(c, p, w, ap)
				})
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
		triageNote(c, w, it)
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

func acceptFromWidget(p *nui.Page, r client.Report) {
	act(p, r.ID, func(ctx context.Context, a client.ReportsAPI) error { return a.AcceptReport(ctx, r.ID) })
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

// triageNote is the Secretary Bot's mark on an item: how soon, and why.
func triageNote(c *ui.Context, w *client.Workspace, it client.AttentionItem) {
	m, ok := w.Secretary.MarkOf(it.ID)
	if !ok || m.Level == "" {
		return
	}
	level := map[string]string{"now": nui.T("Now"), "today": nui.T("Today"), "later": nui.T("Later")}[m.Level]
	kit.Row(c).Children(func() {
		kit.SecretaryAvatar(c, 16)
		kit.Muted(c, strings.TrimSuffix(nui.T("Secretary Bot: {0} · {1}", level, m.Note), " · ")).Grow(1)
	})
}

// snoozedRow is an item the Secretary Bot folded away for now: one line,
// and a way to bring it back.
func snoozedRow(c *ui.Context, p *nui.Page, w *client.Workspace, it client.AttentionItem) {
	m, _ := w.Secretary.MarkOf(it.ID)
	kit.Row(c).Padding(2, 4).Children(func() {
		kit.SecretaryAvatar(c, 16)
		kit.Muted(c, nui.T("Snoozed until {0}: {1}", nui.Clock(m.Snoozed), cmp.Or(it.Agent, it.Title)+" · "+cmp.Or(m.Reason, it.Detail))).Grow(1)
		if nui.Can(w, "full") && nui.Btn(c, nui.T("Bring back"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
			p.App.Do(func(ctx context.Context, s client.Source) error {
				a, ok := s.(client.WorkspaceAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return a.Unsnooze(ctx, it.ID)
			}, nil)
		}
	})
}
