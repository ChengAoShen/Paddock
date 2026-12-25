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

// secretarySeen tells the Hub the person saw what the secretary said, once
// per reply shown.
func (cv *convo) secretarySeen() {
	ps := pageStateOf(cv.app)
	type at struct {
		n      int
		unread bool
	}
	ui.Watch(func() at {
		w := cv.w()
		return at{len(cv.d().Items), w != nil && w.Secretary != nil && w.Secretary.Unread > 0 && w.Secretary.Session == cv.id && cv.p.Route.Active()}
	}, func(v, _ at) {
		if !v.unread || ps.secretarySeenAt[cv.id] == v.n {
			return
		}
		ps.secretarySeenAt[cv.id] = v.n
		cv.app.Do(func(ctx context.Context, src client.Source) error {
			if ops, ok := src.(client.WorkspaceAPI); ok {
				return ops.SecretarySeen(ctx)
			}
			return nil
		}, nil)
	})
}

// secretaryItems are the secretary's ⋯: find, compact, its settings, a fresh
// conversation.
func (cv *convo) secretaryItems(m *nui.Menu) {
	cv.findItem(m)
	cv.compactItem(m)
	m.Separator()
	m.Item(nui.T("Secretary Bot settings")).Icon("gearshape").OnClick(func() { cv.p.Go("/settings?section=secretary") })
	m.Item(nui.T("Reset Secretary Bot's conversation")).Icon("restore").Sub(nui.T("A fresh conversation, notes kept")).OnClick(func() {
		cv.app.Ask(nui.T("Start a fresh conversation with Secretary Bot? Its notes stay."), nui.T("Reset"), func() { ResetSecretary(cv.p) })
	})
}

// secretaryOffView is /session/secretary with the Bot off: not an error,
// what it does once on and what turns it on, as the Overview widget says it
// (not "Not on" over a button 打开).
func secretaryOffView(p *nui.Page) {
	nui.Empty(nui.T("It watches every team once it is on; it uses quota only then."), func() {
		if w := ui.Untrack(p.Workspace); nui.Can(w, "full") {
			label, route := nui.SecretaryOffAction(w)
			nui.Btn(label, "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.Go(route) })
		}
		nui.Btn(nui.T("Secretary Bot settings"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.Go("/settings?section=secretary") })
	})
}
