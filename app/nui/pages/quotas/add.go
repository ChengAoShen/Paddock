package quotas

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// One form adds anything to the pool: a vendor, then, for one that has
// both, signing in with an account or an API key. A sign-in runs in the
// gateway (internal/signin): the vendor's page opens in the browser and
// the account joins the pool when it is done.

// signVendor is a vendor Paddock signs in to; preset is its API key's.
type signVendor struct{ id, name, logo, preset string }

var signVendors = []signVendor{
	{"codex", "ChatGPT / OpenAI", "openai", "openai"},
	{"claude", "Claude / Anthropic", "claude", "anthropic"},
	{"copilot", "GitHub Copilot", "githubcopilot", ""},
}

// addForm is the add dialog's state, the app's it was made in.
var addForm struct {
	app          *nui.App
	presets      []client.Preset
	loaded, busy bool
	vendor, way  string // way: "signin" or "key"
	plan, key    string
	err          string
	sign         *client.SignIn // the sign-in running, or the one that failed
	paste        string
	openPage     bool // open sign.URL in the next frame
	asking       bool // Escape asked whether to stop the waiting sign-in
	// relay listens, on a joined machine, where the sign-in's page sends
	// the browser back, and hands that to the Hub; noRelay: it could not
	// (the port is taken here), so the paste box is the way.
	relay   *client.CallbackRelay
	noRelay bool
}

// relayCallback is client.RelayCallback; a var for tests.
var relayCallback = client.RelayCallback

// closeRelay stops listening for the browser: the sign-in ended, was
// canceled or let go.
func closeRelay() {
	addForm.relay.Close()
	addForm.relay, addForm.noRelay = nil, false
}

// joined: this app works against another machine's Hub, whose sign-in
// sends the browser back to a port on the Hub, not here.
func joined(p *nui.Page) bool {
	w := p.Workspace()
	return w != nil && w.Source == "hub"
}

// startRelay listens on this machine for the browser coming back from
// sign-in s, which the Hub runs, and hands the address it brings to the
// Hub, as the paste box does.
func startRelay(p *nui.Page, si client.SignIns, s *client.SignIn) {
	closeRelay()
	if !joined(p) || !s.Paste {
		return
	}
	id := s.ID
	paste := func(ctx context.Context, text string) (*client.SignIn, error) {
		return si.PasteSignIn(ctx, id, text)
	}
	result := func(s *client.SignIn, err error) {
		p.App.Update(func() {
			f := &addForm
			if f.sign == nil || f.sign.ID != id {
				return
			}
			if err != nil {
				f.err = nui.ErrText(err)
				return
			}
			if s != nil && s.State != "waiting" {
				signInOver(p, s)
			}
		})
	}
	r, err := relayCallback(s, paste, result, client.RelayPages{
		Done:   nui.T("Signed in. Go back to Paddock."),
		Failed: nui.T("The sign-in did not finish. Go back to Paddock."),
	})
	switch {
	case err == nil:
		addForm.relay = r
	case !errors.Is(err, client.ErrNoCallback):
		addForm.noRelay = true // the port is taken here
	}
}

// signWaiting: a sign-in was started and is waited for.
func signWaiting() bool { return addForm.sign != nil && addForm.sign.State == "waiting" }

// addBusy: the dialog has work in it a stray click must not lose: a
// sign-in waiting (its code or page shown), a request running, a key or
// a pasted code typed.
func addBusy() bool {
	f := &addForm
	return signWaiting() || f.busy || strings.TrimSpace(f.key) != "" || strings.TrimSpace(f.paste) != ""
}

// keptSignIn is the line the page shows while a sign-in waits and its
// dialog is closed: the way back to it.
func keptSignIn(c *ui.Context, p *nui.Page) {
	if !signWaiting() || addForm.app != p.App || p.Query("add") != "" {
		return
	}
	k := nui.Tok(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Spinner(c).Size(14, 14)
		ui.Text(c, nui.T("A sign-in is still waiting")).FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).MinWidth(0)
		if nui.Btn(c, nui.T("Go back to it"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
			p.Replace("/quotas?add=1")
		}
	})
}

func resetAdd() {
	f := &addForm
	closeRelay()
	f.vendor, f.way, f.plan, f.key, f.err, f.sign, f.paste, f.busy, f.openPage, f.asking = "", "", "", "", "", nil, "", false, false, false
}

