package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The secretary's conversation is this page too (client.RoleSecretary),
// without what has no sense for it: no worktree, changes, split, fork,
// hand-off, merge, agent to add or terminal; its menu has what it has.

func isSecretary(a client.Agent) bool { return a.Role == client.RoleSecretary }

// secretaryOff is the Bot's own address (/session/secretary, or its id)
// while it is off: there is no session to show.
func secretaryOff(w *client.Workspace, id string) bool {
	if w == nil || w.Secretary == nil || w.Secretary.Enabled {
		return false
	}
	return id == "secretary" || (id != "" && id == w.Secretary.Session)
}

// secretarySeen tells the Hub the person saw what the secretary said,
// once per reply shown.

func secretarySeen(p *nui.Page, w *client.Workspace, d *client.SessionDetail) {
	if w == nil || w.Secretary == nil || w.Secretary.Unread == 0 || w.Secretary.Session != d.Agent.ID {
		return
	}
	n := len(d.Items)
	if pageStateOf(p.App).secretarySeenAt[d.Agent.ID] == n {
		return
	}
	pageStateOf(p.App).secretarySeenAt[d.Agent.ID] = n
	p.App.Do(func(ctx context.Context, s client.Source) error {
		if ops, ok := s.(client.WorkspaceAPI); ok {
			return ops.SecretarySeen(ctx)
		}
		return nil
	}, nil)
}

// secretaryMenu is the secretary's ⋯: find, compact, its settings, a
// fresh conversation.
func secretaryMenu(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	b := nui.IconBtn(c, "more", nui.T("More"), 18)
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(nui.T("Find in conversation")).Chosen() {
			openFind(st)
		}
		ok, why := canCompact(d)
		if m.Item(nui.T("Compact now")).Subtitle(nui.T("Summarize to free up context")).Disabled(!ok).Tooltip(why).Chosen() && ok {
			compactNow(p, d)
		}
		m.Separator()
		if m.Item(nui.T("Secretary Bot settings")).Chosen() {
			p.Go("/settings?section=secretary")
		}
		if m.Item(nui.T("Reset Secretary Bot's conversation")).Subtitle(nui.T("A fresh conversation, notes kept")).Chosen() {
			ask(st, nui.T("Start a fresh conversation with Secretary Bot? Its notes stay."), nui.T("Reset"), func() {
				ResetSecretary(p)
			})
		}
		closeColumnItem(m, p, st)
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
}

// ResetSecretary starts the secretary's conversation afresh and opens it.
func ResetSecretary(p *nui.Page) {
	var id string
	p.App.Do(func(ctx context.Context, s client.Source) error {
		ops, ok := s.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		sec, err := ops.ResetSecretary(ctx)
		if sec != nil {
			id = sec.Session
		}
		return err
	}, func() {
		if id != "" {
			p.App.Reload("session:" + id)
			p.Replace("/session/" + id)
		}
	})
}
