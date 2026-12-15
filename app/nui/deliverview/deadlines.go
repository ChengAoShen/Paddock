package deliverview

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func deadlineTag(c *ui.Context, w *client.Workspace, d client.Deliverable) {
	if w == nil || d.EventID == "" {
		return
	}
	k := nui.Tok(c)
	for _, event := range w.Events {
		if event.ID == d.EventID {
			ui.Text(c, event.Title).FontSize(nui.FSXs).TextColor(k.Text2).Background(k.AccentSoft).
				Radius(nui.RBtn).Padding(1, 5).SingleLine().Shrink(1).MinWidth(0).Tooltip(event.Title)
			return
		}
	}
}

func eventMenu(p *nui.Page, w *client.Workspace, d client.Deliverable, m *ui.Menu) {
	if _, ok := p.App.Backend().Source().(client.WorkspaceAPI); !ok || len(w.Events) == 0 {
		return
	}
	label := nui.T("Assign to event")
	nui.MenuLine(m.Submenu(label, func(m *ui.Menu) {
		for _, ev := range w.Events {
			current := ev.ID == d.EventID
			if m.Item(ev.Title).ID("event:" + ev.ID).Checked(current).Disabled(current).Chosen() {
				assignEvent(p, d.ID, ev.ID)
			}
		}
		if d.EventID != "" {
			m.Separator()
			if m.Item(nui.T("Remove from event")).ID("event:remove").Chosen() {
				assignEvent(p, d.ID, "")
			}
		}
	}), "", label, "")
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
