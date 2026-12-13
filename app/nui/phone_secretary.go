package nui

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// PhoneSecretaryRow is the Secretary Bot's row pinned at the top of the
// phone's Conversations (SPEC §9, as the computer's tree pins it): on, its last line and an unread dot, opening its conversation;
// off, "Not set up", opening Settings › Secretary.
func PhoneSecretaryRow(c *ui.Context, p *Page, w *client.Workspace) {
	if w == nil || w.Secretary == nil {
		return
	}
	k := Tok(c)
	s := w.Secretary
	sub := T("Not set up")
	if s.Enabled {
		sub = secFirstLine(s.Last)
		if sub == "" {
			sub = T("Ask it what is going on")
		}
	}
	b := ui.ButtonBase(c.Key("secretary-row")).MinHeight(56).Padding(8, 12).Gap(12).Radius(RCard).Justify(ui.Start).
		Background(k.FrostBG).Border(1, k.Hairline).Label(T("Secretary Bot"))
	b.Children(func() {
		SecretaryAvatar(c, 28)
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, T("Secretary Bot")).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine()
				if s.Enabled && s.Unread > 0 {
					secUnreadDot(c)
				}
			})
			ui.Text(c, sub).FontSize(FSSm).TextColor(k.Text2).SingleLine()
		})
		Icon(c, "chevron.right", 14).TextColor(k.Text3).Shrink(0)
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
		phoneOpenSecretary(p)
	}
}

// phoneOpenSecretary starts (or resumes) the Bot's conversation and opens it.
func phoneOpenSecretary(p *Page) {
	var id string
	p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		sec, err := ops.OpenSecretary(ctx)
		if err != nil {
			return err
		}
		if sec == nil || sec.Session == "" {
			return client.ErrUnsupported
		}
		id = sec.Session
		return nil
	}, func() {
		if id != "" {
			p.Go("/session/" + id)
		}
	})
}

// secFirstLine is a reply's first line of words, without Markdown's marks.
func secFirstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.NewReplacer("**", "", "`", "", "#", "").Replace(l))
		if l != "" {
			return strings.TrimRight(l, ":：")
		}
	}
	return ""
}

func secUnreadDot(c *ui.Context) {
	ui.Box(c).Size(7, 7).Radius(4).Background(Tok(c).Accent).Shrink(0).Label(T("Unread"))
}
