package deliverview

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// share is the Share link dialog of one deliverable, while it is open.
type share struct {
	p       *nui.Page
	id      string
	busy    *ui.Signal[bool]
	created *ui.Signal[client.Publication] // made just now ("" none)
	links   *ui.Signal[[]client.Publication]
}

// run does action, if any, then reads the deliverable's links again.
// revoked is the link action takes away.
func (d *share) run(action func(context.Context, client.SessionAPI) (*client.Publication, error), revoked string) {
	d.busy.Set(true)
	var created *client.Publication
	var links []client.Publication
	acted := false
	d.p.App.DoErr(func(ctx context.Context, src client.Source) (err error) {
		api, ok := src.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		if action != nil {
			if created, err = action(ctx, api); err != nil {
				return err
			}
			acted = true
		}
		links, err = api.Publications(ctx)
		return err
	}, func(err error) {
		d.busy.Set(false)
		if created != nil {
			d.created.Set(*created)
		}
		if acted && revoked != "" {
			if d.created.Peek().ID == revoked {
				d.created.Set(client.Publication{})
			}
			d.links.Update(func(l []client.Publication) []client.Publication {
				return slices.DeleteFunc(slices.Clone(l), func(x client.Publication) bool { return x.ID == revoked })
			})
		}
		if err == nil {
			d.links.Set(slices.DeleteFunc(links, func(x client.Publication) bool {
				return x.DeliverableID != d.id || !x.ExpiresAt.IsZero() && !time.Now().Before(x.ExpiresAt)
			}))
		}
	})
}

// openShare opens the Share link dialog of deliverable id.
func openShare(p *nui.Page, id string) {
	d := &share{p: p, id: id, busy: ui.NewSignal(false), created: ui.NewSignal(client.Publication{}), links: ui.NewSignalFunc([]client.Publication(nil), nil)}
	d.run(nil, "")
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		ttl, passcode := ui.NewSignal("604800"), ui.NewSignal("")
		nui.Modal(open, nui.T("Share link…"), 560, func(func()) {
			nui.Dropdown(ttl, []nui.Option{
				{Value: "3600", Label: nui.T("1 hour")},
				{Value: "86400", Label: nui.T("24 hours")},
				{Value: "604800", Label: nui.T("7 days")},
				{Value: "2592000", Label: nui.T("30 days")},
			}, nui.DropdownOpts{Label: nui.T("Link expiry"), Field: true}, nil)
			nui.TextBox(passcode, nui.T("Optional passcode")).Password(true)
			ui.Show(d.busy, func() { ui.Spinner().Style(s.Width(14), s.Height(14)) })
			ui.DynamicOn(d.created.Get, func(link client.Publication) {
				if link.ID != "" {
					d.row(link, false)
				}
			})
			ui.Show(func() bool { return len(d.links.Get()) > 0 }, func() { nui.Faint(nui.T("Active share links")) })
			ui.For(d.links, func(l client.Publication) string { return l.ID }, func(l client.Publication) { d.row(l, true) })
		}, func(done func()) {
			nui.Btn(nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Create link"), "link", nui.BtnPrimary, nui.BtnMd).Disabled(d.busy).OnClick(func() {
				secs, _ := strconv.Atoi(ttl.Peek())
				opts := client.PublishOptions{TTLSeconds: &secs, Passcode: passcode.Peek()}
				passcode.Set("")
				d.run(func(ctx context.Context, api client.SessionAPI) (*client.Publication, error) {
					return api.Publish(ctx, id, opts)
				}, "")
			})
		})
	})
}

// row is a link: its address, when it ends, Copy and, with revoke, Revoke.
func (d *share) row(link client.Publication, revoke bool) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			label := cmp.Or(link.URL, link.ID)
			nui.Faint(label).Style(s.SingleLine(true)).Tooltip(label)
			if !link.ExpiresAt.IsZero() {
				nui.Faint(link.ExpiresAt.Local().Format("2006-01-02 15:04")).Style(s.SingleLine(true))
			}
		})
		nui.Btn(nui.T("Copy link"), "", nui.BtnDefault, nui.BtnSm).Disabled(link.URL == "").OnClick(func() { copyText(d.p, link.URL) })
		if revoke {
			nui.Btn(nui.T("Revoke"), "", nui.BtnDefault, nui.BtnSm).Disabled(d.busy).OnClick(func() {
				d.run(func(ctx context.Context, api client.SessionAPI) (*client.Publication, error) {
					return nil, api.Unpublish(ctx, link.ID)
				}, link.ID)
			})
		}
	})
}