// addDialog is "Add a subscription or API key", open while the query
// says add.
func addDialog(c *ui.Context, p *nui.Page, live bool) {
	k := nui.Tok(c)
	open := p.Query("add") != ""
	was := open
	src := p.App.Backend().Source()
	si, _ := src.(client.SignIns)
	pa, _ := src.(client.ProviderAdder)
	nui.SheetDialog(c, &open, nui.T("Add a subscription or API key"), 520, func() {
		ui.Column(c).Gap(12).Children(func() {
			if si == nil && pa == nil {
				ui.Text(c, nui.T("Signed-in subscriptions on this machine join by themselves. Add coding plans and API keys from the command line:")).
					FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.5)
				nui.CodeBox(c, "paddock presets          # "+nui.T("list the providers Paddock knows")+"\npaddock accounts         # "+nui.T("show the pool and its windows"))
				return
			}
			addBody(c, p, si, pa, live)
		})
	}, func() {
		// Nothing to finish until a provider is chosen.
		none := addForm.vendor == "" && (si != nil || pa != nil)
		label := nui.T("Done")
		if none {
			label = nui.T("Choose a provider")
		}
		if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(none).Clicked() {
			open = false
		}
	}, nui.Busy(addBusy()), nui.EscapeAsks(func() {
		if signWaiting() {
			addForm.asking = true // Escape asks before it drops a sign-in
		} else {
			open = false
		}
	}))
	stop := false
	if open && addForm.asking {
		switch ui.AlertDialog(c, &addForm.asking, nui.T("Stop the sign-in?"),
			nui.T("The account is not added until it is done."), nui.T("Keep waiting"), nui.T("Stop the sign-in")) {
		case 1:
			stop = true
		}
	}
	if stop || was && !open && !signWaiting() {
		cancelSignIn(si)
		resetAdd()
		p.Replace("/quotas")
	} else if was && !open {
		// Closed with a sign-in waiting: it is kept, and the page offers
		// the way back to it.
		addForm.asking = false
		p.Replace("/quotas")
	}
}

// cancelSignIn stops the sign-in running, if any.
func cancelSignIn(si client.SignIns) {
	f := &addForm
	if s := f.sign; s != nil && s.State == "waiting" && si != nil {
		id := s.ID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = si.CancelSignIn(ctx, id)
		}()
	}
	closeRelay()
	f.sign, f.paste = nil, ""
}

func addBody(c *ui.Context, p *nui.Page, si client.SignIns, pa client.ProviderAdder, live bool) {
	f := &addForm
	if f.app != p.App {
		resetAdd()
		f.app, f.loaded, f.presets = p.App, false, nil
	}
	if !f.loaded && pa != nil {
		f.loaded = true
		go func() {
			ps, err := pa.Presets(context.Background())
			p.App.Update(func() {
				f.presets = ps
				if err != nil {
					f.err = nui.ErrText(err)
				}
			})
		}()
	}
	// the vendors: those Paddock signs in to, then every key preset
	presetOf := func(id string) *client.Preset {
		for i := range f.presets {
			if f.presets[i].ID == id {
				return &f.presets[i]
			}
		}
		return nil
	}
	var opts []nui.Option
	if si != nil {
		for _, v := range signVendors {
			opts = append(opts, nui.Option{Value: v.id, Label: v.name, Logo: v.logo})
		}
	}
	for _, pr := range f.presets {
		if si != nil && (pr.ID == "openai" || pr.ID == "anthropic") {
			continue // under ChatGPT and Claude
		}
		name := pr.Name
		if nui.Lang() == "zh" && pr.NameZH != "" {
			name = pr.NameZH
		}
		opts = append(opts, nui.Option{Value: pr.ID, Label: name, Logo: pr.Icon})
	}
	if nui.Dropdown(c, &f.vendor, opts, nui.DropdownOpts{Placeholder: nui.T("Choose a vendor"), Field: true}).Changed() {
		cancelSignIn(si)
		f.way, f.plan, f.key, f.err = "", "", "", ""
	}
	if f.vendor == "" {
		return
	}
	var sv *signVendor
	for i, v := range signVendors {
		if si != nil && v.id == f.vendor {
			sv = &signVendors[i]
		}
	}
	var preset *client.Preset
	if sv != nil {
		if sv.preset != "" {
			preset = presetOf(sv.preset)
		}
	} else {
		preset = presetOf(f.vendor)
	}

	switch {
	case sv == nil:
		f.way = "key"
	case preset == nil:
		f.way = "signin"
	default:
		if f.way == "" {
			f.way = "signin"
		}
		if f.sign == nil || f.sign.State != "waiting" {
			ui.Row(c).Children(func() {
				if nui.Seg(c, &f.way, nui.Opts("signin", nui.T("Sign in with an account"), "key", nui.T("API key"))).Changed() {
					f.err = ""
				}
			})
		}
	}
	if f.way == "signin" && sv != nil {
		signInPanel(c, p, si, sv.id, live)
		return
	}
	if preset != nil && pa != nil {
		keyPanel(c, p, pa, preset)
	} else if f.err != "" {
		nui.ErrorText(c, f.err)
	}
}

