package board

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
)

// The secretary's place on the board: the first tab of the right panel
// (Secretary, Approvals, Team messages), never the one selected by
// default. Off, the tab leads to Settings › Secretary; on,
// its tab shows what it last said, the rules it proposes, a line to write
// to it and a button to its conversation. On a phone: one row at the top
// of the board (PhoneSecretaryRow).

// isSecretary says whether id is the secretary's session (a message from
// it on the team bus).
func isSecretary(w *client.Workspace, id string) bool {
	return w != nil && w.Secretary != nil && id != "" && w.Secretary.Session == id
}

// secretaryOn says whether the Hub's secretary is on.
func secretaryOn(w *client.Workspace) bool {
	return w != nil && w.Secretary != nil && w.Secretary.Enabled
}

// secretaryTab is the tab, at the start of the tab row.
func secretaryTab(c *ui.Context, p *nui.Page, w *client.Workspace, cur string, waiting int) {
	k := nui.Tok(c)
	if w == nil || w.Secretary == nil {
		return
	}
	s := w.Secretary
	on := s.Enabled && cur == "secretary"
	// Leave room for both neighboring tabs, including the approvals badge.
	winW, _ := c.Size()
	word := nui.BPOf(winW) == nui.BPW && (pageStateOf(p.App).st.asideW >= 340 || pageStateOf(p.App).st.asideW >= 330 && nui.Lang() == "zh")
	if word {
		// only where the two tabs beside keep their words whole: the row
		// is the panel's width less its padding and the fold button (66),
		// the tabs' gaps, and this tab's own mark, word and count
		ww, _ := c.MeasureText(0, ui.Span{Text: nui.T("Secretary"), Size: nui.FSSm, Weight: 600})
		own := 10 + 18 + 4 + ww
		if s.Enabled && s.Unread > 0 {
			own += 4 + countW(s.Unread, 16)
		}
		word = pageStateOf(p.App).st.asideW-66-2*2-own >= tabsNeed(c, waiting)
	}
	b := ui.ButtonBase(c.Key("secretary")).Shrink(0).Height(26).Padding(0, 5).Gap(4).Radius(nui.RTab).Label(nui.T("Secretary Bot"))
	if !word {
		b.Padding(0, 7).Tooltip(nui.T("Secretary Bot"))
		if !s.Enabled {
			b.Width(30)
		}
	}
	if !s.Enabled {
		b.Tooltip(nui.T("Secretary Bot: set it up"))
	}
	if on {
		b.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		avatar := nui.SecretaryAvatar(c, 18)
		if !s.Enabled {
			avatar.Opacity(.55)
		}
		if word {
			t := ui.Text(c, nui.T("Secretary")).FontSize(nui.FSSm).SingleLine()
			if on {
				t.FontWeight(600).TextColor(k.Text)
			} else {
				t.TextColor(k.Text2)
			}
		}
		if s.Enabled && s.Unread > 0 {
			nui.Badge(c, s.Unread, 16)
		}
	})
	if b.Clicked() {
		if !s.Enabled {
			pageStateOf(p.App).st.drawer = false
			p.Go("/settings?section=secretary")
		} else {
			pageStateOf(p.App).st.tab = "secretary"
		}
	}
}

func unreadDot(c *ui.Context) {
	k := nui.Tok(c)
	ui.Box(c).Size(7, 7).Radius(4).Background(k.Accent).Shrink(0).Label(nui.T("Unread"))
}

// secretarySession resumes the secretary's conversation if needed.
func secretarySession(ctx context.Context, src client.Source) (string, error) {
	ops, ok := src.(client.WorkspaceAPI)
	if !ok {
		return "", client.ErrUnsupported
	}
	sec, err := ops.OpenSecretary(ctx)
	if err != nil {
		return "", err
	}
	if sec == nil || sec.Session == "" {
		return "", client.ErrUnsupported
	}
	return sec.Session, nil
}

func openSecretary(p *nui.Page) {
	var id string
	p.App.Do(func(ctx context.Context, src client.Source) error {
		var err error
		id, err = secretarySession(ctx, src)
		return err
	}, func() {
		p.Go("/session/" + id)
	})
}

