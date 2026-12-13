package board

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The secretary on the board: no tab of the right panel (that is
// Approvals · Team messages only, SPEC-界面 §3; on a computer the secretary
// lives in the sidebar's pinned row and the overview's widget). Its
// messages on the team bus carry its mark (isSecretary); on a phone, one
// row at the top of the board (PhoneSecretaryRow).

// isSecretary says whether id is the secretary's session (a message from
// it on the team bus).
func isSecretary(w *client.Workspace, id string) bool {
	return w != nil && w.Secretary != nil && id != "" && w.Secretary.Session == id
}

func unreadDot(c *ui.Context) {
	nui.Dot(c, nui.Tok(c).Accent, 7).Label(nui.T("Unread"))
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
	b := kit.CardButton(c.Key("secretary-row")).Row().AlignItems(ui.Center).MinHeight(56).Padding(8, 12).Gap(12).
		Label(nui.T("Secretary Bot"))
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
