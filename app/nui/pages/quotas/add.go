package quotas

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// One form adds anything to the pool: a vendor (here), then, for one that
// has both, signing in with an account (add_signin.go) or an API key
// (add_key.go). A sign-in runs in the gateway (internal/signin): the
// vendor's page opens in the browser and the account joins the pool when
// it is done.

// signVendor is a vendor Paddock signs in to; preset is its API key's.
type signVendor struct{ id, name, logo, preset string }

// Other programs (Kimi Code, Copilot CLI, Cursor…) run on their own
// login and are not added here (0.0.23: no accounts of theirs to rotate).
var signVendors = []signVendor{
	{"codex", "ChatGPT / OpenAI", "openai", "openai"},
	{"claude", "Claude / Anthropic", "claude", "anthropic"},
	{"copilot", "GitHub Copilot", "githubcopilot", ""},
}

// addForm is the add sheet, open while the query says add
// (?add=<vendor>: at that vendor's sign-in, as an account's "Sign in
// again"; it goes back to ?add=1 once read). It closes by itself once the
// account or key is added, and lets a sign-in go when the page is left.
type addForm struct {
	p    *page
	c    *ui.Context
	api  client.QuotaRoutingAPI // nil: this source adds nothing
	open *ui.Signal[bool]

	presets     *ui.Signal[[]client.Preset]
	vendor, way *ui.Signal[string] // way: "signin" or "key"
	plan, key   *ui.Signal[string]
	paste, err  *ui.Signal[string]
	busy        *ui.Signal[bool]
	sign        *ui.Signal[*client.SignIn] // the sign-in running, or the one that failed
	asking      *ui.Signal[bool]           // Escape asked whether to stop the waiting sign-in
	noRelay     *ui.Signal[bool]

	try      int  // counts sign-ins started: an answer to an older one is let go
	starting bool // one is being started
	// relay listens, on a joined machine, where the sign-in's page sends
	// the browser back, and hands that to the Hub; noRelay: it could not
	// (the port is taken here), so the paste box is the way.
	relay *client.CallbackRelay
	added *ui.Signal[*added]
}

// added is the account a sign-in or a key just added: the page marks its
// card (?account=) once the workspace lists it.
type added struct {
	kind, provider, user string
	before               map[string]bool // the accounts there before
}

// addedFor is how long the page waits for it.
const addedFor = 20 * time.Second

func addSheet(p *page) {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	flag := func() *ui.Signal[bool] { return ui.NewSignal(false) }
	f := &addForm{p: p, c: ui.Current(), open: flag(), presets: ui.NewSignalFunc([]client.Preset(nil), nil), vendor: text(), way: text(), plan: text(), key: text(),
		paste: text(), err: text(), busy: flag(), sign: ui.NewSignal[*client.SignIn](nil), asking: flag(), noRelay: flag(), added: ui.NewSignal[*added](nil)}
	f.api, _ = p.App.Backend().Source().(client.QuotaRoutingAPI)
	asked := func() string {
		if !p.Route.Active() || !p.full() {
			return ""
		}
		return p.Query("add")
	}
	ui.Watch(asked, func(v, _ string) {
		if v == "" {
			f.leave()
			f.open.Set(false)
			return
		}
		if v != "1" && f.sign.Peek() == nil {
			f.reset()
			f.vendor.Set(v)
			f.way.Set("signin")
			p.Replace(p.Route.Path() + "?add=1")
		}
		f.load()
		f.open.Set(true)
	})
	ui.Watch(f.open.Get, func(on, was bool) {
		if was && !on && ui.Untrack(asked) != "" { // closed by the person, or done
			f.cancel() // one being started is let go when it answers
			f.reset()
			p.Replace(p.Route.Path())
		}
	})
	ui.OnCleanup(f.leave)
	f.showAdded()

	nui.Modal(f.open, nui.T("Add a subscription or API key"), 520, func(func()) {
		ui.Column().Style(s.Gap(12)).Children(f.body)
	}, f.foot, nui.Busy(f.working), nui.Locked(f.waiting), nui.EscapeAsks(func() {
		if f.sign.Peek() != nil && f.waiting() {
			f.asking.Set(true) // Escape asks before it drops a sign-in
		} else {
			f.open.Set(false)
		}
	}))
	nui.ConfirmDialog(f.asking, nui.Question{Title: nui.T("Stop the sign-in?"), Text: nui.T("The account is not added until it is done."),
		OK: nui.T("Stop the sign-in"), Keep: nui.T("Keep waiting"), Do: f.stop})
}