// secretaryPanel is the Secretary tab's content.
func secretaryPanel(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	s := w.Secretary
	full := nui.Can(w, "full")
	open := func() {
		pageStateOf(p.App).st.drawer = false
		openSecretary(p)
	}
	// Seen: the person has the tab open on its last reply.
	if s.Unread > 0 && s.LastTime.String() != pageStateOf(p.App).secState.seen {
		pageStateOf(p.App).secState.seen = s.LastTime.String()
		p.App.Do(func(ctx context.Context, src client.Source) error {
			if ops, ok := src.(client.WorkspaceAPI); ok {
				return ops.SecretarySeen(ctx)
			}
			return nil
		}, nil)
	}
	ui.Row(c).Gap(10).Shrink(0).Padding(2, 2, 0, 2).Children(func() {
		nui.SecretaryAvatar(c, 28) // Paddock's mark; the program it runs on is the line under its name
		ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, nui.T("Secretary Bot")).FontSize(13).FontWeight(600).TextColor(k.Text).SingleLine()
			sub := s.AgentName
			if s.Model != "" {
				sub += " · " + s.Model
			}
			ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
		if nui.Btn(c, nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Open the conversation with Secretary Bot")).Clicked() {
			open()
		}
	})
	nui.Scroll(c).Grow(1).MinHeight(0).Margin(0, -6).Padding(2, nui.Gutter(6), 6, 6).Gap(10).Children(func() {
		if s.Last == "" {
			ui.Text(c, nui.T("Ask it what is going on or what needs you")).
				FontSize(nui.FSSm).TextColor(k.Text3)
		} else {
			nui.Frost(c, ui.Column(c).Padding(9, 12).Radius(4, 12, 12, 12).Gap(4)).Children(func() {
				markdown.View(c, s.Last, &pageStateOf(p.App).secState.md)
				nui.Faint(c, nui.Ago(s.LastTime))
			})
		}
		for _, pr := range s.Proposals {
			proposalCard(c, p, pr, full)
		}
	})
	if !full {
		return
	}
	send := func() {
		draft := pageStateOf(p.App).secState.msg
		text := strings.TrimSpace(draft)
		if text == "" || pageStateOf(p.App).secState.sending {
			return
		}
		pageStateOf(p.App).secState.msg, pageStateOf(p.App).secState.sending = "", true
		p.App.Do(func(ctx context.Context, src client.Source) error {
			id, err := secretarySession(ctx, src)
			if err == nil {
				err = src.Prompt(ctx, id, client.PromptInput{Text: text})
			}
			p.App.Update(func() {
				pageStateOf(p.App).secState.sending = false
				if err != nil && pageStateOf(p.App).secState.msg == "" {
					pageStateOf(p.App).secState.msg = draft
				}
			})
			return err
		}, nil)
	}
	if pageStateOf(p.App).secState.sending {
		nui.Faint(c, nui.T("Sending…"))
	}
	ui.Row(c).Height(36).Gap(4).Padding(0, 6, 0, 12).Radius(nui.RTile).Background(k.FieldBG).Border(1, k.FieldBorder).Shrink(0).Children(func() {
		in := ui.TextInput(c, &pageStateOf(p.App).secState.msg).Placeholder(nui.T("Message Secretary Bot")).Label(nui.T("Message Secretary Bot")).
			FontSize(nui.FSSm).Grow(1).MinWidth(0).Background(ui.Transparent).Border(0, ui.Transparent)
		if in.Submitted() {
			send()
		}
		if nui.IconBtn(c, "arrow.up", nui.T("Send"), 15).Disabled(pageStateOf(p.App).secState.sending).Clicked() {
			send()
		}
	})
}

// proposalCard is a rule the secretary proposes: Add the rule, or Dismiss.
func proposalCard(c *ui.Context, p *nui.Page, pr client.RuleProposal, full bool) {
	k := nui.Tok(c)
	what := pr.Pattern
	if what == "" {
		what = pr.Tool
	}
	verb := nui.T("Always allow {0}", what)
	switch {
	case pr.Decision == "reject" && pr.Project != "":
		verb = nui.T("Always deny {0} in this repo?", what)
	case pr.Decision == "reject":
		verb = nui.T("Always deny {0}", what)
	case pr.Project != "":
		verb = nui.T("Always allow {0} in this repo?", what)
	}
	decide := func(accept bool) {
		id := pr.ID
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.WorkspaceAPI)
			if !ok {
				return client.ErrUnsupported
			}
			return ops.DecideProposal(ctx, id, accept)
		}, nil)
	}
	nui.Frost(c, ui.Column(c.Key(pr.ID)).Padding(10, 12).Radius(nui.RCard).Gap(6).BorderColor(k.AccentLine)).Label(verb).Children(func() {
		nui.Faint(c, nui.T("Secretary Bot proposes a rule"))
		ui.Text(c, verb).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
		var where []string
		for _, x := range []string{pr.Tool, pr.Project, pr.Agent} {
			if x != "" && x != what {
				where = append(where, x)
			}
		}
		if len(where) > 0 {
			nui.Faint(c, strings.Join(where, " · "))
		}
		if pr.Reason != "" {
			ui.Text(c, pr.Reason).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		if full {
			ui.Row(c).Gap(8).Children(func() {
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Dismiss"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					decide(false)
				}
				if nui.Btn(c, nui.T("Add the rule"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
					decide(true)
				}
			})
		}
	})
}

// PhoneSecretaryRow is the secretary's row at the top of the phone's
// board: on, its last line and an unread dot, opening its conversation;
// off, "Not set up", opening Settings › Secretary.
func PhoneSecretaryRow(c *ui.Context, p *nui.Page, w *client.Workspace) {
	if w == nil || w.Secretary == nil {
		return
	}
	k := nui.Tok(c)
	s := w.Secretary
	sub := nui.T("Not set up")
	if s.Enabled {
		sub = firstLine(s.Last)
		if sub == "" {
			sub = nui.T("Ask it what is going on")
		}
	}
	b := ui.ButtonBase(c.Key("secretary-row")).MinHeight(56).Padding(8, 12).Gap(12).Radius(nui.RCard).Justify(ui.Start).
		Background(k.FrostBG).Border(1, k.Hairline).Label(nui.T("Secretary Bot"))
	b.Children(func() {
		nui.SecretaryAvatar(c, 28)
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, nui.T("Secretary Bot")).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine()
				if s.Enabled && s.Unread > 0 {
					unreadDot(c)
				}
			})
			ui.Text(c, sub).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
		})
		nui.Icon(c, "chevron.right", 14).TextColor(k.Text3).Shrink(0)
	})
	if b.Clicked() {
		if !s.Enabled {
			p.Go("/settings?section=secretary")
			return
		}
		if s.Session != "" && s.Running() {
			p.Go("/session/" + s.Session)
			return
		}
		openSecretary(p)
	}
}

// firstLine is a reply's first line of words, without Markdown's marks.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.NewReplacer("**", "", "`", "", "#", "").Replace(l))
		if l != "" {
			// A line that only announces a list ("Two agents are blocked:")
			// reads whole without the colon.
			return strings.TrimRight(l, ":：")
		}
	}
	return ""
}