// signInPanel starts a sign-in to kind and follows it: the page to open,
// Copilot's code, the paste box, and cancel.
func signInPanel(c *ui.Context, p *nui.Page, si client.SignIns, kind string, live bool) {
	k := nui.Tok(c)
	f := &addForm
	s := f.sign
	if s != nil && s.Kind != kind {
		cancelSignIn(si)
		s = nil
	}
	if w := p.Workspace(); !nui.Can(w, "full") {
		// the Hub refuses sign-ins from a device without full permission
		ui.Text(c, nui.T("Signing in needs full permission on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text2)
		return
	}
	if s == nil || s.State != "waiting" {
		if w := p.Workspace(); w != nil && w.Source == "hub" {
			ui.Text(c, nui.T("You sign in here and the account is kept on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		if s != nil && s.State == "failed" {
			nui.ErrorText(c, s.Message)
		} else if f.err != "" {
			nui.ErrorText(c, f.err)
		}
		label := nui.T("Sign in")
		if s != nil && s.State == "failed" {
			label = nui.T("Try again")
		}
		ui.Row(c).Children(func() {
			if nui.Btn(c, label, "person.crop.circle", nui.BtnPrimary, nui.BtnMd).Disabled(f.busy).Clicked() && !f.busy {
				startSignIn(p, si, kind, live)
			}
		})
		return
	}
	if f.openPage {
		f.openPage = false
		c.OpenURL(s.URL)
	}
	if s.Code != "" {
		ui.Column(c).Gap(6).Children(func() {
			ui.Text(c, nui.T("Enter this code on GitHub:")).FontSize(nui.FSSm).TextColor(k.Text2)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, s.Code).Font(nui.Mono).FontSize(26).Bold().LetterSpacing(2).TextColor(k.Text).Selectable()
				if nui.Btn(c, nui.T("Copy"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					c.Services().WriteClipboard(s.Code)
					p.App.Toast(nui.T("Copied"))
				}
			})
		})
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if nui.Btn(c, nui.T("Open the sign-in page"), "open", nui.BtnPrimary, nui.BtnMd).Clicked() {
			c.OpenURL(s.URL)
		}
		if nui.Btn(c, nui.T("Copy link"), "link", nui.BtnDefault, nui.BtnMd).Clicked() {
			c.Services().WriteClipboard(s.URL)
			p.App.Toast(nui.T("Copied"))
		}
	})
	ui.Text(c, s.URL).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text3).MaxLines(2).Selectable()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Spinner(c).Size(14, 14)
		ui.Text(c, nui.T("Waiting for the sign-in…")).FontSize(nui.FSSm).TextColor(k.Text2)
	})
	if s.Paste && f.noRelay {
		// the port the page comes back to is taken here: say so first
		nui.Notice(c, nui.T("The last page will not load: copy its address here"))
	}
	if s.Paste {
		ui.Column(c).Gap(6).Children(func() {
			hint := nui.T("If the page shows a code, paste it here")
			if joined(p) {
				// The page sends the browser back to the Hub's own address,
				// which this machine's browser cannot reach.
				hint = nui.T("When the page shows a code, or ends on a page that does not load, paste it or its address here")
			}
			ui.Text(c, hint).FontSize(nui.FSSm).TextColor(k.Text2)
			ui.Row(c).Gap(8).Children(func() {
				in := nui.TextBox(c, &f.paste, nui.T("Code or address")).Grow(1).MinWidth(0)
				ok := strings.TrimSpace(f.paste) != "" && !f.busy
				if (nui.Btn(c, nui.T("Continue"), "", nui.BtnDefault, nui.BtnMd).Disabled(!ok).Clicked() || in.Submitted()) && ok {
					pasteSignIn(p, si, s.ID, strings.TrimSpace(f.paste))
				}
			})
		})
	}
	if f.err != "" {
		nui.ErrorText(c, f.err)
	}
	ui.Row(c).Children(func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			cancelSignIn(si)
			f.err = ""
		}
	})
}

