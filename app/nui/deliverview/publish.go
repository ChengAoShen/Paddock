package deliverview

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type publishDialogState struct {
	open, busy        bool
	id, ttl, passcode string
	created           *client.Publication
	links             []client.Publication
}

func openPublish(p *nui.Page, id string) {
	dialog := &publishDialogState{open: true, id: id, ttl: "604800"}
	pageStateOf(p.App).sharing = dialog
	dialog.run(p, "", nil)
}

func (d *publishDialogState) run(p *nui.Page, revokeID string, action func(context.Context, client.SessionAPI) (*client.Publication, error)) {
	d.busy = true
	var created *client.Publication
	var links []client.Publication
	var revoked bool
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		if action != nil {
			var err error
			created, err = action(ctx, api)
			if err != nil {
				return err
			}
		}
		if revokeID != "" {
			if err := api.Unpublish(ctx, revokeID); err != nil {
				return err
			}
			revoked = true
		}
		var err error
		links, err = api.Publications(ctx)
		return err
	}, func(err error) {
		d.busy = false
		if revoked {
			if d.created != nil && d.created.ID == revokeID {
				d.created = nil
			}
			for i, link := range d.links {
				if link.ID == revokeID {
					d.links = append(d.links[:i], d.links[i+1:]...)
					break
				}
			}
		}
		if created != nil {
			d.created = created
		}
		if err == nil {
			d.links = nil
			for _, link := range links {
				if link.DeliverableID == d.id && (link.ExpiresAt.IsZero() || time.Now().Before(link.ExpiresAt)) {
					d.links = append(d.links, link)
				}
			}
		}
	})
}

func shareDialog(c *ui.Context, p *nui.Page, viewerID string) {
	d := pageStateOf(p.App).sharing
	if d == nil || !d.open || (viewerID != "" && d.id != viewerID) {
		return
	}
	nui.Modal(c, &d.open, nui.T("Share link…"), 560, func() {
		nui.Dropdown(c, &d.ttl, []nui.Option{
			{Value: "3600", Label: nui.T("1 hour")},
			{Value: "86400", Label: nui.T("24 hours")},
			{Value: "604800", Label: nui.T("7 days")},
			{Value: "2592000", Label: nui.T("30 days")},
		}, nui.DropdownOpts{Label: nui.T("Link expiry"), Field: true})
		nui.TextBox(c, &d.passcode, nui.T("Optional passcode")).Password()
		if d.busy {
			ui.Spinner(c).Size(14, 14)
		}
		if d.created != nil {
			publicationRow(c.Key("created"), p, *d.created, nil)
		}
		if len(d.links) > 0 {
			nui.Faint(c, nui.T("Active share links"))
		}
		for _, link := range d.links {
			var revoke func()
			if !d.busy {
				revoke = func() {
					d.run(p, link.ID, nil)
				}
			}
			publicationRow(c.Key(link.ID), p, link, revoke)
		}
	}, func() {
		if nui.Btn(c, nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			d.open = false
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Create link"), "link", nui.BtnPrimary, nui.BtnMd).Disabled(d.busy).Clicked() {
			ttl, _ := strconv.Atoi(d.ttl)
			opts := client.PublishOptions{TTLSeconds: &ttl, Passcode: d.passcode}
			d.passcode = ""
			d.run(p, "", func(ctx context.Context, api client.SessionAPI) (*client.Publication, error) {
				return api.Publish(ctx, d.id, opts)
			})
		}
	})
	if !d.open {
		d.passcode = ""
	}
}

func publicationRow(c *ui.Context, p *nui.Page, link client.Publication, revoke func()) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			label := nonEmptyStr(link.URL, link.ID)
			nui.Faint(c, label).SingleLine().Tooltip(label)
			if !link.ExpiresAt.IsZero() {
				nui.Faint(c, link.ExpiresAt.Local().Format("2006-01-02 15:04")).SingleLine()
			}
		})
		if nui.Btn(c, nui.T("Copy link"), "", nui.BtnDefault, nui.BtnSm).Disabled(link.URL == "").Clicked() {
			c.Services().WriteClipboard(link.URL)
			p.App.Toast(nui.T("Copied"))
		}
		if revoke != nil && nui.Btn(c, nui.T("Revoke"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			revoke()
		}
	})
}
