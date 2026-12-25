package quotas

import (
	"context"
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// What the tests stand in for.
var (
	relayCallback = client.RelayCallback
	signInPoll    = time.Second
)

// joined: this app works against another machine's Hub, whose sign-in
// sends the browser back to a port on the Hub, not here.
func (f *addForm) joined() bool { return f.p.App.Workspace().Source == "hub" }

// signInButton is Sign in, or Try again; it spins while one starts.
func (f *addForm) signInButton() {
	label := func() string {
		if x := f.sign.Get(); x != nil && x.State == "failed" || f.err.Get() != "" {
			return nui.T("Try again")
		}
		return nui.T("Sign in")
	}
	ui.Show(f.busy, func() { spinning(nui.T("Sign in")) }, func() {
		nui.Btn(label, "", nui.BtnPrimary, nui.BtnMd).OnClick(f.start)
	})
}

// signInPanel is before a sign-in to the vendor chosen, or after one that
// failed.
func (f *addForm) signInPanel() {
	if f.p.Phone {
		say := s.Of(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2))
		ui.Text(nui.T("Sign in opens the sign-in page in your browser")).Style(say)
		nui.ShownLine(func() string {
			if w := f.p.Workspace(); w.Source == "hub" {
				return nui.T("You sign in here and the account is kept on {0}", w.Hub.Name)
			}
			return ""
		}, nil, say)
	}
	wrong := func() string {
		if x := f.sign.Get(); x != nil && x.State == "failed" {
			return x.Message
		}
		return f.err.Get()
	}
	ui.Show(func() bool { return wrong() != "" }, func() { nui.ErrorText(wrong) })
}

// waitingPanel is a sign-in going on: the page to open, Copilot's code,
// the paste box.
func (f *addForm) waitingPanel() {
	x := f.sign.Peek()
	if x == nil {
		return
	}
	k, a, clip := nui.Tok(), f.p.App, f.c.Clipboard()
	say := s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
	copyOf := func(text string) func() {
		return func() {
			clip.SetText(text)
			a.Toast(nui.T("Copied"))
		}
	}
	if x.Code != "" {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text(nui.T("Enter this code on GitHub:")).Style(say)
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(x.Code).Style(s.Font(nui.Mono), s.FontSize(26), s.FontWeight(s.Bold), s.LetterSpacing(2), s.TextColor(k.Text)).Selectable()
				nui.Btn(nui.T("Copy"), "", nui.BtnDefault, nui.BtnSm).OnClick(copyOf(x.Code))
			})
		})
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		nui.Btn(nui.T("Open the sign-in page"), "open", nui.BtnDefault, nui.BtnMd).OnClick(func() { f.c.OpenURL(x.URL) })
		nui.Btn(nui.T("Copy link"), "link", nui.BtnDefault, nui.BtnMd).OnClick(copyOf(x.URL))
	})
	ui.Text(x.URL).Style(s.Font(nui.Mono), s.FontSize(nui.FS2xs), s.TextColor(k.Text3), s.MaxLines(2)).Selectable()
	ui.Text(nui.T("Finish signing in in the browser; this closes by itself when you are done")).Style(say)
	if x.Paste {
		// the port the page comes back to is taken here: say so first
		ui.Show(f.noRelay, func() { nui.Notice(nui.T("The last page will not load: copy its address here")) })
		ui.Column().Style(s.Gap(6)).Children(func() {
			hint := nui.T("If the page shows a code, paste it here")
			if ui.Untrack(f.joined) {
				// The page sends the browser back to the Hub's own address,
				// which this machine's browser cannot reach.
				hint = nui.T("When the page shows a code, or ends on a page that does not load, paste it or its address here")
			}
			ui.Text(hint).Style(say)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ok := func() bool { return strings.TrimSpace(f.paste.Get()) != "" && !f.busy.Get() }
				send := func() {
					if ok() {
						f.pasted(x.ID, strings.TrimSpace(f.paste.Peek()))
					}
				}
				nui.TextBox(f.paste, nui.T("Code or address")).OnSubmit(send).Style(s.Grow(1), s.MinWidth(0))
				nui.Btn(nui.T("Continue"), "", nui.BtnDefault, nui.BtnMd).Disabled(func() bool { return !ok() }).OnClick(send)
			})
		})
	}
	ui.Show(func() bool { return f.err.Get() != "" }, func() { nui.ErrorText(f.err) })
}

