package quotas

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// One form adds anything to the pool: a vendor, then, for one that has
// both, signing in with an account or an API key. A sign-in runs in the
// gateway (internal/signin): the vendor's page opens in the browser and
// the account joins the pool when it is done.

// signVendor is a vendor Paddock signs in to; preset is its API key's.
type signVendor struct{ id, name, logo, preset string }

var signVendors = append([]signVendor{
	{"codex", "ChatGPT / OpenAI", "openai", "openai"},
	{"claude", "Claude / Anthropic", "claude", "anthropic"},
	{"copilot", "GitHub Copilot", "githubcopilot", ""},
}, programVendors()...)

// programVendors are the programs that sign in with their own login
// command, in a terminal (providers.ProgramHomes): one account a home.
func programVendors() []signVendor {
	var out []signVendor
	for _, ps := range client.ProgramSignIns() {
		out = append(out, signVendor{id: ps.Kind, name: ps.Name, logo: ps.Icon})
	}
	return out
}

// addForm is the add dialog's state, the app's it was made in.

// closeRelay stops listening for the browser: the sign-in ended, was
// canceled or let go.
func closeRelay(a *nui.App) {
	pageStateOf(a).addForm.relay.Close()
	pageStateOf(a).addForm.relay, pageStateOf(a).addForm.noRelay = nil, false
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
func startRelay(p *nui.Page, si client.QuotaRoutingAPI, s *client.SignIn) {
	closeRelay(p.App)
	if !joined(p) || !s.Paste {
		return
	}
	id := s.ID
	f := &pageStateOf(p.App).addForm
	paste := func(ctx context.Context, text string) (*client.SignIn, error) {
		return si.PasteSignIn(ctx, id, text)
	}
	result := func(s *client.SignIn, err error) {
		p.App.Update(func() {
			if f != &pageStateOf(p.App).addForm || f.sign == nil || f.sign.ID != id {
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
	r, err := pageStateOf(p.App).relayCallback(s, paste, result, client.RelayPages{
		Done:   nui.T("Signed in. Go back to Paddock."),
		Failed: nui.T("The sign-in did not finish. Go back to Paddock."),
	})
	switch {
	case err == nil:
		pageStateOf(p.App).addForm.relay = r
	case !errors.Is(err, client.ErrNoCallback):
		pageStateOf(p.App).addForm.noRelay = true // the port is taken here
	}
}

// signWaiting: a sign-in was started and is waited for.
func signWaiting(a *nui.App) bool {
	return pageStateOf(a).addForm.sign != nil && pageStateOf(a).addForm.sign.State == "waiting"
}

// addBusy: the sheet has work in it a stray click must not lose: a
// request running, a key or a pasted code typed. A sign-in waiting locks
// it (addDialog).
func addBusy(a *nui.App) bool {
	f := &pageStateOf(a).addForm
	return signWaiting(a) || f.busy || strings.TrimSpace(f.key) != "" || strings.TrimSpace(f.paste) != ""
}

// sheetShown: router shows the add sheet. A sign-in waits only while it
// does: left by other navigation (⌘K, the sidebar, Back), it is canceled.
func sheetShown(r *ui.Router) bool {
	return r != nil && r.Path() == "/quotas" && r.Query("add") != ""
}

func resetAdd(a *nui.App) {
	f := &pageStateOf(a).addForm
	closeRelay(a)
	f.vendor, f.way, f.plan, f.key, f.err, f.sign, f.paste, f.busy, f.openPage, f.asking = "", "", "", "", "", nil, "", false, false, false
}

// primary is the sheet's main action. The body sets it for the footer unless
// it already drew the actions inline.
type primary struct {
	label    string
	ok, spin bool // ok: it can be clicked; spin: it is working
	act      func()
	inline   bool
}

// addDialog is "Add a subscription or API key", open while the query
// says add. On desktop, the Sign in action and Cancel sit below the tabs.
// The other steps put Cancel and their primary action in the footer.
// While a sign-in waits for the browser the sheet cannot be closed:
// Cancel (or Escape, after asking) stops the sign-in and the sheet is back
// where it was before Sign in. It closes by itself once the account or
// key is added.
func addDialog(c *ui.Context, p *nui.Page, live bool) {
	k := nui.Tok(c)
	open := p.Query("add") != ""
	was := open
	if open {
		f := &pageStateOf(p.App).addForm
		f.router = p.Router
		// ?add=<vendor>: opened at that vendor's sign-in (an account's
		// "Sign in again"); the query goes back to ?add=1 once read.
		if v := p.Query("add"); v != "1" && f.sign == nil {
			resetAdd(p.App)
			f.app, f.vendor, f.way = p.App, v, "signin"
			p.Replace(p.Route.Path() + "?add=1")
		}
	}
	src := p.App.Backend().Source()
	si, _ := src.(client.QuotaRoutingAPI)
	pa, _ := src.(client.QuotaRoutingAPI)
	var main primary
	cancel := func() {
		if signWaiting(p.App) {
			stopSignIn(p.App, si)
		} else {
			open = false
		}
	}
	nui.SheetDialog(c, &open, nui.T("Add a subscription or API key"), 520, func() {
		ui.Column(c).Gap(12).Children(func() {
			if si == nil && pa == nil {
				ui.Text(c, nui.T("Signed-in subscriptions on this machine join by themselves. Add coding plans and API keys from the command line:")).
					FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.5)
				nui.CodeBox(c, "paddock accounts vendors # "+nui.T("list the providers Paddock knows")+"\npaddock accounts         # "+nui.T("show the pool and its windows"))
				return
			}
			main = addBody(c, p, si, pa, live, cancel)
		})
	}, func() {
		if main.inline {
			return
		}
		cancelBtn(c, cancel)
		if main.label != "" {
			primaryBtn(c, main)
		}
	}, nui.Busy(addBusy(p.App)), nui.Locked(signWaiting(p.App)), nui.EscapeAsks(func() {
		if signWaiting(p.App) {
			pageStateOf(p.App).addForm.asking = true // Escape asks before it drops a sign-in
		} else {
			open = false
		}
	}))
	if open && pageStateOf(p.App).addForm.asking {
		if ui.AlertDialog(c, &pageStateOf(p.App).addForm.asking, nui.T("Stop the sign-in?"),
			nui.T("The account is not added until it is done."), nui.T("Keep waiting"), nui.T("Stop the sign-in")) == 1 {
			stopSignIn(p.App, si)
		}
	}
	if was && !open {
		cancelSignIn(p.App, si) // one being started is let go when it answers
		resetAdd(p.App)
		p.Replace(p.Route.Path())
	}
}

func cancelBtn(c *ui.Context, cancel func()) {
	if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
		cancel()
	}
}

// primaryBtn draws m: working, its label after a spinner, not to click.
func primaryBtn(c *ui.Context, m primary) {
	if !m.spin {
		if nui.Btn(c, m.label, "", nui.BtnPrimary, nui.BtnMd).Disabled(!m.ok).Clicked() && m.ok && m.act != nil {
			m.act()
		}
		return
	}
	k := nui.Tok(c)
	// the accent's soft tint: readable, and plainly not a button to press
	kit.Fill(ui.Row(c).Height(32).Padding(0, 12).Gap(8).AlignItems(ui.Center), k.AccentSoft, nui.RBtn).Shrink(0).
		TextColor(k.Accent).Label(m.label).Children(func() {
		ui.Spinner(c).Size(12, 12)
		ui.Text(c, m.label).FontSize(nui.FSSm).FontWeight(600).SingleLine()
	})
}

// stopSignIn is Cancel while a sign-in waits: it stops, and the sheet is
// back where it was before Sign in.
func stopSignIn(a *nui.App, si client.QuotaRoutingAPI) {
	cancelSignIn(a, si)
	pageStateOf(a).addForm.err, pageStateOf(a).addForm.asking = "", false
}

// cancelSignIn stops the sign-in running, if any, and lets go of one
// being started.
func cancelSignIn(a *nui.App, si client.QuotaRoutingAPI) {
	f := &pageStateOf(a).addForm
	if s := f.sign; s != nil && s.State == "waiting" {
		cancelOnHub(si, s.ID)
	}
	closeRelay(a)
	f.try++
	f.sign, f.paste, f.busy = nil, "", false
}

// cancelOnHub tells the gateway to stop sign-in id.
func cancelOnHub(si client.QuotaRoutingAPI, id string) {
	if si == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = si.CancelSignIn(ctx, id)
	}()
}

func addBody(c *ui.Context, p *nui.Page, si client.QuotaRoutingAPI, pa client.QuotaRoutingAPI, live bool, cancel func()) primary {
	f := &pageStateOf(p.App).addForm
	if f.app != p.App {
		resetAdd(p.App)
		f.app, f.loaded, f.presets = p.App, false, nil
	}
	if !f.loaded && pa != nil {
		f.loaded = true
		p.App.Background(func() {
			ps, err := pa.Presets(context.Background())
			p.App.Update(func() {
				f.presets = ps
				if err != nil {
					f.err = nui.ErrText(err)
				}
			})
		})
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
			label := v.name
			if _, ok := client.ProgramSignInOf(v.id); ok {
				// apart from the same vendor's API key (Kimi Code's)
				label = nui.T("{0}, the program's own sign-in", v.name)
			}
			opts = append(opts, nui.Option{Value: v.id, Label: label, Logo: v.logo})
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
	waiting, was := signWaiting(p.App), f.vendor
	if nui.Dropdown(c, &f.vendor, opts, nui.DropdownOpts{Placeholder: nui.T("Choose a vendor"), Field: true}).Disabled(waiting).Changed() {
		if waiting {
			f.vendor = was // Cancel first
		} else {
			cancelSignIn(p.App, si)
			f.way, f.plan, f.key, f.err = "", "", "", ""
		}
	}
	if f.vendor == "" {
		return primary{}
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
		if !waiting {
			ui.Row(c).Children(func() {
				if nui.Seg(c, &f.way, nui.Opts("signin", nui.T("Sign in with an account"), "key", nui.T("API key"))).Changed() {
					f.err = ""
				}
			})
		}
	}
	if f.way == "signin" && sv != nil {
		return signInPanel(c, p, si, sv.id, live, cancel)
	}
	if preset != nil && pa != nil {
		return keyPanel(c, p, pa, preset)
	}
	if f.err != "" {
		nui.ErrorText(c, f.err)
	}
	return primary{}
}

// signInPanel starts a sign-in to kind and follows it: the page to open,
// Copilot's code, the paste box. Its primary is Sign in, or the sign-in
// waiting.
func signInPanel(c *ui.Context, p *nui.Page, si client.QuotaRoutingAPI, kind string, live bool, cancel func()) primary {
	k := nui.Tok(c)
	f := &pageStateOf(p.App).addForm
	s := f.sign
	if s != nil && s.Kind != kind {
		cancelSignIn(p.App, si)
		s = nil
	}
	if w := p.Workspace(); !nui.Can(w, "full") {
		// the Hub refuses sign-ins from a device without full permission
		ui.Text(c, nui.T("Signing in needs full permission on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text2)
		return primary{}
	}
	if s == nil || s.State != "waiting" {
		ps, program := client.ProgramSignInOf(kind)
		if program {
			ui.Text(c, nui.T("Paddock makes a new folder for this account and runs {0} in a terminal with it. Sign in there.", ps.Login)).
				FontSize(nui.FSSm).TextColor(k.Text2)
		}
		if p.Phone && !program {
			ui.Text(c, nui.T("Sign in opens the sign-in page in your browser")).FontSize(nui.FSSm).TextColor(k.Text2)
			if w := p.Workspace(); w != nil && w.Source == "hub" {
				ui.Text(c, nui.T("You sign in here and the account is kept on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text2)
			}
		}
		failed := s != nil && s.State == "failed"
		label := nui.T("Sign in")
		if failed || f.err != "" {
			label = nui.T("Try again")
		}
		main := primary{label: label, ok: !f.busy, spin: f.busy, act: func() { startSignIn(p, si, kind, live) }}
		if !p.Phone {
			ui.Row(c).Gap(8).Children(func() {
				primaryBtn(c, main)
				cancelBtn(c, cancel)
			})
			main.inline = true
		}
		if failed {
			nui.ErrorText(c, s.Message)
		} else if f.err != "" {
			nui.ErrorText(c, f.err)
		}
		return main
	}
	if s.Terminal {
		return terminalSignIn(c, p, s)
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
		if nui.Btn(c, nui.T("Open the sign-in page"), "open", nui.BtnDefault, nui.BtnMd).Clicked() {
			c.OpenURL(s.URL)
		}
		if nui.Btn(c, nui.T("Copy link"), "link", nui.BtnDefault, nui.BtnMd).Clicked() {
			c.Services().WriteClipboard(s.URL)
			p.App.Toast(nui.T("Copied"))
		}
	})
	ui.Text(c, s.URL).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text3).MaxLines(2).Selectable()
	ui.Text(c, nui.T("Finish signing in in the browser; this closes by itself when you are done")).FontSize(nui.FSSm).TextColor(k.Text2)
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
	return primary{label: nui.T("Waiting for the sign-in…"), spin: true}
}

func startSignIn(p *nui.Page, si client.QuotaRoutingAPI, kind string, live bool) {
	f := &pageStateOf(p.App).addForm
	pollInterval := pageStateOf(p.App).signInPoll
	f.try++
	try := f.try
	f.busy, f.err, f.sign = true, "", nil
	p.App.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		s, err := si.StartSignIn(ctx, kind)
		p.App.Update(func() {
			if f != &pageStateOf(p.App).addForm || f.try != try {
				// canceled, or the sheet closed, while it started
				if err == nil {
					cancelOnHub(si, s.ID)
				}
				return
			}
			f.busy = false
			if err != nil {
				f.err = nui.ErrText(err)
				return
			}
			if !sheetShown(f.router) {
				cancelOnHub(si, s.ID)
				resetAdd(p.App)
				p.App.Toast(nui.T("Sign-in canceled"))
				return
			}
			f.sign, f.paste = s, ""
			// the sample's pages go nowhere: open only the gateway's
			f.openPage = live
			startRelay(p, si, s)
			go followSignIn(p, f, si, s.ID, pollInterval)
		})
	})
}

// followSignIn polls sign-in id until it is over, or the form let it go.
// One whose sheet no longer shows (the page was left) is canceled.
func followSignIn(p *nui.Page, f *addState, si client.QuotaRoutingAPI, id string, pollInterval time.Duration) {
	for {
		time.Sleep(pollInterval)
		cur := make(chan bool, 1)
		p.App.Update(func() {
			ok := f == &pageStateOf(p.App).addForm && f.sign != nil && f.sign.ID == id && f.sign.State == "waiting"
			if ok && !sheetShown(f.router) {
				cancelSignIn(p.App, si)
				resetAdd(p.App)
				p.App.Toast(nui.T("Sign-in canceled"))
				ok = false
			}
			cur <- ok
		})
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
		p.App.Update(func() {
			if f == &pageStateOf(p.App).addForm {
				signInOver(p, s)
			}
		})
		return
	}
}

// signInOver shows how a sign-in ended: done closes the sheet and marks
// the account's card; failed stays, to try again.
func signInOver(p *nui.Page, s *client.SignIn) {
	f := &pageStateOf(p.App).addForm
	if f.sign == nil || f.sign.ID != s.ID {
		return
	}
	closeRelay(p.App)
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
		noteAdded(p, s.Kind, "", s.User)
		closeAdd(p.App)
		p.App.Refresh()
	case "failed":
		f.sign = s
	default:
		f.sign = nil
	}
}

// closeAdd clears the form and closes its sheet, when it shows.
func closeAdd(a *nui.App) {
	r := pageStateOf(a).addForm.router
	resetAdd(a)
	if sheetShown(r) {
		r.Replace(r.Path())
	}
}

func pasteSignIn(p *nui.Page, si client.QuotaRoutingAPI, id, text string) {
	f := &pageStateOf(p.App).addForm
	f.busy, f.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		s, err := si.PasteSignIn(ctx, id, text)
		p.App.Update(func() {
			if f != &pageStateOf(p.App).addForm || f.sign == nil || f.sign.ID != id {
				return // canceled meanwhile
			}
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
// and the key. Its primary is Add, once there is a key.
func keyPanel(c *ui.Context, p *nui.Page, pa client.QuotaRoutingAPI, cur *client.Preset) primary {
	f := &pageStateOf(p.App).addForm
	ok := cur.NoKey || strings.TrimSpace(f.key) != ""
	add := func() {
		f.busy, f.err = true, ""
		preset, plan, key := cur.ID, f.plan, strings.TrimSpace(f.key)
		go func() {
			id, err := pa.AddProvider(context.Background(), preset, plan, key)
			p.App.Update(func() {
				if f != &pageStateOf(p.App).addForm {
					return
				}
				f.busy = false
				if err != nil {
					f.err = nui.ErrText(err)
					return
				}
				noteAdded(p, "", id, "")
				closeAdd(p.App)
				p.App.Toast(nui.T("Added to the pool"))
				p.App.Refresh()
			})
		}()
	}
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
			if nui.TextBox(c, &f.key, nui.T("API key")).Password().Submitted() && ok && !f.busy {
				add()
			}
			if cur.KeysURL != "" {
				nui.Faint(c, nui.T("Get a key: {0}", cur.KeysURL)).Selectable()
			}
		}
		if f.err != "" {
			nui.ErrorText(c, f.err)
		}
	})
	return primary{label: nui.T("Add"), ok: ok && !f.busy, spin: f.busy, act: add}
}

// added is the account a sign-in or a key just added: the page marks its
// card (?account=) once the workspace lists it, for a while.

func noteAdded(p *nui.Page, kind, provider, user string) {
	pageStateOf(p.App).added.app, pageStateOf(p.App).added.kind, pageStateOf(p.App).added.provider, pageStateOf(p.App).added.user = p.App, kind, provider, user
	pageStateOf(p.App).added.until = time.Now().Add(20 * time.Second)
	pageStateOf(p.App).added.before = map[string]bool{}
	if w := p.Workspace(); w != nil {
		for _, a := range w.Accounts {
			pageStateOf(p.App).added.before[a.ID] = true
		}
	}
}

// showAdded marks the card of the account just added, once w lists it:
// a new account of its kind or provider, or the one it signed in as.
func showAdded(p *nui.Page, w *client.Workspace) {
	if pageStateOf(p.App).added.until.IsZero() || pageStateOf(p.App).added.app != p.App || p.Query("add") != "" {
		return
	}
	if time.Now().After(pageStateOf(p.App).added.until) {
		pageStateOf(p.App).added.until = time.Time{}
		return
	}
	for _, a := range w.Accounts {
		mine := pageStateOf(p.App).added.provider != "" && a.Provider == pageStateOf(p.App).added.provider || pageStateOf(p.App).added.kind != "" && a.Kind == pageStateOf(p.App).added.kind
		if mine && (!pageStateOf(p.App).added.before[a.ID] || pageStateOf(p.App).added.user != "" && a.Label == pageStateOf(p.App).added.user) {
			pageStateOf(p.App).added.until = time.Time{}
			p.Replace(p.Route.Path() + "?account=" + a.ID)
			return
		}
	}
}

// terminalSignIn follows a program's own login, run in a terminal on the
// Hub's machine with the program's variable set to the new account's
// folder: it opens the terminal (once by itself), says what to type, and
// waits for the program to write its sign-in there.
func terminalSignIn(c *ui.Context, p *nui.Page, s *client.SignIn) primary {
	k := nui.Tok(c)
	f := &pageStateOf(p.App).addForm
	term, canOpen := p.App.Backend().(nui.SignInTerminal)
	canOpen = canOpen && !p.Phone
	name, _ := vendorOf(s.Kind)
	open := func() {
		if err := term.OpenSignIn(s.Kind, s.Home, name); err != nil {
			f.err = nui.ErrText(err)
		}
	}
	if f.openPage {
		f.openPage = false
		if canOpen {
			open()
		}
	}
	cmd := strings.Join(s.Login, " ")
	ui.Column(c).Gap(6).Children(func() {
		if canOpen {
			ui.Text(c, nui.T("Sign in in the terminal that opened")).FontSize(nui.FSSm).TextColor(k.Text2)
			if nui.Btn(c, nui.T("Open the terminal again"), "terminal", nui.BtnDefault, nui.BtnMd).Clicked() {
				open()
			}
		} else {
			ui.Text(c, nui.T("On the Hub's computer, run this in a terminal and sign in:")).FontSize(nui.FSSm).TextColor(k.Text2)
			line := s.Var + "=" + shellQuote(s.Home) + " " + cmd
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, line).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text).MaxLines(3).Selectable().Grow(1).MinWidth(0)
				if nui.Btn(c, nui.T("Copy"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					c.Services().WriteClipboard(line)
					p.App.Toast(nui.T("Copied"))
				}
			})
		}
		if s.Slash != "" {
			ui.Text(c, nui.T("When {0} opens, type {1}", cmd, s.Slash)).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		ui.Text(c, nui.T("This closes by itself once the program has saved the sign-in")).FontSize(nui.FSSm).TextColor(k.Text3)
	})
	if f.err != "" {
		nui.ErrorText(c, f.err)
	}
	return primary{label: nui.T("Waiting for the sign-in…"), spin: true}
}

// shellQuote quotes s for a POSIX shell when it needs it.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"$`\\!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
