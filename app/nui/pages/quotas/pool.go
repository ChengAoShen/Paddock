package quotas

import (
	"context"
	"net/url"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/quotaview"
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
	if !quotaview.CanManage(w) || a.Toasting() {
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

// poolAsk is the confirmation of adding a sign-in to the pool.

// otherMachines lists the sign-ins on other machines not in the pool,
// each with the way to add it.
func otherMachines(c *ui.Context, p *nui.Page, w *client.Workspace, full bool) {
	offers := w.PoolOffers()
	imp, canImport := p.App.Backend().Source().(client.PoolImporter)
	if q := p.Query("pool"); q != "" && full && canImport {
		for _, s := range offers {
			if s.ID() == q && s.Copy {
				pageStateOf(p.App).poolAsk.open, pageStateOf(p.App).poolAsk.s, pageStateOf(p.App).poolAsk.err = true, s, ""
			}
		}
		p.Replace("/quotas")
	}
	if len(offers) == 0 {
		return
	}
	k := nui.Tok(c)
	ui.Column(c.Key("other-machines")).Gap(10).Shrink(0).Children(func() {
		ui.Text(c, nui.T("On other machines, not in the pool")).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text)
		for _, s := range offers {
			vendor, logo := vendorOf(s.Kind)
			nui.Glass(c, ui.Row(c.Key(s.ID())).Radius(nui.RCard).Padding(10, 14).Gap(12).AlignItems(ui.Center)).Children(func() {
				nui.Mark(c, logo, vendor, 28)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, s.Account).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine()
					ui.Text(c, vendor+" · "+s.Machine).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
				})
				if !full {
					return
				}
				switch {
				case s.Copy && canImport:
					if nui.Btn(c, nui.T("Add to the pool"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
						pageStateOf(p.App).poolAsk.open, pageStateOf(p.App).poolAsk.s, pageStateOf(p.App).poolAsk.err = true, s, ""
					}
				case !s.Copy:
					if nui.Btn(c, nui.T("Sign in on {0}", w.Hub.Name), "person.crop.circle", nui.BtnDefault, nui.BtnSm).Clicked() {
						f := &pageStateOf(p.App).addForm
						resetAdd(p.App)
						f.app, f.vendor, f.way = p.App, s.Kind, "signin"
						p.Go("/quotas?add=1")
					}
				}
			})
		}
	})
	if canImport {
		poolDialog(c, p, imp, w.Hub.Name)
	}
}

// poolDialog asks before a sign-in is copied to the Hub.
func poolDialog(c *ui.Context, p *nui.Page, imp client.PoolImporter, hub string) {
	if !pageStateOf(p.App).poolAsk.open {
		return
	}
	k := nui.Tok(c)
	s := pageStateOf(p.App).poolAsk.s
	vendor, _ := vendorOf(s.Kind)
	nui.SheetDialog(c, &pageStateOf(p.App).poolAsk.open, nui.T("Add to the pool"), 460, func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Text(c, nui.T("Paddock copies {0}'s {1} sign-in to {2} over the encrypted link. Agents on every machine can then use it.",
				s.Machine, vendor, hub)).FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.5)
			if pageStateOf(p.App).poolAsk.err != "" {
				nui.ErrorText(c, pageStateOf(p.App).poolAsk.err)
			}
		})
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			pageStateOf(p.App).poolAsk.open = false
		}
		if nui.Btn(c, nui.T("Add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(pageStateOf(p.App).poolAsk.busy).Clicked() && !pageStateOf(p.App).poolAsk.busy {
			pageStateOf(p.App).poolAsk.busy, pageStateOf(p.App).poolAsk.err = true, ""
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				res, err := imp.ImportSignIn(ctx, s)
				cancel()
				p.App.Update(func() {
					pageStateOf(p.App).poolAsk.busy = false
					if err != nil {
						pageStateOf(p.App).poolAsk.err = nui.ErrText(err)
						return
					}
					pageStateOf(p.App).poolAsk.open = false
					if res != nil && res.Restart {
						p.App.Toast(nui.T("Restart Paddock on {0} to use it", hub))
					} else {
						p.App.Toast(nui.T("Added {0} to the pool", s.Account))
					}
					p.App.Refresh()
				})
			}()
		}
	}, nui.Busy(pageStateOf(p.App).poolAsk.busy))
}