// load reads the key presets, once.
func (f *addForm) load() {
	if f.api == nil || len(f.presets.Peek()) > 0 {
		return
	}
	f.p.App.Background(func() {
		ps, err := f.api.Presets(context.Background())
		f.p.App.Update(func() {
			f.presets.Set(ps)
			if err != nil {
				f.err.Set(nui.ErrText(err))
			}
		})
	})
}

// waiting: a sign-in was started and is waited for.
func (f *addForm) waiting() bool { x := f.sign.Get(); return x != nil && x.State == "waiting" }

// working: the sheet has work in it a stray click must not lose: a
// request running, a key or a pasted code typed. A sign-in waiting locks
// it.
func (f *addForm) working() bool {
	return f.waiting() || f.busy.Get() || strings.TrimSpace(f.key.Get()) != "" || strings.TrimSpace(f.paste.Get()) != ""
}

func (f *addForm) reset() {
	f.closeRelay()
	for _, x := range []*ui.Signal[string]{f.vendor, f.way, f.plan, f.key, f.err, f.paste} {
		x.Set("")
	}
	f.sign.Set(nil)
	f.busy.Set(false)
	f.asking.Set(false)
}

// leave: the sheet was left by other navigation (⌘K, the sidebar, Back),
// which cancels a sign-in.
func (f *addForm) leave() {
	if f.starting || ui.Untrack(f.waiting) {
		f.p.App.Toast(nui.T("Sign-in canceled"))
	}
	f.cancel()
	f.reset()
}

// signs is the vendor chosen when Paddock signs in to it, preset its key's
// (or the chosen one itself).
func (f *addForm) signs() (signVendor, bool) {
	i := slices.IndexFunc(signVendors, func(v signVendor) bool { return v.id == f.vendor.Get() })
	if i < 0 {
		return signVendor{}, false
	}
	return signVendors[i], true
}

func (f *addForm) preset() (client.Preset, bool) {
	id := f.vendor.Get()
	if v, ok := f.signs(); ok {
		id = v.preset
	}
	list := f.presets.Get()
	i := slices.IndexFunc(list, func(x client.Preset) bool { return x.ID == id })
	if id == "" || i < 0 {
		return client.Preset{}, false
	}
	return list[i], true
}

// step is where the sheet is: "" (no vendor yet), "signin", "waiting" or
// "key".
func (f *addForm) step() string {
	_, signs := f.signs()
	_, keys := f.preset()
	switch {
	case f.vendor.Get() == "":
		return ""
	case signs && (!keys || f.way.Get() != "key"):
		if f.waiting() {
			return "waiting"
		}
		return "signin"
	case keys:
		return "key"
	}
	return ""
}

// vendors are those Paddock signs in to, then every key preset.
func (f *addForm) vendors() []nui.Option {
	var opts []nui.Option
	for _, v := range signVendors {
		opts = append(opts, nui.Option{Value: v.id, Label: v.name, Logo: v.logo})
	}
	for _, x := range f.presets.Get() {
		if x.ID == "openai" || x.ID == "anthropic" {
			continue // under ChatGPT and Claude
		}
		name := x.Name
		if nui.Lang() == "zh" && x.NameZH != "" {
			name = x.NameZH
		}
		opts = append(opts, nui.Option{Value: x.ID, Label: name, Logo: x.Icon})
	}
	return opts
}