func (f *addForm) start() {
	a, kind := f.p.App, f.vendor.Peek()
	f.try++
	try := f.try
	f.starting = true
	f.busy.Set(true)
	f.err.Set("")
	f.sign.Set(nil)
	a.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		x, err := f.api.StartSignIn(ctx, kind)
		a.Update(func() {
			if f.try != try { // canceled, or the sheet closed, while it started
				if err == nil {
					f.cancelOnHub(x.ID)
				}
				return
			}
			f.starting = false
			f.busy.Set(false)
			if err != nil {
				f.err.Set(nui.ErrText(err))
				return
			}
			f.paste.Set("")
			f.sign.Set(x)
			f.listen(x)
			// the sample's pages go nowhere: open only the gateway's
			if src := a.Workspace().Source; src == "live" || src == "hub" {
				f.c.OpenURL(x.URL)
			}
			f.follow(x.ID)
		})
	})
}

// current: id is the sign-in waited for.
func (f *addForm) current(id string) bool {
	x := f.sign.Peek()
	return x != nil && x.ID == id && x.State == "waiting"
}

// follow asks after sign-in id until it is over, or the form let it go.
func (f *addForm) follow(id string) {
	f.c.After(signInPoll, func() {
		if !f.current(id) {
			return
		}
		f.p.App.Background(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			x, err := f.api.SignInStatus(ctx, id)
			cancel()
			f.p.App.Update(func() {
				if err != nil || x.State == "waiting" {
					f.follow(id)
					return
				}
				f.over(x)
			})
		})
	})
}

// over shows how a sign-in ended: done closes the sheet and marks the
// account's card; failed stays, to try again.
func (f *addForm) over(x *client.SignIn) {
	if !f.current(x.ID) {
		return
	}
	a := f.p.App
	f.closeRelay()
	f.asking.Set(false)
	switch x.State {
	case "done":
		switch {
		case x.Again:
			a.Toast(nui.T("{0} is in the pool already", x.User))
		case x.Restart:
			a.Toast(nui.T("Signed in: {0}. Restart Paddock to use it.", x.User))
		default:
			a.Toast(nui.T("Signed in: {0}", x.User))
		}
		f.note(x.Kind, "", x.User)
		f.sign.Set(nil)
		f.open.Set(false)
		a.Refresh()
	case "failed":
		f.sign.Set(x)
	default:
		f.sign.Set(nil)
	}
}

func (f *addForm) pasted(id, text string) {
	f.busy.Set(true)
	f.err.Set("")
	f.p.App.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		x, err := f.api.PasteSignIn(ctx, id, text)
		f.p.App.Update(func() {
			if !f.current(id) {
				return // canceled meanwhile
			}
			f.busy.Set(false)
			if err != nil {
				f.err.Set(nui.ErrText(err))
				return
			}
			f.paste.Set("")
			if x.State != "waiting" {
				f.over(x)
			}
		})
	})
}

// stop is Cancel while a sign-in waits: it stops, and the sheet is back
// where it was before Sign in.
func (f *addForm) stop() {
	f.cancel()
	f.err.Set("")
	f.asking.Set(false)
}

// cancel stops the sign-in running, if any, and lets go of one being
// started.
func (f *addForm) cancel() {
	if x := f.sign.Peek(); x != nil && x.State == "waiting" {
		f.cancelOnHub(x.ID)
	}
	f.closeRelay()
	f.try++
	f.starting = false
	f.sign.Set(nil)
	f.paste.Set("")
	f.busy.Set(false)
}

// cancelOnHub tells the gateway to stop sign-in id.
func (f *addForm) cancelOnHub(id string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = f.api.CancelSignIn(ctx, id)
	}()
}

// closeRelay stops listening for the browser: the sign-in ended, was
// canceled or let go.
func (f *addForm) closeRelay() {
	f.relay.Close()
	f.relay = nil
	f.noRelay.Set(false)
}

// listen listens on this machine for the browser coming back from sign-in
// x, which the Hub runs, and hands the address it brings to the Hub, as
// the paste box does.
func (f *addForm) listen(x *client.SignIn) {
	f.closeRelay()
	if !f.joined() || !x.Paste {
		return
	}
	r, err := relayCallback(x, func(ctx context.Context, text string) (*client.SignIn, error) {
		return f.api.PasteSignIn(ctx, x.ID, text)
	}, func(got *client.SignIn, err error) {
		f.p.App.Update(func() {
			switch {
			case !f.current(x.ID):
			case err != nil:
				f.err.Set(nui.ErrText(err))
			case got != nil && got.State != "waiting":
				f.over(got)
			}
		})
	}, client.RelayPages{
		Done:   nui.T("Signed in. Go back to Paddock."),
		Failed: nui.T("The sign-in did not finish. Go back to Paddock."),
	})
	switch {
	case err == nil:
		f.relay = r
	case !errors.Is(err, client.ErrNoCallback):
		f.noRelay.Set(true) // the port is taken here
	}
}
