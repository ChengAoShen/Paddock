package deliverview

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// EventTag is the plan event a deliverable belongs to, as a tag (none when
// none). event is its EventID.
func EventTag(p *nui.Page, event func() string) {
	title := nui.Pick(p, func(w *client.Workspace) string {
		id := event()
		for _, ev := range w.Events {
			if id != "" && ev.ID == id {
				return ev.Title
			}
		}
		return ""
	})
	k := nui.Tok()
	ui.Show(func() bool { return title.Get() != "" }, func() {
		kit.Fill(ui.Text(title), k.AccentSoft, nui.RBtn).
			Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.Padding(1, 5), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(title)
	})
}

func eventMenu(p *nui.Page, w *client.Workspace, d client.Deliverable, m *nui.Menu) {
	if _, ok := p.App.Backend().Source().(client.WorkspaceAPI); !ok || len(w.Events) == 0 {
		return
	}
	m.Submenu(nui.T("Assign to event"), func(m *nui.Menu) {
		for _, ev := range w.Events {
			current := ev.ID == d.EventID
			m.Item(ev.Title).ID("event:" + ev.ID).Checked(current).Disabled(current).OnClick(func() { assignEvent(p, d.ID, ev.ID) })
		}
		if d.EventID != "" {
			m.Separator()
			m.Item(nui.T("Remove from event")).ID("event:remove").OnClick(func() { assignEvent(p, d.ID, "") })
		}
	})
}

func assignEvent(p *nui.Page, deliverableID, eventID string) {
	p.App.Do(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return api.SetDeliverableDeadline(ctx, deliverableID, eventID)
	}, func() {
		if eventID == "" {
			p.App.Toast(nui.T("Removed from event"))
		} else {
			p.App.Toast(nui.T("Assigned to event"))
		}
	})
}