func startSignIn(p *nui.Page, si client.SignIns, kind string, live bool) {
	f := &addForm
	f.busy, f.err, f.sign = true, "", nil
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		s, err := si.StartSignIn(ctx, kind)
		p.App.Update(func() {
			f.busy = false
			if err != nil {
				f.err = nui.ErrText(err)
				return
			}
			if f.vendor != kind {
				return // the form moved on meanwhile
			}
			f.sign, f.paste = s, ""
			// the sample's pages go nowhere: open only the gateway's
			f.openPage = live
			startRelay(p, si, s)
		})
		if err == nil {
			go followSignIn(p, si, s.ID)
		}
	}()
}

// followSignIn polls sign-in id until it is over, or the form let it go.
func followSignIn(p *nui.Page, si client.SignIns, id string) {
	for {
		time.Sleep(time.Second)
		cur := make(chan bool, 1)
		p.App.Update(func() { cur <- addForm.sign != nil && addForm.sign.ID == id && addForm.sign.State == "waiting" })
		select {
		case ok := <-cur:
			if !ok {
				return
			}
		case <-time.After(10 * time.Second):
			return // the app is gone
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		s, err := si.SignInStatus(ctx, id)
		cancel()
		if err != nil || s.State == "waiting" {
			continue
		}
		p.App.Update(func() { signInOver(p, s) })
		return
	}
}

// signInOver shows how a sign-in ended: done resets the form.
func signInOver(p *nui.Page, s *client.SignIn) {
	f := &addForm
	if f.sign == nil || f.sign.ID != s.ID {
		return
	}
	closeRelay()
	switch s.State {
	case "done":
		switch {
		case s.Again:
			p.App.Toast(nui.T("{0} is in the pool already", s.User))
		case s.Restart:
			p.App.Toast(nui.T("Signed in: {0}. Restart Paddock to use it.", s.User))
		default:
			p.App.Toast(nui.T("Signed in: {0}", s.User))
		}
		resetAdd()
		p.App.Refresh()
	case "failed":
		f.sign = s
	default:
		f.sign = nil
	}
}

func pasteSignIn(p *nui.Page, si client.SignIns, id, text string) {
	f := &addForm
	f.busy, f.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		s, err := si.PasteSignIn(ctx, id, text)
		p.App.Update(func() {
			f.busy = false
			if err != nil {
				f.err = nui.ErrText(err)
				return
			}
			f.paste = ""
			if s.State != "waiting" {
				signInOver(p, s)
			}
		})
	}()
}

// keyPanel adds a coding plan or an API key: the preset's plan or region,
// and the key.
func keyPanel(c *ui.Context, p *nui.Page, pa client.ProviderAdder, cur *client.Preset) {
	f := &addForm
	ui.Column(c.Key("keyform")).Gap(8).Children(func() {
		if len(cur.Plans) > 1 {
			if f.plan == "" {
				f.plan = cur.Plans[0].ID
			}
			var po []nui.Option
			for _, pl := range cur.Plans {
				po = append(po, nui.Option{Value: pl.ID, Label: pl.Name})
			}
			nui.Dropdown(c, &f.plan, po, nui.DropdownOpts{Field: true})
		}
		if !cur.NoKey {
			nui.TextBox(c, &f.key, nui.T("API key")).Password()
			if cur.KeysURL != "" {
				nui.Faint(c, nui.T("Get a key: {0}", cur.KeysURL)).Selectable()
			}
		}
		if f.err != "" {
			nui.ErrorText(c, f.err)
		}
		ok := !f.busy && (cur.NoKey || strings.TrimSpace(f.key) != "")
		ui.Row(c).Children(func() {
			if nui.Btn(c, nui.T("Add to the pool"), "plus", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
				f.busy, f.err = true, ""
				preset, plan, key := cur.ID, f.plan, strings.TrimSpace(f.key)
				go func() {
					_, err := pa.AddProvider(context.Background(), preset, plan, key)
					p.App.Update(func() {
						f.busy = false
						if err != nil {
							f.err = nui.ErrText(err)
							return
						}
						resetAdd()
						p.App.Toast(nui.T("Added to the pool"))
						p.App.Refresh()
					})
				}()
			}
		})
	})
}
