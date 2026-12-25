package nui

import (
	"context"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// PhoneSecretaryRow is the Secretary Bot's row pinned at the top of the
// phone's conversations (SPEC §9, as the computer's tree pins it): on, an
// unread dot, opening its conversation. Off, "Not on",
// and what turns it on as the computer's row says it
// (SecretaryOffAction): Settings › Secretary Bot, or the quotas page with
// no account to pay for it. A phone that may not change the Hub (view or
// approve only) says the Hub's computer turns it on, and goes nowhere.
func PhoneSecretaryRow(p *Page) {
	k := Tok()
	type look struct {
		there, on, full, unread bool
		sub, off                string // its line; where it is turned on
		session                 string // its conversation, while it runs
	}
	v := Pick(p, func(w *client.Workspace) look {
		b := w.Secretary
		if b == nil {
			return look{}
		}
		l := look{there: true, on: b.Enabled, full: Can(w, "full"), unread: b.Enabled && b.Unread > 0}
		label, route := SecretaryOffAction(w)
		l.off = route
		if b.Session != "" && b.Running() {
			l.session = b.Session
		}
		switch {
		case b.Enabled:
		case !l.full:
			l.sub = T("Not on · turned on from the Hub's computer")
		case b.NeedsSubscription():
			l.sub = T("Not on") + " · " + label
		default:
			l.sub = T("Not on")
		}
		return l
	})
	ui.Show(func() bool { return v.Get().there }, func() {
		ui.ButtonBase().Style(style.MinHeight(52), style.Padding(6, 14), style.Gap(12), style.Radius(RCard), style.Justify(style.Start), style.Background(k.FrostBG), style.BorderWidth(1), style.BorderColor(k.Hairline)).Label(T("Secretary Bot")).Children(func() {
			SecretaryAvatar(28)
			ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Row().Style(style.Gap(6)).Children(func() {
					ui.Text(T("Secretary Bot")).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true))
					ui.Show(func() bool { return v.Get().unread }, func() { Dot(k.Accent, 7).Label(T("Unread")) })
				})
				shownText(func() string { return v.Get().sub }, func() ui.Element { return Note(func() string { return v.Get().sub }).Style(style.SingleLine(true)) })
			})
			Icon("chevron.right", 14).Style(style.TextColor(k.Text3), style.NoShrink(true))
		}).OnClick(func() {
			switch l := v.Peek(); {
			case !l.on && l.full:
				p.Go(l.off)
			case !l.on:
				p.App.Toast(T("This device may not change the Hub's settings: turn the Secretary Bot on from the Hub's computer."))
			case l.session != "":
				p.Go("/session/" + l.session)
			default:
				phoneOpenSecretary(p)
			}
		})
	})
}

// phoneOpenSecretary starts (or resumes) the Bot's conversation and opens it.
func phoneOpenSecretary(p *Page) {
	var id string
	p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		sec, err := ops.OpenSecretary(ctx)
		if err != nil {
			return err
		}
		if sec == nil || sec.Session == "" {
			return client.ErrUnsupported
		}
		id = sec.Session
		return nil
	}, func() {
		if id != "" {
			p.Go("/session/" + id)
		}
	})
}