func (f *addForm) body() {
	if f.api == nil {
		ui.Text(nui.T("Signed-in subscriptions on this machine join by themselves. Add coding plans and API keys from the command line:")).
			Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.LineHeight(1.5))
		nui.CodeBox("paddock accounts vendors # " + nui.T("list the providers Paddock knows") + "\npaddock accounts         # " + nui.T("show the pool and its windows"))
		return
	}
	nui.Dropdown(f.vendor, f.vendors, nui.DropdownOpts{Placeholder: nui.T("Choose a vendor"), Field: true}, func(v string) {
		f.cancel()
		f.reset()
		f.vendor.Set(v)
	}).Disabled(f.waiting) // Cancel first
	ui.Show(func() bool { _, signs := f.signs(); _, keys := f.preset(); return signs && keys && !f.waiting() }, func() {
		ui.Row().Children(func() {
			nui.Seg(func() string {
				if f.way.Get() == "key" {
					return "key"
				}
				return "signin"
			}, nui.Opts("signin", nui.T("Sign in with an account"), "key", nui.T("API key")), func(v string) {
				f.way.Set(v)
				f.err.Set("")
			})
		})
	})
	ui.DynamicOn(func() [2]string { return [2]string{f.step(), f.vendor.Get()} }, func(at [2]string) {
		switch at[0] {
		case "signin":
			f.signInPanel()
		case "waiting":
			f.waitingPanel()
		case "key":
			f.keyPanel()
		default:
			ui.Show(func() bool { return at[1] != "" && f.err.Get() != "" }, func() { nui.ErrorText(f.err) })
		}
	})
}

// foot has Cancel and the step's main action.
func (f *addForm) foot(done func()) {
	ui.DynamicOn(f.step, func(step string) {
		nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(func() {
			if step == "waiting" {
				f.stop() // the sheet is back where it was before Sign in
			} else {
				done()
			}
		})
		switch step {
		case "signin":
			f.signInButton()
		case "waiting":
			spinning(nui.T("Waiting for the sign-in…"))
		case "key":
			ui.Show(f.busy, func() { spinning(nui.T("Add")) }, func() {
				nui.Btn(nui.T("Add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return !f.keyed() }).OnClick(f.addKey)
			})
		}
	})
}

// spinning is a main action at work, its label after a spinner: the
// accent's soft tint, readable, and plainly not a button to press.
func spinning(label string) {
	k := nui.Tok()
	kit.Fill(ui.Row().Style(s.Height(32), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)), k.AccentSoft, nui.RBtn).Style(s.NoShrink(true), s.TextColor(k.Accent)).
		Label(label).Children(func() {
		ui.Spinner().Style(s.Width(12), s.Height(12))
		ui.Text(label).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.SingleLine(true))
	})
}

// note remembers what is being added, for showAdded.
func (f *addForm) note(kind, provider, user string) {
	x := &added{kind, provider, user, map[string]bool{}}
	if w := f.p.App.Workspace(); w != nil {
		for _, a := range w.Accounts {
			x.before[a.ID] = true
		}
	}
	f.added.Set(x)
	f.c.After(addedFor, func() {
		if f.added.Peek() == x {
			f.added.Set(nil)
		}
	})
}

// showAdded marks the card of the account just added, once the workspace
// lists it: a new account of its kind or provider, or the one it signed in
// as.
func (f *addForm) showAdded() {
	p := f.p
	ui.Watch(func() string {
		x := f.added.Get()
		if x == nil || p.Query("add") != "" {
			return ""
		}
		for _, a := range p.Workspace().Accounts {
			mine := x.provider != "" && a.Provider == x.provider || x.kind != "" && a.Kind == x.kind
			if mine && (!x.before[a.ID] || x.user != "" && a.Label == x.user) {
				return a.ID
			}
		}
		return ""
	}, func(id, _ string) {
		if id != "" {
			f.added.Set(nil)
			p.Replace(p.Route.Path() + "?account=" + id)
		}
	})
}
