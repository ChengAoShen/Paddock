package quotas

import (
	"context"
	"net/url"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// One pool, on the Hub: the agent sign-ins found on the network's other
// machines that the pool does not have are listed under it and offered,
// once, in a toast, never added by themselves (client.PoolOffers). Adding
// one copies its sign-in to the Hub over the encrypted link, after a
// confirmation; a Claude Code sign-in cannot be copied (its credential is
// in the macOS Keychain, or renewed where it is), so its button signs in
// on the Hub instead.

func init() {
	nui.OnWorkspace(promptOffers)
}

// vendorOf is a sign-in's program as people know it, and its mark.
func vendorOf(kind string) (name, logo string) {
	for _, v := range signVendors {
		if v.id == kind {
			name, logo = v.name, v.logo
		}
	}
	switch kind {
	case "codex":
		name = "ChatGPT"
	case "claude":
		name = "Claude"
	}
	if name == "" {
		name = kind
	}
	return name, logo
}

// poolPrefs is what the person chose about each sign-in offered, by
// MachineSignIn.ID: "shown" (the toast asked once) or "later" (Not now).
const poolPrefs = "pool.offers"

// promptOffers asks once, in a toast, about a sign-in newly found on
// another machine: Add opens the confirmation, Not now is remembered.
func promptOffers(a *nui.App, w *client.Workspace) {
	if !nui.Can(w, "full") || a.Toasting() {
		return
	}
	if _, ok := a.Backend().Source().(client.PoolImporter); !ok {
		return
	}
	asked := map[string]string{}
	a.LoadPref(poolPrefs, &asked)
	for _, s := range w.PoolOffers() {
		id := s.ID()
		if asked[id] != "" {
			continue
		}
		asked[id] = "shown"
		a.SavePref(poolPrefs, asked)
		vendor, _ := vendorOf(s.Kind)
		a.ToastChoice(nui.T("{0} has a {1} sign-in that is not in the pool. Add it?", s.Machine, vendor),
			nui.T("Add"), func() { a.Go("/quotas?pool=" + url.QueryEscape(id)) },
			nui.T("Not now"), func() {
				m := map[string]string{}
				a.LoadPref(poolPrefs, &m)
				m[id] = "later"
				a.SavePref(poolPrefs, m)
			})
		return
	}
}

// otherMachines lists the sign-ins on other machines not in the pool,
// each with the way to add it. ?pool=<id> (the toast's Add) opens one's
// confirmation.
func (p *page) otherMachines() {
	k := nui.Tok()
	_, canImport := p.App.Backend().Source().(client.PoolImporter)
	offers := nui.PickList(p.Page, func(w *client.Workspace) []client.MachineSignIn { return w.PoolOffers() })
	hub := nui.Pick(p.Page, func(w *client.Workspace) string { return w.Hub.Name })
	if canImport {
		ui.Watch(func() string {
			if !p.full() {
				return ""
			}
			return p.Query("pool")
		}, func(id, _ string) {
			if id == "" {
				return
			}
			for _, x := range offers.Peek() {
				if x.ID() == id && x.Copy {
					p.askPool(x, hub.Peek())
				}
			}
			p.Replace("/quotas")
		})
	}
	ui.Show(func() bool { return len(offers.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
			ui.Text(nui.T("On other machines, not in the pool")).Style(s.FontSize(nui.FSH2), s.FontWeight(600), s.TextColor(k.Text))
			ui.For(offers, func(x client.MachineSignIn) string { return x.ID() }, func(x client.MachineSignIn) {
				vendor, logo := vendorOf(x.Kind)
				nui.Glass(ui.Row().Style(s.Radius(nui.RCard), s.Padding(10, 14), s.Gap(12), s.Align(s.Center))).Children(func() {
					nui.Mark(logo, vendor, 28)
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(x.Account).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
						ui.Text(vendor+" · "+x.Machine).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
					})
					ui.Show(p.full, func() {
						switch {
						case !x.Copy:
							nui.Btn(func() string { return nui.T("Sign in on {0}", hub.Get()) }, "person.crop.circle", nui.BtnDefault, nui.BtnSm).
								OnClick(func() { p.Go("/quotas?add=" + x.Kind) })
						case canImport:
							nui.Btn(nui.T("Add to the pool"), "plus", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.askPool(x, hub.Peek()) })
						}
					})
				})
			})
		})
	})
}

// askPool asks before a sign-in is copied to the Hub.
func (p *page) askPool(x client.MachineSignIn, hub string) {
	imp := p.App.Backend().Source().(client.PoolImporter)
	vendor, _ := vendorOf(x.Kind)
	p.OpenDialog(func(open *ui.Signal[bool]) {
		busy, failed := ui.NewSignal(false), ui.NewSignal("")
		add := func() {
			busy.Set(true)
			failed.Set("")
			p.App.Background(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				res, err := imp.ImportSignIn(ctx, x)
				cancel()
				p.App.Update(func() {
					busy.Set(false)
					if err != nil {
						failed.Set(nui.ErrText(err))
						return
					}
					open.Set(false)
					if res != nil && res.Restart {
						p.App.Toast(nui.T("Restart Paddock on {0} to use it", hub))
					} else {
						p.App.Toast(nui.T("Added {0} to the pool", x.Account))
					}
					p.App.Refresh()
				})
			})
		}
		nui.Modal(open, nui.T("Add to the pool"), 460, func(func()) {
			ui.Column().Style(s.Gap(10)).Children(func() {
				ui.Text(nui.T("Paddock copies {0}'s {1} sign-in to {2} over the encrypted link. Agents on every machine can then use it.",
					x.Machine, vendor, hub)).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.LineHeight(1.5))
				ui.Show(func() bool { return failed.Get() != "" }, func() { nui.ErrorText(failed) })
			})
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(busy).OnClick(add)
		}, nui.Busy(busy))
	})
}
